package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/sources"
	"github.com/eryieryiya/tiffgetter-go/internal/tiles"
)

// downloadRelease 下载并输出单个 release。
//
// Args:
//
//	ctx: 取消上下文。
//	source: 数据源。
//	info: 数据源能力。
//	request: 请求。
//	point: 坐标点。
//	release: release。
//	zoom: 生效 zoom。
//	outputDir: 输出目录。
//	state: 去重索引。
//	probeRoot: 中心瓦片预筛目录。
//	em: 事件发送器。
//
// Returns:
//
//	内部处理结果。
func (e *Executor) downloadRelease(ctx context.Context, source sources.Source, info contract.SourceInfo, request *contract.FetchRequest, point contract.Point, release sources.Release, zoom int, outputDir string, state *hashState, probeRoot string, em *emitter) releaseResult {
	if request.Source == "google" {
		if assetSource, ok := source.(sources.AssetSource); ok {
			return e.downloadAssetRelease(ctx, assetSource, info, point, release, zoom, request.Options.BufferRadiusM, outputDir, request.Options.Dedup, state, em)
		}
		return failedRelease(release, contract.FailureInterfaceChanged, "数据源不支持整幅 release 输出")
	}
	return e.downloadTileRelease(ctx, source, info, request, point, release, zoom, outputDir, state, probeRoot, em)
}

