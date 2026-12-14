// Package executor 编排单点/批量抓取、去重、输出与诊断。
package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/geo"
	"github.com/eryieryiya/tiffgetter-go/internal/sources"
	"github.com/eryieryiya/tiffgetter-go/internal/tiles"
)

// SourceFactory 创建数据源实例。
type SourceFactory func(name string) (sources.Source, error)

// Options 是执行器配置。
type Options struct {
	SourceFactory      SourceFactory
	Geo                *geo.Client
	EventSink          func(contract.Event)
	StartupWarnings    []string
	OutputRoot         string
	TempRoot           string
	ReleaseInterval    time.Duration
	ThreadPoolSize     int
	MinRequestInterval time.Duration
	Sleep              func(time.Duration)
	Now                func() time.Time
}

// Executor 执行抓取请求。
type Executor struct {
	opts Options
}

// New 创建执行器并填充默认值。
//
// Args:
//
//	opts: 配置。
//
// Returns:
//
//	*Executor。
func New(opts Options) *Executor {
	if opts.SourceFactory == nil {
		opts.SourceFactory = func(name string) (sources.Source, error) {
			return sources.New(name, sources.Options{Geo: opts.Geo})
		}
	}
	if opts.TempRoot == "" {
		opts.TempRoot = "."
	}
	if opts.ReleaseInterval == 0 {
		opts.ReleaseInterval = 300 * time.Millisecond
	}
	if opts.ReleaseInterval < 0 {
		opts.ReleaseInterval = 0
	}
	if opts.ThreadPoolSize <= 0 {
		opts.ThreadPoolSize = 10
	}
	if opts.Sleep == nil {
		opts.Sleep = time.Sleep
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Executor{opts: opts}
}

// releaseResult 是单个 release 的内部处理结果。
type releaseResult struct {
	Status            string
	Date              string
	Name              string
	ReleaseID         string
	FailureKind       *contract.FailureKind
	Detail            *string
	PNG               *string
	TIF               *string
	Metadata          *string
	Bounds            *contract.Bounds
	Diagnostics       contract.Diagnostics
	MetadataSource    *string
	MetadataFetchedAt *string
}

// Run 执行一次抓取请求。
//
// Args:
//
//	ctx: 取消上下文。
//	request: v1 请求。
//
// Returns:
//
//	*contract.FetchResult；参数错误时 ExitCode 为 2。
func (e *Executor) Run(ctx context.Context, request *contract.FetchRequest) *contract.FetchResult {
	now := e.opts.Now
	startedAt := now().UTC().Format(time.RFC3339Nano)
	em := newEmitter(request.RequestID, e.opts.EventSink, now)
	for _, warning := range e.opts.StartupWarnings {
		em.logEvent("WARNING", warning)
	}

	info, known := sources.Info(request.Source)
	if !known {
		return e.invalidResult(em, request, startedAt, fmt.Sprintf("未知数据源: %q", request.Source))
	}
	if validation := contract.ValidateRequest(request, info.SupportsHistory); validation != nil {
		return e.invalidResult(em, request, startedAt, validation.Message)
	}
	source, err := e.opts.SourceFactory(request.Source)
	if err != nil {
		return e.invalidResult(em, request, startedAt, err.Error())
	}
	if info.UsageNote != "" {
		em.logEvent("WARNING", "数据源提示: "+info.UsageNote)
	} else if info.Experimental {
		em.logEvent("WARNING", info.DisplayName+" 为实验性数据源，接口可能随时失效")
	}

	effectiveZoom := request.Options.Zoom
	if effectiveZoom < info.MinZoom {
		effectiveZoom = info.MinZoom
	}
	if effectiveZoom > info.MaxZoom {
		effectiveZoom = info.MaxZoom
	}
	if effectiveZoom != request.Options.Zoom {
		em.logEvent("WARNING", fmt.Sprintf(
			"zoom %d 超出数据源 %s 范围，已截断为 %d",
			request.Options.Zoom, request.Source, effectiveZoom,
		))
	}
	outputRoot := e.resolveOutputRoot(request)

	var items []contract.ItemResult
	if len(request.Points) == 1 {
		items = e.runPoint(ctx, em, source, info, request, request.Points[0], 1, effectiveZoom, outputRoot)
	} else {
		items = e.runBatch(ctx, em, info, request, effectiveZoom, outputRoot)
	}
	if items == nil {
		items = []contract.ItemResult{}
	}

	cancelled := ctx.Err() != nil
	status, exitCode := contract.ComputeStatus(items, cancelled)
	diagnostics := aggregateDiagnostics(items)
	result := &contract.FetchResult{
		SchemaVersion: contract.SchemaVersion,
		RequestID:     request.RequestID,
		Status:        status,
		ExitCode:      exitCode,
		StartedAt:     startedAt,
		FinishedAt:    now().UTC().Format(time.RFC3339Nano),
		Items:         items,
		Diagnostics:   diagnostics,
	}
	success := 0
	failed := 0
	for _, item := range items {
		switch item.Status {
		case contract.StatusFailed:
			failed++
		default:
			success++
		}
	}
	total := len(items)
	failureCounts := map[string]int{}
	for _, item := range items {
		for kind, count := range item.Diagnostics.ByKind {
			failureCounts[kind] += count
		}
	}
	summary := map[string]any{
		"mode":           "single",
		"success":        success,
		"failed":         failed,
		"total":          total,
		"total_dates":    total,
		"failure_counts": failureCounts,
		"cancelled":      cancelled,
		"status":         status,
		"exit_code":      exitCode,
	}
	if len(request.Points) > 1 {
		summary["mode"] = "batch"
		summary["total_points"] = len(request.Points)
	}
	em.emit("run_summary", summary)
	return result
}

// invalidResult 构造参数错误结果。
//
// Args:
//
//	em: 事件发送器。
//	request: 请求。
//	startedAt: 开始时间。
//	detail: 错误说明。
//
// Returns:
//
//	*contract.FetchResult，退出码 2。
func (e *Executor) invalidResult(em *emitter, request *contract.FetchRequest, startedAt string, detail string) *contract.FetchResult {
	em.logEvent("ERROR", detail)
	em.emit("run_summary", map[string]any{
		"mode":      "single",
		"success":   0,
		"failed":    0,
		"status":    contract.RunFailed,
		"exit_code": contract.ExitParamError,
		"error":     detail,
	})
	diagnostics := contract.NewDiagnostics()
	diagnostics.Samples = append(diagnostics.Samples, contract.Sample{
		Kind:   string(contract.FailureInternal),
		Detail: detail,
	})
	return &contract.FetchResult{
		SchemaVersion: contract.SchemaVersion,
		RequestID:     request.RequestID,
		Status:        contract.RunFailed,
		ExitCode:      contract.ExitParamError,
		StartedAt:     startedAt,
		FinishedAt:    e.opts.Now().UTC().Format(time.RFC3339Nano),
		Items:         []contract.ItemResult{},
		Diagnostics:   diagnostics,
	}
}

// OutputRoot 返回请求的输出根目录。
//
// Args:
//
//	request: 请求。
//
// Returns:
//
//	输出根目录。
func (e *Executor) OutputRoot(request *contract.FetchRequest) string {
	return e.resolveOutputRoot(request)
}

// resolveOutputRoot 返回请求的输出根目录。
//
// Args:
//
//	request: 请求。
//
// Returns:
//
//	输出根目录。
func (e *Executor) resolveOutputRoot(request *contract.FetchRequest) string {
	if request.Output.Root != nil && *request.Output.Root != "" {
		return *request.Output.Root
	}
	if e.opts.OutputRoot != "" {
		return e.opts.OutputRoot
	}
	if request.Source == "wayback" {
		return filepath.Join("data", "output", "historical")
	}
	return filepath.Join("data", "output", request.Source)
}

// runBatch 按坐标并发执行批量抓取。
//
// Args:
//
//	ctx: 取消上下文。
//	em: 事件发送器。
//	info: 数据源能力。
//	request: 请求。
//	zoom: 生效 zoom。
//	outputRoot: 输出根目录。
//
// Returns:
//
//	按输入顺序展平的结果项。
func (e *Executor) runBatch(ctx context.Context, em *emitter, info contract.SourceInfo, request *contract.FetchRequest, zoom int, outputRoot string) []contract.ItemResult {
	coords := request.Points
	concurrency := request.Options.CoordConcurrency
	if concurrency < 1 {
		concurrency = 1
	}
	results := make([][]contract.ItemResult, len(coords))
	if concurrency <= 1 {
		for index, point := range coords {
			if ctx.Err() != nil {
				break
			}
			source, err := e.opts.SourceFactory(request.Source)
			if err != nil {
				results[index] = []contract.ItemResult{failedMetadataItem(point, zoom, err.Error(), kindFromError(err), "native")}
				continue
			}
			subdir := filepath.Join(outputRoot, sanitizeSubdir(point, index+1))
			results[index] = e.runPoint(ctx, em, source, info, request, point, index+1, zoom, subdir)
			em.emit("coordinate_result", coordinateEvent(point, index+1, subdir, results[index]))
		}
		return flatten(results)
	}
	type job struct {
		index int
		point contract.Point
	}
	jobs := make(chan job)
	var waitGroup sync.WaitGroup
	for worker := 0; worker < concurrency; worker++ {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			for current := range jobs {
				if ctx.Err() != nil {
					continue
				}
				source, err := e.opts.SourceFactory(request.Source)
				if err != nil {
					results[current.index] = []contract.ItemResult{failedMetadataItem(
						current.point, zoom, err.Error(), kindFromError(err), "native",
					)}
					continue
				}
				subdir := filepath.Join(outputRoot, sanitizeSubdir(current.point, current.index+1))
				results[current.index] = e.runPoint(ctx, em, source, info, request, current.point, current.index+1, zoom, subdir)
				em.emit("coordinate_result", coordinateEvent(current.point, current.index+1, subdir, results[current.index]))
			}
		}()
	}
	for index, point := range coords {
		if ctx.Err() != nil {
			break
		}
		jobs <- job{index: index, point: point}
	}
	close(jobs)
	waitGroup.Wait()
	return flatten(results)
}