// downloadTileRelease 按瓦片流程下载、拼接、裁剪并输出。
//
// Args:
//
//	ctx: 取消上下文。
//	source: 数据源。
//	info: 数据源能力。
//	request: 请求。
//	point: 坐标点。
//	release: release。
//	zoom: 生效 zoom。
//	outputDir: 输出目录。
//	state: 去重索引。
//	probeRoot: 中心瓦片预筛目录。
//	em: 事件发送器。
//
// Returns:
//
//	内部处理结果。
func (e *Executor) downloadTileRelease(ctx context.Context, source sources.Source, info contract.SourceInfo, request *contract.FetchRequest, point contract.Point, release sources.Release, zoom int, outputDir string, state *hashState, probeRoot string, em *emitter) releaseResult {
	bufferSize := request.Options.BufferRadiusM
	xMin, xMax, yMin, yMax, err := tiles.GetTileCoords(point.Lat, point.Lon, zoom, bufferSize)
	if err != nil {
		return failedRelease(release, contract.FailureOutOfRange, err.Error())
	}
	expectedTileCount := (xMax - xMin + 1) * (yMax - yMin + 1)
	canvasBounds := tiles.TileBoundsWGS84(xMin, xMax, yMin, yMax, zoom)

	if request.Options.Dedup && probeRoot != "" {
		tileDHash, ok := e.fetchCenterTileDHash(ctx, source, point.Lat, point.Lon, zoom, release, probeRoot)
		if ok {
			for _, known := range state.probe {
				if tiles.Hamming(tileDHash, known) <= tiles.DHashTileThreshold {
					if _, existsProbe := state.probe[release.ID]; !existsProbe {
						state.probe[release.ID] = tileDHash
					}
					return releaseResult{
						Status:            contract.StatusDuplicate,
						Date:              release.Date,
						Name:              release.Name,
						ReleaseID:         release.ID,
						Diagnostics:       contract.NewDiagnostics(),
						MetadataSource:    optionalString(release.MetadataSource, "native"),
						MetadataFetchedAt: optionalStringValue(release.MetadataFetchedAt),
					}
				}
			}
			if _, existsProbe := state.probe[release.ID]; !existsProbe {
				state.probe[release.ID] = tileDHash
			}
		}
	}

	tempDir, err := tiles.CreateTempDir(e.opts.TempRoot, info.Name, release.Date)
	if err != nil {
		return failedRelease(release, contract.FailureInternal, err.Error())
	}
	defer os.RemoveAll(tempDir)

	tileCoords := make([][2]int, 0, expectedTileCount)
	for x := xMin; x <= xMax; x++ {
		for y := yMin; y <= yMax; y++ {
			tileCoords = append(tileCoords, [2]int{x, y})
		}
	}
	available, failures := e.downloadTiles(ctx, source, release, zoom, tileCoords, tempDir, info.MaxConcurrency)
	tiles.TouchHeartbeat(tempDir)
	if available == 0 {
		kind := contract.FailureInternal
		detail := "没有可用瓦片"
		if len(failures) > 0 {
			kind = failures[0].Kind
			if kind == "" {
				kind = contract.FailureInternal
			}
			detail = failures[0].Detail
		}
		os.RemoveAll(tempDir)
		return failedReleaseWithFailures(release, kind, detail, failures)
	}

	tempPNGPath := filepath.Join(tempDir, release.Date+".png")
	ok, _, stitchErr := tiles.StitchTiles(tempDir, expectedTileCount, tempPNGPath)
	if stitchErr != nil {
		var incomplete *tiles.IncompleteTilesError
		if errors.As(stitchErr, &incomplete) {
			os.RemoveAll(tempDir)
			return failedReleaseWithFailures(release, contract.FailureIncompleteTiles, stitchErr.Error(), failures)
		}
		os.RemoveAll(tempDir)
		return failedReleaseWithFailures(release, contract.FailureInternal, stitchErr.Error(), failures)
	}
	if !ok {
		os.RemoveAll(tempDir)
		return failedReleaseWithFailures(release, contract.FailureInternal, "拼接失败", failures)
	}

	md5Value, md5Err := tiles.FileMD5(tempPNGPath)
	dhash, dhashErr := tiles.DHashFromPath(tempPNGPath, tiles.DHashSize)
	if request.Options.Dedup && dhashErr == nil && state.isDuplicate(md5Value, dhash, tiles.DHashDupThreshold) {
		os.RemoveAll(tempDir)
		return releaseResult{
			Status:            contract.StatusDuplicate,
			Date:              release.Date,
			Name:              release.Name,
			ReleaseID:         release.ID,
			Diagnostics:       contract.NewDiagnostics(),
			MetadataSource:    optionalString(release.MetadataSource, "native"),
			MetadataFetchedAt: optionalStringValue(release.MetadataFetchedAt),
		}
	}

	bounds := canvasBounds
	clipRect := tiles.BufferWGS84Rect(point.Lat, point.Lon, bufferSize)
	newBounds, _, _, cropErr := tiles.CropPNGToWGS84Rect(tempPNGPath, canvasBounds, clipRect)
	if cropErr != nil {
		em.logEvent("WARNING", fmt.Sprintf("%s 裁剪失败：%v；回退为输出原始瓦片矩形", release.Date, cropErr))
	} else {
		bounds = newBounds
	}

	dateDir := filepath.Join(outputDir, release.Date)
	if err := os.MkdirAll(dateDir, 0o755); err != nil {
		os.RemoveAll(tempDir)
		return failedReleaseWithFailures(release, contract.FailureInternal, err.Error(), failures)
	}
	pngPath := filepath.Join(dateDir, release.Date+".png")
	if err := copyFile(tempPNGPath, pngPath); err != nil {
		os.RemoveAll(tempDir)
		return failedReleaseWithFailures(release, contract.FailureInternal, err.Error(), failures)
	}
	if md5Err == nil {
		state.add(md5Value, dhashPointer(dhashErr, dhash))
	}
	var tifPath *string
	tifCandidate := filepath.Join(dateDir, release.Date+".tif")
	if e.opts.Geo != nil {
		written, geoErr := e.opts.Geo.WriteGeoTIFF(ctx, pngPath, tifCandidate, bounds)
		if geoErr != nil {
			em.logEvent("WARNING", fmt.Sprintf("GeoTIFF 写入失败，降级为仅输出 PNG: %v", geoErr))
		} else if !written {
			em.logEvent("WARNING", "rasterio 不可用，GeoTIFF 转换失败，降级为仅输出 PNG")
		} else {
			tifPath = &tifCandidate
		}
	}
	metadataPath := filepath.Join(dateDir, "metadata.json")
	diagnostics := buildDiagnostics(failures)
	if err := writeMetadata(dateDir, info, release, point, zoom, bufferSize, bounds, filepath.Base(pngPath), tifPath, diagnostics); err != nil {
		em.logEvent("WARNING", fmt.Sprintf("写入 metadata.json 失败: %v", err))
	}
	os.RemoveAll(tempDir)
	return releaseResult{
		Status:            contract.StatusSuccess,
		Date:              release.Date,
		Name:              release.Name,
		ReleaseID:         release.ID,
		PNG:               &pngPath,
		TIF:               tifPath,
		Metadata:          &metadataPath,
		Bounds:            &bounds,
		Diagnostics:       diagnostics,
		MetadataSource:    optionalString(release.MetadataSource, "native"),
		MetadataFetchedAt: optionalStringValue(release.MetadataFetchedAt),
	}
}