// flatten 把分组结果按顺序展平。
//
// Args:
//
//	groups: 分组结果。
//
// Returns:
//
//	展平后的结果项。
func flatten(groups [][]contract.ItemResult) []contract.ItemResult {
	items := make([]contract.ItemResult, 0)
	for _, group := range groups {
		items = append(items, group...)
	}
	return items
}

// coordinateEvent 构造 coordinate_result 事件负载。
//
// Args:
//
//	point: 坐标点。
//	index: 1 起始序号。
//	outputDir: 输出目录。
//	items: 该坐标的结果项。
//
// Returns:
//
//	事件负载。
func coordinateEvent(point contract.Point, index int, outputDir string, items []contract.ItemResult) map[string]any {
	success := 0
	failed := 0
	for _, item := range items {
		if item.Status == contract.StatusFailed {
			failed++
		} else {
			success++
		}
	}
	return map[string]any{
		"index":       index,
		"name":        sanitizeSubdir(point, index),
		"lat":         point.Lat,
		"lon":         point.Lon,
		"output_dir":  outputDir,
		"total_dates": len(items),
		"success":     success,
		"failed":      failed,
		"cancelled":   false,
	}
}

// runPoint 处理单个坐标点的全部 release。
//
// Args:
//
//	ctx: 取消上下文。
//	em: 事件发送器。
//	source: 数据源。
//	info: 数据源能力。
//	request: 请求。
//	point: 坐标点。
//	pointIndex: 1 起始序号。
//	zoom: 生效 zoom。
//	outputDir: 输出目录。
//
// Returns:
//
//	结果项列表。
func (e *Executor) runPoint(ctx context.Context, em *emitter, source sources.Source, info contract.SourceInfo, request *contract.FetchRequest, point contract.Point, pointIndex int, zoom int, outputDir string) []contract.ItemResult {
	releases, err := source.AvailableReleases(ctx, point.Lat, point.Lon, zoom)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		kind := kindFromError(err)
		item := failedMetadataItem(point, zoom, err.Error(), kind, "native")
		e.emitDateResult(em, point, pointIndex, item, nil, nil)
		return []contract.ItemResult{item}
	}
	sort.SliceStable(releases, func(i int, j int) bool { return releases[i].Date < releases[j].Date })
	if request.Options.DateStart != nil && request.Options.DateEnd != nil {
		filtered := make([]sources.Release, 0, len(releases))
		for _, release := range releases {
			if release.Date >= *request.Options.DateStart && release.Date <= *request.Options.DateEnd {
				filtered = append(filtered, release)
			}
		}
		releases = filtered
	}
	if len(releases) == 0 {
		detail := "没有可用 release"
		kind := contract.FailureNoReleases
		item := contract.ItemResult{
			PointID:        point.ID,
			PointName:      point.Name,
			Date:           "metadata",
			Status:         contract.StatusFailed,
			FailureKind:    &kind,
			Detail:         &detail,
			EffectiveZoom:  zoom,
			Assets:         contract.Assets{},
			Diagnostics:    contract.NewDiagnostics(),
			MetadataSource: strPtr("native"),
		}
		e.emitDateResult(em, point, pointIndex, item, nil, nil)
		return []contract.ItemResult{item}
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		kind := contract.FailureInternal
		detail := err.Error()
		item := failedMetadataItem(point, zoom, detail, kind, "native")
		e.emitDateResult(em, point, pointIndex, item, nil, nil)
		return []contract.ItemResult{item}
	}

	state := newHashState()
	e.prefillExisting(outputDir, info.Name, releases[0].Date, request, state)

	probeRoot := ""
	if request.Options.Dedup {
		probeRoot = probeRootPath(outputDir, zoom, point.Lat, point.Lon)
		if err := os.MkdirAll(probeRoot, 0o755); err != nil {
			probeRoot = ""
		}
	}
	if probeRoot != "" {
		defer os.RemoveAll(probeRoot)
	}

	items := make([]contract.ItemResult, 0, len(releases))
	for index, release := range releases {
		if ctx.Err() != nil {
			break
		}
		em.emit("progress", map[string]any{
			"scope":       "dates",
			"current":     index + 1,
			"total":       len(releases),
			"date":        release.Date,
			"coord_index": pointIndex,
			"point_id":    point.ID,
			"point_name":  point.Name,
		})
		dateDir := filepath.Join(outputDir, release.Date)
		pngPath := filepath.Join(dateDir, release.Date+".png")
		tifPath := filepath.Join(dateDir, release.Date+".tif")
		if exists(pngPath) && readMetadataSource(dateDir) == info.Name {
			item := e.existingItem(request, point, zoom, release, dateDir, pngPath, tifPath, state)
			items = append(items, item)
			e.emitDateResult(em, point, pointIndex, item, nil, nil)
			continue
		}
		result := e.downloadRelease(
			ctx, source, info, request, point, release, zoom, outputDir, state, probeRoot, em,
		)
		item := e.toItem(point, zoom, release, info.Name, result)
		items = append(items, item)
		e.emitDateResult(em, point, pointIndex, item, result.Diagnostics.ByKind, result.Diagnostics.Samples)
		if e.opts.ReleaseInterval > 0 {
			e.opts.Sleep(e.opts.ReleaseInterval)
		}
	}
	if request.Options.DateStart != nil && request.Options.DateEnd != nil {
		e.logDateRange(outputDir, info.Name, *request.Options.DateStart, *request.Options.DateEnd, em)
	}
	return items
}

// prefillExisting 把输出目录内早于首个候选日期的同源影像加入去重索引。
//
// Args:
//
//	outputDir: 输出目录。
//	sourceName: 数据源名称。
//	firstCandidate: 首个候选日期。
//	request: 请求。
//	state: 去重索引。
func (e *Executor) prefillExisting(outputDir string, sourceName string, firstCandidate string, request *contract.FetchRequest, state *hashState) {
	if request.Options.DateStart != nil || request.Options.DateEnd != nil {
		return
	}
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		dateDir := filepath.Join(outputDir, name)
		pngPath := filepath.Join(dateDir, name+".png")
		if !exists(pngPath) {
			continue
		}
		if readMetadataSource(dateDir) != sourceName {
			continue
		}
		if firstCandidate != "" && name >= firstCandidate {
			continue
		}
		md5, errMD5 := tiles.FileMD5(pngPath)
		if errMD5 != nil {
			continue
		}
		dhash, errDHash := tiles.DHashFromPath(pngPath, tiles.DHashSize)
		if errDHash != nil {
			continue
		}
		state.add(md5, &dhash)
	}
}

// logDateRange 记录日期区间内保留的最早影像日期。
//
// Args:
//
//	outputDir: 输出目录。
//	sourceName: 数据源名称。
//	start: 起始日期。
//	end: 截止日期。
//	em: 事件发送器。
func (e *Executor) logDateRange(outputDir string, sourceName string, start string, end string, em *emitter) {
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return
	}
	kept := make([]string, 0)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		dateDir := filepath.Join(outputDir, name)
		if !exists(filepath.Join(dateDir, name+".png")) {
			continue
		}
		if readMetadataSource(dateDir) != sourceName {
			continue
		}
		if name >= start && name <= end {
			kept = append(kept, name)
		}
	}
	if len(kept) == 0 {
		em.logEvent("WARNING", fmt.Sprintf("[区间校验] 区间 %s ~ %s 内没有可用影像", start, end))
		return
	}
	sort.Strings(kept)
	em.logEvent("INFO", fmt.Sprintf(
		"[区间校验] 区间内最早保留影像日期: %s（区间 %s ~ %s）", kept[0], start, end,
	))
}