// downloadAssetRelease 采用 sidecar 渲染的整幅 release 资产。
//
// Args:
//
//	ctx: 取消上下文。
//	assetSource: 整幅资产数据源。
//	info: 数据源能力。
//	point: 坐标点。
//	release: release。
//	zoom: 生效 zoom。
//	bufferSize: 缓冲半径，米。
//	outputDir: 输出目录。
//	dedup: 是否启用去重。
//	state: 去重索引。
//	em: 事件发送器。
//
// Returns:
//
//	内部处理结果。
func (e *Executor) downloadAssetRelease(ctx context.Context, assetSource sources.AssetSource, info contract.SourceInfo, point contract.Point, release sources.Release, zoom int, bufferSize int, outputDir string, dedup bool, state *hashState, em *emitter) releaseResult {
	tempDir, err := os.MkdirTemp(e.opts.TempRoot, "tiffgetter_google_")
	if err != nil {
		return failedRelease(release, contract.FailureInternal, err.Error())
	}
	defer os.RemoveAll(tempDir)
	asset, err := assetSource.DownloadRelease(ctx, point.Lat, point.Lon, zoom, bufferSize, release, tempDir)
	if err != nil {
		return failedRelease(release, kindFromError(err), err.Error())
	}
	if asset.Status != contract.StatusSuccess {
		kind := contract.FailureInterfaceChanged
		if asset.FailureKind != nil {
			kind = *asset.FailureKind
		}
		detail := "Google release 渲染失败"
		if asset.Detail != nil {
			detail = *asset.Detail
		}
		return failedRelease(release, kind, detail)
	}
	if asset.PNG == "" || !exists(asset.PNG) {
		return failedRelease(release, contract.FailureInvalidContent, "Google release 未返回可用 PNG")
	}
	md5Value, md5Err := tiles.FileMD5(asset.PNG)
	dhash, dhashErr := tiles.DHashFromPath(asset.PNG, tiles.DHashSize)
	if dedup && dhashErr == nil && state.isDuplicate(md5Value, dhash, tiles.DHashDupThreshold) {
		return releaseResult{
			Status:            contract.StatusDuplicate,
			Date:              release.Date,
			Name:              release.Name,
			ReleaseID:         release.ID,
			Diagnostics:       contract.NewDiagnostics(),
			MetadataSource:    optionalStringValueFromPointer(asset.MetadataSource, "native"),
			MetadataFetchedAt: asset.MetadataFetchedAt,
		}
	}

	dateDir := filepath.Join(outputDir, release.Date)
	if err := os.MkdirAll(dateDir, 0o755); err != nil {
		return failedRelease(release, contract.FailureInternal, err.Error())
	}
	pngPath := filepath.Join(dateDir, release.Date+".png")
	if err := copyFile(asset.PNG, pngPath); err != nil {
		return failedRelease(release, contract.FailureInternal, err.Error())
	}
	if md5Err == nil {
		state.add(md5Value, dhashPointer(dhashErr, dhash))
	}
	var bounds contract.Bounds
	hasBounds := false
	if asset.Bounds != nil {
		bounds = *asset.Bounds
		hasBounds = true
	}
	var tifPath *string
	tifCandidate := filepath.Join(dateDir, release.Date+".tif")
	if asset.TIF != nil && exists(*asset.TIF) {
		if err := copyFile(*asset.TIF, tifCandidate); err == nil {
			tifPath = &tifCandidate
		}
	} else if hasBounds && e.opts.Geo != nil {
		written, geoErr := e.opts.Geo.WriteGeoTIFF(ctx, pngPath, tifCandidate, bounds)
		if geoErr != nil {
			em.logEvent("WARNING", fmt.Sprintf("GeoTIFF 写入失败，降级为仅输出 PNG: %v", geoErr))
		} else if !written {
			em.logEvent("WARNING", "rasterio 不可用，GeoTIFF 转换失败，降级为仅输出 PNG")
		} else {
			tifPath = &tifCandidate
		}
	}
	metadataPath := filepath.Join(dateDir, "metadata.json")
	diagnostics := contract.NewDiagnostics()
	metadataSource := "native"
	if asset.MetadataSource != nil && *asset.MetadataSource != "" {
		metadataSource = *asset.MetadataSource
	}
	metadataRelease := release
	metadataRelease.MetadataSource = metadataSource
	if asset.MetadataFetchedAt != nil {
		metadataRelease.MetadataFetchedAt = *asset.MetadataFetchedAt
	}
	if err := writeMetadata(dateDir, info, metadataRelease, point, zoom, bufferSize, bounds, filepath.Base(pngPath), tifPath, diagnostics); err != nil {
		em.logEvent("WARNING", fmt.Sprintf("写入 metadata.json 失败: %v", err))
	}
	var boundsPtr *contract.Bounds
	if hasBounds {
		boundsCopy := bounds
		boundsPtr = &boundsCopy
	}
	return releaseResult{
		Status:            contract.StatusSuccess,
		Date:              release.Date,
		Name:              release.Name,
		ReleaseID:         release.ID,
		PNG:               &pngPath,
		TIF:               tifPath,
		Metadata:          &metadataPath,
		Bounds:            boundsPtr,
		Diagnostics:       diagnostics,
		MetadataSource:    optionalStringValueFromPointer(asset.MetadataSource, "native"),
		MetadataFetchedAt: asset.MetadataFetchedAt,
	}
}