// existingItem 处理 “输出已存在” 分支。
//
// Args:
//
//	request: 请求。
//	point: 坐标点。
//	zoom: 生效 zoom。
//	release: release。
//	dateDir: 日期目录。
//	pngPath: PNG 路径。
//	tifPath: GeoTIFF 路径。
//	state: 去重索引。
//
// Returns:
//
//	结果项。
func (e *Executor) existingItem(request *contract.FetchRequest, point contract.Point, zoom int, release sources.Release, dateDir string, pngPath string, tifPath string, state *hashState) contract.ItemResult {
	status := contract.StatusExisting
	if request.Options.Dedup {
		md5, errMD5 := tiles.FileMD5(pngPath)
		if errMD5 == nil {
			dhash, errDHash := tiles.DHashFromPath(pngPath, tiles.DHashSize)
			if errDHash == nil {
				if state.isDuplicate(md5, dhash, tiles.DHashDupThreshold) {
					status = contract.StatusDuplicate
				} else {
					state.add(md5, &dhash)
				}
			}
		}
	}
	metadataPath := filepath.Join(dateDir, "metadata.json")
	var tifValue *string
	if exists(tifPath) {
		tifValue = &tifPath
	}
	return contract.ItemResult{
		PointID:       point.ID,
		PointName:     point.Name,
		Date:          release.Date,
		ReleaseID:     strPtr(release.ID),
		Status:        status,
		FailureKind:   nil,
		Detail:        nil,
		EffectiveZoom: zoom,
		Assets: contract.Assets{
			PNG:      &pngPath,
			TIF:      tifValue,
			Metadata: &metadataPath,
		},
		Bounds:            nil,
		Diagnostics:       contract.NewDiagnostics(),
		MetadataSource:    optionalString(release.MetadataSource, "native"),
		MetadataFetchedAt: optionalStringValue(release.MetadataFetchedAt),
	}
}

// emitDateResult 发送 date_result 事件。
//
// Args:
//
//	em: 事件发送器。
//	point: 坐标点。
//	pointIndex: 1 起始序号。
//	item: 结果项。
//	failureCounts: 瓦片失败分类计数。
//	samples: 失败样本。
func (e *Executor) emitDateResult(em *emitter, point contract.Point, pointIndex int, item contract.ItemResult, failureCounts map[string]int, samples []contract.Sample) {
	if failureCounts == nil {
		failureCounts = map[string]int{}
	}
	if samples == nil {
		samples = []contract.Sample{}
	}
	var kind any
	if item.FailureKind != nil {
		kind = string(*item.FailureKind)
	}
	var detail string
	if item.Detail != nil {
		detail = *item.Detail
	}
	var path any
	if item.Assets.PNG != nil {
		path = *item.Assets.PNG
	}
	em.emit("date_result", map[string]any{
		"coord_index":         pointIndex,
		"point_id":            point.ID,
		"point_name":          point.Name,
		"date":                item.Date,
		"name":                sanitizeSubdir(point, pointIndex),
		"status":              item.Status,
		"kind":                kind,
		"detail":              detail,
		"path":                path,
		"release_id":          item.ReleaseID,
		"bounds":              item.Bounds,
		"metadata_source":     item.MetadataSource,
		"metadata_fetched_at": item.MetadataFetchedAt,
		"failed_tiles":        item.Diagnostics.FailedTiles,
		"tile_failure_counts": failureCounts,
		"samples":             samples,
	})
}