// downloadTiles 并发下载一组瓦片并写入临时目录。
//
// Args:
//
//	ctx: 取消上下文。
//	source: 数据源。
//	release: release。
//	zoom: 缩放级别。
//	coords: 瓦片坐标列表。
//	tempDir: 临时目录。
//	maxConcurrency: 数据源并发上限。
//
// Returns:
//
//	(可用瓦片数, 失败列表)。
func (e *Executor) downloadTiles(ctx context.Context, source sources.Source, release sources.Release, zoom int, coords [][2]int, tempDir string, maxConcurrency int) (int, []tiles.TileResult) {
	workers := e.opts.ThreadPoolSize
	if maxConcurrency > 0 && maxConcurrency < workers {
		workers = maxConcurrency
	}
	if workers < 1 {
		workers = 1
	}
	available := 0
	failures := make([]tiles.TileResult, 0)
	pending := make([][2]int, 0, len(coords))
	for _, coord := range coords {
		tilePath := filepath.Join(tempDir, fmt.Sprintf("tile_%d_%d_%d.png", coord[0], coord[1], zoom))
		if info, err := os.Stat(tilePath); err == nil && info.Size() > 1000 {
			available++
			continue
		}
		pending = append(pending, coord)
	}
	if len(pending) == 0 {
		return available, failures
	}
	var mu sync.Mutex
	var waitGroup sync.WaitGroup
	tasks := make(chan [2]int)
	for worker := 0; worker < workers; worker++ {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			for coord := range tasks {
				if ctx.Err() != nil {
					return
				}
				result := source.FetchTile(ctx, zoom, coord[0], coord[1], release)
				tilePath := filepath.Join(tempDir, fmt.Sprintf("tile_%d_%d_%d.png", coord[0], coord[1], zoom))
				if result.OK && len(result.Content) > 0 {
					if err := os.WriteFile(tilePath, result.Content, 0o644); err != nil {
						mu.Lock()
						failures = append(failures, tiles.Failure(contract.FailureInternal, err.Error(), result.URL, result.HTTPStatus))
						mu.Unlock()
						continue
					}
					mu.Lock()
					available++
					mu.Unlock()
					continue
				}
				if exists(tilePath) {
					_ = os.Remove(tilePath)
				}
				if result.Kind == "" {
					result.Kind = contract.FailureInternal
				}
				mu.Lock()
				failures = append(failures, result)
				mu.Unlock()
			}
		}()
	}
	for _, coord := range pending {
		select {
		case tasks <- coord:
		case <-ctx.Done():
			break
		}
		if ctx.Err() != nil {
			break
		}
	}
	close(tasks)
	waitGroup.Wait()
	return available, failures
}