// failedMetadataItem 构造元数据阶段失败项。
//
// Args:
//
//	point: 坐标点。
//	zoom: 生效 zoom。
//	detail: 失败说明。
//	kind: 失败分类。
//	metadataSource: 元数据来源。
//
// Returns:
//
//	结果项。
func failedMetadataItem(point contract.Point, zoom int, detail string, kind contract.FailureKind, metadataSource string) contract.ItemResult {
	detailCopy := detail
	kindCopy := kind
	return contract.ItemResult{
		PointID:           point.ID,
		PointName:         point.Name,
		Date:              "metadata",
		Status:            contract.StatusFailed,
		FailureKind:       &kindCopy,
		Detail:            &detailCopy,
		EffectiveZoom:     zoom,
		Assets:            contract.Assets{},
		Diagnostics:       contract.NewDiagnostics(),
		MetadataSource:    strPtr(metadataSource),
		MetadataFetchedAt: nil,
	}
}

// toItem 把内部结果转换为契约结果项。
//
// Args:
//
//	point: 坐标点。
//	zoom: 生效 zoom。
//	release: release。
//	sourceName: 数据源名称。
//	result: 内部结果。
//
// Returns:
//
//	结果项。
func (e *Executor) toItem(point contract.Point, zoom int, release sources.Release, sourceName string, result releaseResult) contract.ItemResult {
	metadataSource := result.MetadataSource
	if metadataSource == nil {
		metadataSource = optionalString(release.MetadataSource, "native")
	}
	metadataFetchedAt := result.MetadataFetchedAt
	if metadataFetchedAt == nil {
		metadataFetchedAt = optionalStringValue(release.MetadataFetchedAt)
	}
	var releaseID *string
	if result.ReleaseID != "" {
		releaseID = strPtr(result.ReleaseID)
	} else if release.ID != "" {
		releaseID = strPtr(release.ID)
	}
	return contract.ItemResult{
		PointID:       point.ID,
		PointName:     point.Name,
		Date:          result.Date,
		ReleaseID:     releaseID,
		Status:        result.Status,
		FailureKind:   result.FailureKind,
		Detail:        result.Detail,
		EffectiveZoom: zoom,
		Assets: contract.Assets{
			PNG:      result.PNG,
			TIF:      result.TIF,
			Metadata: result.Metadata,
		},
		Bounds:            result.Bounds,
		Diagnostics:       result.Diagnostics,
		MetadataSource:    metadataSource,
		MetadataFetchedAt: metadataFetchedAt,
	}
}

// aggregateDiagnostics 汇总全部结果项诊断。
//
// Args:
//
//	items: 结果项。
//
// Returns:
//
//	聚合诊断。
func aggregateDiagnostics(items []contract.ItemResult) contract.Diagnostics {
	diagnostics := contract.NewDiagnostics()
	for _, item := range items {
		for kind, count := range item.Diagnostics.ByKind {
			diagnostics.ByKind[kind] += count
		}
		diagnostics.FailedTiles += item.Diagnostics.FailedTiles
		for _, sample := range item.Diagnostics.Samples {
			if len(diagnostics.Samples) < 3 {
				diagnostics.Samples = append(diagnostics.Samples, sample)
			}
		}
	}
	return diagnostics
}

// kindFromError 把 source 错误映射为失败分类。
//
// Args:
//
//	err: 错误。
//
// Returns:
//
//	FailureKind。
func kindFromError(err error) contract.FailureKind {
	var providerErr *sources.ProviderError
	if errors.As(err, &providerErr) {
		return providerErr.Kind
	}
	if errors.Is(err, context.Canceled) {
		return contract.FailureCancelled
	}
	return contract.FailureInternal
}

// strPtr 返回字符串指针。
//
// Args:
//
//	value: 字符串。
//
// Returns:
//
//	*string。
func strPtr(value string) *string {
	return &value
}

// optionalString 在值为空时返回默认字符串指针。
//
// Args:
//
//	value: 原值。
//	fallback: 默认值。
//
// Returns:
//
//	*string。
func optionalString(value string, fallback string) *string {
	if value == "" {
		value = fallback
	}
	return strPtr(value)
}

// optionalStringValue 在值为空时返回 nil。
//
// Args:
//
//	value: 原值。
//
// Returns:
//
//	空值返回 nil，否则返回指针。
func optionalStringValue(value string) *string {
	if value == "" {
		return nil
	}
	return strPtr(value)
}

// exists 判断路径是否存在。
//
// Args:
//
//	path: 文件或目录。
//
// Returns:
//
//	True 表示存在。
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