// fetchCenterTileDHash 下载中心瓦片并返回其 dHash。
//
// Args:
//
//	ctx: 取消上下文。
//	source: 数据源。
//	lat, lon: 坐标。
//	zoom: 缩放级别。
//	release: release。
//	probeRoot: 预筛目录。
//
// Returns:
//
//	(dHash, 是否成功)。
func (e *Executor) fetchCenterTileDHash(ctx context.Context, source sources.Source, lat float64, lon float64, zoom int, release sources.Release, probeRoot string) (tiles.DHash, bool) {
	releaseID := release.ID
	if releaseID == "" {
		releaseID = "unknown"
	}
	safeID := sanitizeFileName(releaseID)
	centerX, centerY := tiles.CenterTile(lat, lon, zoom)
	probeDir := filepath.Join(probeRoot, "probe_"+safeID)
	if err := os.MkdirAll(probeDir, 0o755); err != nil {
		return tiles.DHash{}, false
	}
	savePath := filepath.Join(probeDir, fmt.Sprintf("%d_%d.png", centerX, centerY))
	if info, err := os.Stat(savePath); err != nil || info.Size() <= 1000 {
		result := source.FetchTile(ctx, zoom, centerX, centerY, release)
		if !result.OK || len(result.Content) == 0 {
			return tiles.DHash{}, false
		}
		if err := os.WriteFile(savePath, result.Content, 0o644); err != nil {
			return tiles.DHash{}, false
		}
	}
	dhash, err := tiles.DHashFromPath(savePath, tiles.DHashSize)
	if err != nil {
		return tiles.DHash{}, false
	}
	return dhash, true
}

// failedRelease 构造 release 失败结果。
//
// Args:
//
//	release: release。
//	kind: 失败分类。
//	detail: 失败说明。
//
// Returns:
//
//	内部处理结果。
func failedRelease(release sources.Release, kind contract.FailureKind, detail string) releaseResult {
	return failedReleaseWithFailures(release, kind, detail, nil)
}

// failedReleaseWithFailures 构造带瓦片失败明细的 release 失败结果。
//
// Args:
//
//	release: release。
//	kind: 失败分类。
//	detail: 失败说明。
//	failures: 瓦片失败列表。
//
// Returns:
//
//	内部处理结果。
func failedReleaseWithFailures(release sources.Release, kind contract.FailureKind, detail string, failures []tiles.TileResult) releaseResult {
	kindCopy := kind
	detailCopy := detail
	return releaseResult{
		Status:            contract.StatusFailed,
		Date:              release.Date,
		Name:              release.Name,
		ReleaseID:         release.ID,
		FailureKind:       &kindCopy,
		Detail:            &detailCopy,
		Diagnostics:       buildDiagnostics(failures),
		MetadataSource:    optionalString(release.MetadataSource, "native"),
		MetadataFetchedAt: optionalStringValue(release.MetadataFetchedAt),
	}
}

// buildDiagnostics 汇总瓦片失败列表。
//
// Args:
//
//	failures: 瓦片失败列表。
//
// Returns:
//
//	诊断信息。
func buildDiagnostics(failures []tiles.TileResult) contract.Diagnostics {
	diagnostics := contract.NewDiagnostics()
	for _, failure := range failures {
		kind := string(failure.Kind)
		if kind == "" {
			kind = string(contract.FailureInternal)
		}
		diagnostics.ByKind[kind]++
	}
	diagnostics.FailedTiles = len(failures)
	for index, failure := range failures {
		if index >= 3 {
			break
		}
		kind := string(failure.Kind)
		if kind == "" {
			kind = string(contract.FailureInternal)
		}
		diagnostics.Samples = append(diagnostics.Samples, contract.Sample{
			Kind:       kind,
			HTTPStatus: failure.HTTPStatus,
			URL:        failure.URL,
			Detail:     failure.Detail,
		})
	}
	return diagnostics
}

// optionalStringValueFromPointer 在指针为空或空字符串时返回默认值指针。
//
// Args:
//
//	value: 原指针。
//	fallback: 默认值。
//
// Returns:
//
//	*string。
func optionalStringValueFromPointer(value *string, fallback string) *string {
	if value == nil || *value == "" {
		return strPtr(fallback)
	}
	return value
}

// dhashPointer 在 dHash 计算成功时返回指针。
//
// Args:
//
//	err: dHash 计算错误。
//	dhash: dHash 值。
//
// Returns:
//
//	成功时返回指针，失败时返回 nil。
func dhashPointer(err error, dhash tiles.DHash) *tiles.DHash {
	if err != nil {
		return nil
	}
	return &dhash
}
