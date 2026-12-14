package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/sources"
	"github.com/eryieryiya/tiffgetter-go/internal/tiles"
)

// renderTile 生成与 release 相关的瓦片 PNG。
//
// Args:
//
//	releaseID: release ID。
//
// Returns:
//
//	PNG 字节。
func renderTile(releaseID string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			if strings.Contains(releaseID, "alt") {
				value := uint8(255 - x)
				img.SetRGBA(x, y, color.RGBA{R: value, G: value, B: value, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 120, G: 130, B: 140, A: 255})
			}
		}
	}
	buffer := &bytes.Buffer{}
	if err := png.Encode(buffer, img); err != nil {
		panic(err)
	}
	return buffer.Bytes()
}

// tileFailFunc 判断某个瓦片是否应强制失败。
type tileFailFunc func(release sources.Release, z int, x int, y int) (tiles.TileResult, bool)

// fakeSource 是基于测试瓦片服务器的假数据源。
type fakeSource struct {
	info       contract.SourceInfo
	releases   []sources.Release
	baseURL    string
	dl         *tiles.Downloader
	fail       tileFailFunc
	releaseErr error
}

// Info 返回数据源能力。
//
// Returns:
//
//	SourceInfo。
func (f *fakeSource) Info() contract.SourceInfo {
	return f.info
}

// AvailableReleases 返回预置 release。
//
// Args:
//
//	ctx: 上下文。
//	lat, lon: 坐标。
//	zoom: 缩放级别。
//
// Returns:
//
//	(release 列表, error)。
func (f *fakeSource) AvailableReleases(ctx context.Context, lat float64, lon float64, zoom int) ([]sources.Release, error) {
	if f.releaseErr != nil {
		return nil, f.releaseErr
	}
	return append([]sources.Release(nil), f.releases...), nil
}

// FetchTile 从测试服务器下载瓦片。
//
// Args:
//
//	ctx: 上下文。
//	z, x, y: 瓦片坐标。
//	release: release。
//
// Returns:
//
//	TileResult。
func (f *fakeSource) FetchTile(ctx context.Context, z int, x int, y int, release sources.Release) tiles.TileResult {
	if f.fail != nil {
		if result, shouldFail := f.fail(release, z, x, y); shouldFail {
			return result
		}
	}
	url := fmt.Sprintf("%s/%s/%d/%d/%d.png", f.baseURL, release.ID, z, x, y)
	return f.dl.Fetch(ctx, url)
}

// newFakeSource 创建假数据源。
//
// Args:
//
//	t: 测试。
//	server: 瓦片服务器。
//	releases: release 列表。
//
// Returns:
//
//	*fakeSource。
func newFakeSource(t *testing.T, server *httptest.Server, releases []sources.Release) *fakeSource {
	t.Helper()
	info, ok := sources.Info("wayback")
	if !ok {
		t.Fatalf("缺少 wayback 数据源描述")
	}
	return &fakeSource{
		info:     info,
		releases: releases,
		baseURL:  server.URL,
		dl: &tiles.Downloader{
			Client:     server.Client(),
			MaxRetries: 0,
			Backoff:    time.Millisecond,
		},
	}
}

// fakeAssetSource 是直接返回整幅影像的假数据源。
type fakeAssetSource struct {
	info     contract.SourceInfo
	releases []sources.Release
}

// Info 返回数据源能力。
//
// Returns:
//
//	SourceInfo。
func (f *fakeAssetSource) Info() contract.SourceInfo {
	return f.info
}

// AvailableReleases 返回预置 release。
//
// Args:
//
//	ctx: 上下文。
//	lat, lon: 坐标。
//	zoom: 缩放级别。
//
// Returns:
//
//	(release 列表, error)。
func (f *fakeAssetSource) AvailableReleases(ctx context.Context, lat float64, lon float64, zoom int) ([]sources.Release, error) {
	return append([]sources.Release(nil), f.releases...), nil
}

// FetchTile 不被调用。
//
// Args:
//
//	ctx: 上下文。
//	z, x, y: 瓦片坐标。
//	release: release。
//
// Returns:
//
//	固定失败。
func (f *fakeAssetSource) FetchTile(ctx context.Context, z int, x int, y int, release sources.Release) tiles.TileResult {
	return tiles.Failure(contract.FailureInterfaceChanged, "not used", "", nil)
}

// DownloadRelease 生成整幅测试 PNG。
//
// Args:
//
//	ctx: 上下文。
//	lat, lon: 坐标。
//	zoom: 缩放级别。
//	bufferRadius: 缓冲半径。
//	release: release。
//	outputDir: 输出目录。
//
// Returns:
//
//	(*sources.ReleaseAsset, error)。
func (f *fakeAssetSource) DownloadRelease(ctx context.Context, lat float64, lon float64, zoom int, bufferRadius int, release sources.Release, outputDir string) (*sources.ReleaseAsset, error) {
	path := filepath.Join(outputDir, release.Date+".png")
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 2), G: uint8(y * 2), B: 90, A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	if err := png.Encode(file, img); err != nil {
		file.Close()
		return nil, err
	}
	file.Close()
	bounds := contract.Bounds{MinLon: lon - 0.01, MinLat: lat - 0.01, MaxLon: lon + 0.01, MaxLat: lat + 0.01}
	return &sources.ReleaseAsset{
		PNG:            path,
		Bounds:         &bounds,
		Status:         contract.StatusSuccess,
		MetadataSource: strPtr("native"),
	}, nil
}

// newTileServer 创建按 release 分发瓦片的测试服务器。
//
// Args:
//
//	t: 测试。
//
// Returns:
//
//	*httptest.Server。
func newTileServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		parts := strings.Split(strings.TrimPrefix(request.URL.Path, "/"), "/")
		releaseID := "unknown"
		if len(parts) > 0 {
			releaseID = parts[0]
		}
		writer.Header().Set("Content-Type", "image/png")
		writer.Write(renderTile(releaseID))
	}))
	t.Cleanup(server.Close)
	return server
}

// collectEvents 收集事件并返回类型列表。
//
// Args:
//
//	events: 事件切片。
//
// Returns:
//
//	(类型列表, 是否严格递增)。
func collectEvents(events []contract.Event) ([]string, bool) {
	types := make([]string, 0, len(events))
	increasing := true
	last := 0
	for _, event := range events {
		types = append(types, event.Type)
		if event.Sequence <= last {
			increasing = false
		}
		last = event.Sequence
		if event.SchemaVersion != contract.SchemaVersion || event.JobID == "" || event.Timestamp == "" {
			increasing = false
		}
	}
	return types, increasing
}

// testRequest 构造单点 wayback 请求。
//
// Args:
//
//	root: 输出目录。
//	lat, lon: 坐标。
//	dedup: 是否去重。
//
// Returns:
//
//	*contract.FetchRequest。
func testRequest(root string, lat float64, lon float64, dedup bool) *contract.FetchRequest {
	return &contract.FetchRequest{
		SchemaVersion: contract.SchemaVersion,
		RequestID:     "req-test",
		Source:        "wayback",
		Points: []contract.Point{
			{ID: "tokyo_tower", Name: "Tokyo Tower", Lat: lat, Lon: lon},
		},
		Options: contract.FetchOptions{
			Zoom:             17,
			BufferRadiusM:    500,
			Dedup:            dedup,
			CoordConcurrency: 1,
		},
		Output: contract.OutputOptions{Root: &root, Layout: "auto"},
	}
}

// testReleases 返回三个测试 release，故意打乱顺序。
//
// Returns:
//
//	release 列表。
func testReleases() []sources.Release {
	return []sources.Release{
		{ID: "r3-alt", Date: "2020-03-01", Name: "2020-03-01", Source: "wayback", Attribution: "Esri", MetadataSource: "online", MetadataFetchedAt: "2026-01-01T00:00:00Z"},
		{ID: "r1", Date: "2020-01-01", Name: "2020-01-01", Source: "wayback", Attribution: "Esri", MetadataSource: "online", MetadataFetchedAt: "2026-01-01T00:00:00Z"},
		{ID: "r2", Date: "2020-02-01", Name: "2020-02-01", Source: "wayback", Attribution: "Esri", MetadataSource: "online", MetadataFetchedAt: "2026-01-01T00:00:00Z"},
	}
}

// TestExecutorSingleDedup 校验单点、去重、输出与 metadata。
func TestExecutorSingleDedup(t *testing.T) {
	server := newTileServer(t)
	source := newFakeSource(t, server, testReleases())
	root := t.TempDir()
	var events []contract.Event
	ex := New(Options{
		SourceFactory: func(name string) (sources.Source, error) { return source, nil },
		EventSink: func(event contract.Event) {
			events = append(events, event)
		},
		ReleaseInterval: -1,
		Now:             func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
	})
	result := ex.Run(context.Background(), testRequest(root, 35.6586, 139.7454, true))
	if result.ExitCode != contract.ExitSuccess || result.Status != contract.RunSuccess {
		t.Fatalf("运行结果错误: %+v", result)
	}
	if len(result.Items) != 3 {
		t.Fatalf("结果项数量错误: %d", len(result.Items))
	}
	if result.Items[0].Date != "2020-01-01" || result.Items[0].Status != contract.StatusSuccess {
		t.Fatalf("第一个 release 错误: %+v", result.Items[0])
	}
	if result.Items[1].Status != contract.StatusDuplicate {
		t.Fatalf("第二个 release 应为 duplicate: %+v", result.Items[1])
	}
	if result.Items[2].Status != contract.StatusSuccess {
		t.Fatalf("第三个 release 应为 success: %+v", result.Items[2])
	}
	pngPath := filepath.Join(root, "2020-01-01", "2020-01-01.png")
	if _, err := os.Stat(pngPath); err != nil {
		t.Fatalf("PNG 未写出: %v", err)
	}
	if result.Items[0].Assets.TIF != nil {
		t.Fatalf("无 sidecar 时 tif 应为 null")
	}
	metadataPath := filepath.Join(root, "2020-01-01", "metadata.json")
	data, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatalf("metadata 未写出: %v", err)
	}
	var metadata map[string]any
	if err := json.Unmarshal(data, &metadata); err != nil {
		t.Fatalf("metadata 解析失败: %v", err)
	}
	if metadata["schema_version"] != contract.SchemaVersion || metadata["source"] != "wayback" {
		t.Fatalf("metadata 基础字段错误: %v", metadata)
	}
	if metadata["release_date"] != "2020-01-01" || metadata["buffer"] != float64(500) {
		t.Fatalf("metadata release 字段错误: %v", metadata)
	}
	if metadata["metadata_source"] != "online" || metadata["metadata_fetched_at"] != "2026-01-01T00:00:00Z" {
		t.Fatalf("metadata 来源字段错误: %v", metadata)
	}
	createdAt, ok := metadata["created_at"].(string)
	if !ok {
		t.Fatalf("created_at 缺失: %v", metadata)
	}
	if _, err := time.Parse("2006-01-02T15:04:05-07:00", createdAt); err != nil {
		t.Fatalf("created_at 格式错误: %v", metadata["created_at"])
	}
	files := metadata["files"].(map[string]any)
	if files["png"] != "2020-01-01.png" || files["tif"] != nil {
		t.Fatalf("metadata files 错误: %v", files)
	}
	diagnostics := metadata["diagnostics"].(map[string]any)
	if diagnostics["failed_tiles"] != float64(0) {
		t.Fatalf("diagnostics 错误: %v", diagnostics)
	}
	width, height, err := tiles.ImageSize(pngPath)
	if err != nil {
		t.Fatalf("读取 PNG 尺寸失败: %v", err)
	}
	if width < 800 || height < 600 {
		t.Fatalf("裁剪尺寸异常: %dx%d", width, height)
	}
	types, increasing := collectEvents(events)
	if !increasing {
		t.Fatalf("事件序号或字段异常: %v", types)
	}
	counts := map[string]int{}
	for _, eventType := range types {
		counts[eventType]++
	}
	if counts["progress"] != 3 || counts["date_result"] != 3 || counts["run_summary"] != 1 {
		t.Fatalf("事件数量错误: %v", counts)
	}
	if result.Diagnostics.FailedTiles != 0 {
		t.Fatalf("聚合诊断错误: %+v", result.Diagnostics)
	}
}

// TestExecutorDedupDisabled 校验 dedup=false 时全部保留。
func TestExecutorDedupDisabled(t *testing.T) {
	server := newTileServer(t)
	source := newFakeSource(t, server, testReleases())
	root := t.TempDir()
	ex := New(Options{
		SourceFactory:   func(name string) (sources.Source, error) { return source, nil },
		ReleaseInterval: -1,
	})
	result := ex.Run(context.Background(), testRequest(root, 35.6586, 139.7454, false))
	if result.ExitCode != contract.ExitSuccess {
		t.Fatalf("运行失败: %+v", result)
	}
	if len(result.Items) != 3 {
		t.Fatalf("结果数量错误: %d", len(result.Items))
	}
	for _, item := range result.Items {
		if item.Status != contract.StatusSuccess {
			t.Fatalf("dedup=false 应全部成功: %+v", item)
		}
	}
	for _, date := range []string{"2020-01-01", "2020-02-01", "2020-03-01"} {
		if _, err := os.Stat(filepath.Join(root, date, date+".png")); err != nil {
			t.Fatalf("%s 输出缺失: %v", date, err)
		}
	}
}

// TestExecutorExisting 校验重复运行命中 existing/duplicate。
func TestExecutorExisting(t *testing.T) {
	server := newTileServer(t)
	source := newFakeSource(t, server, testReleases())
	root := t.TempDir()
	ex := New(Options{
		SourceFactory:   func(name string) (sources.Source, error) { return source, nil },
		ReleaseInterval: -1,
	})
	first := ex.Run(context.Background(), testRequest(root, 35.6586, 139.7454, true))
	if first.ExitCode != contract.ExitSuccess {
		t.Fatalf("首次运行失败: %+v", first)
	}
	second := ex.Run(context.Background(), testRequest(root, 35.6586, 139.7454, true))
	if second.ExitCode != contract.ExitSuccess {
		t.Fatalf("二次运行失败: %+v", second)
	}
	if len(second.Items) != 3 {
		t.Fatalf("二次结果数量错误: %d", len(second.Items))
	}
	if second.Items[0].Status != contract.StatusExisting {
		t.Fatalf("首个应 existing: %+v", second.Items[0])
	}
	if second.Items[1].Status != contract.StatusDuplicate {
		t.Fatalf("第二个应 duplicate: %+v", second.Items[1])
	}
	if second.Items[2].Status != contract.StatusExisting {
		t.Fatalf("第三个应 existing: %+v", second.Items[2])
	}
	if second.Items[0].Assets.PNG == nil {
		t.Fatalf("existing 应返回 PNG 路径")
	}
}

// TestExecutorCancelled 校验取消状态与退出码。
func TestExecutorCancelled(t *testing.T) {
	server := newTileServer(t)
	source := newFakeSource(t, server, testReleases())
	root := t.TempDir()
	ex := New(Options{
		SourceFactory:   func(name string) (sources.Source, error) { return source, nil },
		ReleaseInterval: -1,
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := ex.Run(ctx, testRequest(root, 35.6586, 139.7454, true))
	if result.Status != contract.RunCancelled || result.ExitCode != contract.ExitCancelled {
		t.Fatalf("取消结果错误: %+v", result)
	}
	if len(result.Items) != 0 {
		t.Fatalf("取消后不应有结果项: %d", len(result.Items))
	}
	if result.Items == nil {
		t.Fatalf("取消结果 items 应为空数组而非 null")
	}
}

// TestExecutorIncompleteTiles 校验瓦片缺失分类。
func TestExecutorIncompleteTiles(t *testing.T) {
	server := newTileServer(t)
	source := newFakeSource(t, server, testReleases()[:1])
	source.fail = func(release sources.Release, z int, x int, y int) (tiles.TileResult, bool) {
		xMin, _, _, yMax, err := tiles.GetTileCoords(35.6586, 139.7454, 17, 500)
		if err != nil {
			return tiles.TileResult{}, false
		}
		if x == xMin && y == yMax {
			return tiles.Failure(contract.FailureNetwork, "模拟失败", "http://fake", nil), true
		}
		return tiles.TileResult{}, false
	}
	root := t.TempDir()
	ex := New(Options{
		SourceFactory:   func(name string) (sources.Source, error) { return source, nil },
		ReleaseInterval: -1,
	})
	result := ex.Run(context.Background(), testRequest(root, 35.6586, 139.7454, false))
	if len(result.Items) != 1 {
		t.Fatalf("结果数量错误: %d", len(result.Items))
	}
	item := result.Items[0]
	if item.Status != contract.StatusFailed || item.FailureKind == nil || *item.FailureKind != contract.FailureIncompleteTiles {
		t.Fatalf("应判定 incomplete_tiles: %+v", item)
	}
	if item.Diagnostics.FailedTiles != 1 || item.Diagnostics.ByKind["network"] != 1 {
		t.Fatalf("诊断错误: %+v", item.Diagnostics)
	}
	if result.ExitCode != contract.ExitFailed {
		t.Fatalf("退出码错误: %d", result.ExitCode)
	}
}

// TestExecutorInterfaceChanged 校验全部接口变更时退出码 5。
func TestExecutorInterfaceChanged(t *testing.T) {
	server := newTileServer(t)
	source := newFakeSource(t, server, testReleases()[:1])
	source.fail = func(release sources.Release, z int, x int, y int) (tiles.TileResult, bool) {
		return tiles.Failure(contract.FailureInterfaceChanged, "接口变更", "http://fake", nil), true
	}
	root := t.TempDir()
	ex := New(Options{
		SourceFactory:   func(name string) (sources.Source, error) { return source, nil },
		ReleaseInterval: -1,
	})
	result := ex.Run(context.Background(), testRequest(root, 35.6586, 139.7454, false))
	if result.ExitCode != contract.ExitInterfaceChanged {
		t.Fatalf("退出码应为 5: %+v", result)
	}
	if result.Items[0].FailureKind == nil || *result.Items[0].FailureKind != contract.FailureInterfaceChanged {
		t.Fatalf("失败分类错误: %+v", result.Items[0])
	}
}

// TestExecutorNoReleases 校验无 release。
func TestExecutorNoReleases(t *testing.T) {
	server := newTileServer(t)
	source := newFakeSource(t, server, nil)
	root := t.TempDir()
	ex := New(Options{
		SourceFactory:   func(name string) (sources.Source, error) { return source, nil },
		ReleaseInterval: -1,
	})
	result := ex.Run(context.Background(), testRequest(root, 35.6586, 139.7454, true))
	if result.ExitCode != contract.ExitFailed {
		t.Fatalf("退出码错误: %+v", result)
	}
	item := result.Items[0]
	if item.FailureKind == nil || *item.FailureKind != contract.FailureNoReleases || item.Date != "metadata" {
		t.Fatalf("no_releases 结果错误: %+v", item)
	}
}

// TestExecutorMetadataFailure 校验元数据错误映射。
func TestExecutorMetadataFailure(t *testing.T) {
	server := newTileServer(t)
	source := newFakeSource(t, server, nil)
	source.releaseErr = &sources.ProviderError{Kind: contract.FailureInterfaceChanged, Detail: "接口变更"}
	root := t.TempDir()
	ex := New(Options{
		SourceFactory:   func(name string) (sources.Source, error) { return source, nil },
		ReleaseInterval: -1,
	})
	result := ex.Run(context.Background(), testRequest(root, 35.6586, 139.7454, true))
	if result.ExitCode != contract.ExitInterfaceChanged {
		t.Fatalf("退出码应为 5: %+v", result)
	}
	if result.Items[0].Date != "metadata" || result.Items[0].Status != contract.StatusFailed {
		t.Fatalf("元数据失败项错误: %+v", result.Items[0])
	}
}

// TestExecutorValidationError 校验参数错误退出码 2。
func TestExecutorValidationError(t *testing.T) {
	request := testRequest(t.TempDir(), 35.6586, 139.7454, true)
	request.Options.Zoom = 30
	ex := New(Options{})
	result := ex.Run(context.Background(), request)
	if result.ExitCode != contract.ExitParamError || result.Status != contract.RunFailed {
		t.Fatalf("参数错误结果错误: %+v", result)
	}
	if len(result.Items) != 0 {
		t.Fatalf("参数错误不应产生结果项")
	}
	if len(result.Diagnostics.Samples) != 1 {
		t.Fatalf("应记录错误样本: %+v", result.Diagnostics)
	}
	unknown := testRequest(t.TempDir(), 0, 0, true)
	unknown.Source = "unknown"
	result = ex.Run(context.Background(), unknown)
	if result.ExitCode != contract.ExitParamError {
		t.Fatalf("未知数据源应返回 2: %+v", result)
	}
}

// TestExecutorBatch 校验批量并发与顺序。
func TestExecutorBatch(t *testing.T) {
	server := newTileServer(t)
	source := newFakeSource(t, server, testReleases()[:1])
	root := t.TempDir()
	request := &contract.FetchRequest{
		SchemaVersion: contract.SchemaVersion,
		RequestID:     "req-batch",
		Source:        "wayback",
		Points: []contract.Point{
			{ID: "p1", Name: "Point 1", Lat: 35.6586, Lon: 139.7454},
			{ID: "p2", Name: "Point 2", Lat: 35.7000, Lon: 139.8000},
		},
		Options: contract.FetchOptions{
			Zoom:             17,
			BufferRadiusM:    500,
			Dedup:            false,
			CoordConcurrency: 2,
		},
		Output: contract.OutputOptions{Root: &root, Layout: "auto"},
	}
	var events []contract.Event
	var eventMu sync.Mutex
	ex := New(Options{
		SourceFactory:   func(name string) (sources.Source, error) { return source, nil },
		ReleaseInterval: -1,
		EventSink: func(event contract.Event) {
			eventMu.Lock()
			events = append(events, event)
			eventMu.Unlock()
		},
	})
	result := ex.Run(context.Background(), request)
	if result.ExitCode != contract.ExitSuccess {
		t.Fatalf("批量运行失败: %+v", result)
	}
	if len(result.Items) != 2 {
		t.Fatalf("结果数量错误: %d", len(result.Items))
	}
	if result.Items[0].PointID != "p1" || result.Items[1].PointID != "p2" {
		t.Fatalf("批量顺序错误: %+v", result.Items)
	}
	for _, subdir := range []string{"p1", "p2"} {
		if _, err := os.Stat(filepath.Join(root, subdir, "2020-03-01", "2020-03-01.png")); err != nil {
			t.Fatalf("%s 输出缺失: %v", subdir, err)
		}
	}
	eventMu.Lock()
	defer eventMu.Unlock()
	coordinateEvents := 0
	for _, event := range events {
		if event.Type == "coordinate_result" {
			coordinateEvents++
		}
	}
	if coordinateEvents != 2 {
		t.Fatalf("coordinate_result 数量错误: %d", coordinateEvents)
	}
	if len(result.Items) == 2 && result.Items[0].EffectiveZoom != 17 {
		t.Fatalf("effective zoom 错误: %d", result.Items[0].EffectiveZoom)
	}
}

// TestExecutorZoomClamp 校验 zoom 截断到数据源范围。
func TestExecutorZoomClamp(t *testing.T) {
	server := newTileServer(t)
	info, _ := sources.Info("osm")
	source := &fakeSource{
		info:     info,
		releases: []sources.Release{{ID: "current", Date: "current", Name: "当前", Source: "osm"}},
		baseURL:  server.URL,
		dl:       &tiles.Downloader{Client: server.Client(), MaxRetries: 0},
	}
	root := t.TempDir()
	request := testRequest(root, 35.6586, 139.7454, false)
	request.Source = "osm"
	request.Options.Zoom = 20
	request.Options.BufferRadiusM = 50
	ex := New(Options{
		SourceFactory:   func(name string) (sources.Source, error) { return source, nil },
		ReleaseInterval: -1,
	})
	result := ex.Run(context.Background(), request)
	if result.ExitCode != contract.ExitSuccess {
		t.Fatalf("运行失败: %+v", result)
	}
	if result.Items[0].EffectiveZoom != 19 {
		t.Fatalf("zoom 应截断为 19: %d", result.Items[0].EffectiveZoom)
	}
}

// TestExecutorGoogleAsset 校验采用 sidecar 整幅资产。
func TestExecutorGoogleAsset(t *testing.T) {
	info, ok := sources.Info("google")
	if !ok {
		t.Fatalf("缺少 google 数据源")
	}
	source := &fakeAssetSource{
		info:     info,
		releases: []sources.Release{{ID: "g1", Date: "2005-01-01", Name: "2005-01-01", Source: "google", Attribution: "Google"}},
	}
	root := t.TempDir()
	request := &contract.FetchRequest{
		SchemaVersion: contract.SchemaVersion,
		RequestID:     "req-google",
		Source:        "google",
		Points:        []contract.Point{{ID: "p1", Name: "P1", Lat: 35.6586, Lon: 139.7454}},
		Options:       contract.FetchOptions{Zoom: 17, BufferRadiusM: 500, Dedup: true, CoordConcurrency: 1},
		Output:        contract.OutputOptions{Root: &root, Layout: "auto"},
	}
	ex := New(Options{
		SourceFactory:   func(name string) (sources.Source, error) { return source, nil },
		ReleaseInterval: -1,
	})
	result := ex.Run(context.Background(), request)
	if result.ExitCode != contract.ExitSuccess {
		t.Fatalf("Google 资产运行失败: %+v", result)
	}
	item := result.Items[0]
	if item.Status != contract.StatusSuccess || item.Assets.PNG == nil {
		t.Fatalf("Google 资产结果错误: %+v", item)
	}
	if item.Bounds == nil || absFloat(item.Bounds.MinLon-139.7354) > 1e-9 {
		t.Fatalf("Google 边界错误: %+v", item.Bounds)
	}
	pngPath := filepath.Join(root, "2005-01-01", "2005-01-01.png")
	if _, err := os.Stat(pngPath); err != nil {
		t.Fatalf("Google PNG 未写出: %v", err)
	}
	width, height, err := tiles.ImageSize(pngPath)
	if err != nil || width != 128 || height != 128 {
		t.Fatalf("Google PNG 尺寸错误: %dx%d %v", width, height, err)
	}
	metadataPath := filepath.Join(root, "2005-01-01", "metadata.json")
	data, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatalf("Google metadata 未写出: %v", err)
	}
	if !strings.Contains(string(data), `"source": "google"`) {
		t.Fatalf("Google metadata source 错误: %s", data)
	}
}

// TestSanitizeSubdir 校验子目录名清洗。
func TestSanitizeSubdir(t *testing.T) {
	cases := []struct {
		name  string
		point contract.Point
		index int
		want  string
	}{
		{name: "normal", point: contract.Point{ID: "tokyo_tower"}, index: 1, want: "tokyo_tower"},
		{name: "invalid", point: contract.Point{ID: `a/b:c*d?e"f<g>h|i`}, index: 1, want: "a_b_c_d_e_f_g_h_i"},
		{name: "spaces", point: contract.Point{ID: "a  b"}, index: 1, want: "a_b"},
		{name: "trim", point: contract.Point{Name: "..name.."}, index: 2, want: "name"},
		{name: "fallback", point: contract.Point{Lat: 35.1234567, Lon: 139.7654321}, index: 3, want: "point_3_35.123457_139.765432"},
		{name: "empty", point: contract.Point{}, index: 4, want: "point_4_0.000000_0.000000"},
	}
	for _, testCase := range cases {
		got := sanitizeSubdir(testCase.point, testCase.index)
		if got != testCase.want {
			t.Fatalf("%s: got %q want %q", testCase.name, got, testCase.want)
		}
	}
	long := strings.Repeat("a", 70)
	got := sanitizeSubdir(contract.Point{ID: long}, 1)
	if len(got) != 64 {
		t.Fatalf("截断长度错误: %d", len(got))
	}
}

// TestProbeRootPath 校验预筛目录命名。
func TestProbeRootPath(t *testing.T) {
	got := probeRootPath("out", 17, -33.8568, 151.2153)
	expected := filepath.Join("out", "_probe_17_m33p85680_151p21530")
	if got != expected {
		t.Fatalf("预筛目录错误: %s", got)
	}
}

// TestReadMetadataSource 校验 metadata 缺失回退。
func TestReadMetadataSource(t *testing.T) {
	if readMetadataSource(t.TempDir()) != "wayback" {
		t.Fatalf("缺失 metadata 应回退 wayback")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "metadata.json"), []byte(`{"source": ""}`), 0o644); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if readMetadataSource(dir) != "wayback" {
		t.Fatalf("空 source 应回退 wayback")
	}
	if err := os.WriteFile(filepath.Join(dir, "metadata.json"), []byte(`{"source": "esri"}`), 0o644); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if readMetadataSource(dir) != "esri" {
		t.Fatalf("source 读取错误")
	}
}

// TestScanAndCleanup 校验残留扫描与清理。
func TestScanAndCleanup(t *testing.T) {
	root := t.TempDir()
	tempDir, err := tiles.CreateTempDir(root, "wayback", "2020-01-01")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "tile_0_0_17.png"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	releaseDir := filepath.Join(root, "data", "output", "p1", "2020-01-01")
	if err := os.MkdirAll(releaseDir, 0o755); err != nil {
		t.Fatalf("创建 release 目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(releaseDir, "2020-01-01.png"), []byte("png"), 0o644); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	residuals := ScanResiduals(root)
	if len(residuals) != 2 {
		t.Fatalf("残留数量错误: %d %+v", len(residuals), residuals)
	}
	result := Cleanup([]string{residuals[0].Path, residuals[1].Path}, true)
	if len(result.Deleted) != 1 || len(result.Skipped) != 1 {
		t.Fatalf("temp-only 清理错误: %+v", result)
	}
	remaining := ScanResiduals(root)
	if len(remaining) != 1 {
		t.Fatalf("temp-only 后残留数量错误: %d", len(remaining))
	}
	result = Cleanup([]string{remaining[0].Path}, false)
	if len(result.Deleted) != 1 || len(result.Failed) != 0 {
		t.Fatalf("全量清理错误: %+v", result)
	}
	if len(ScanResiduals(root)) != 0 {
		t.Fatalf("清理后仍有残留")
	}
	if len(Cleanup([]string{filepath.Join(root, "missing")}, false).Failed) != 1 {
		t.Fatalf("缺失路径应记录失败")
	}
}

// TestAggregateDiagnostics 校验诊断聚合与样本上限。
func TestAggregateDiagnostics(t *testing.T) {
	status := int(500)
	items := []contract.ItemResult{
		{Diagnostics: contract.Diagnostics{ByKind: map[string]int{"server": 2}, FailedTiles: 2, Samples: []contract.Sample{{Kind: "server", HTTPStatus: &status}}}},
		{Diagnostics: contract.Diagnostics{ByKind: map[string]int{"network": 1}, FailedTiles: 1, Samples: []contract.Sample{{Kind: "network"}, {Kind: "server"}}}},
		{Diagnostics: contract.Diagnostics{ByKind: map[string]int{"network": 4}, FailedTiles: 4, Samples: []contract.Sample{{Kind: "network"}}}},
	}
	diagnostics := aggregateDiagnostics(items)
	if diagnostics.ByKind["server"] != 2 || diagnostics.ByKind["network"] != 5 {
		t.Fatalf("分类汇总错误: %+v", diagnostics.ByKind)
	}
	if diagnostics.FailedTiles != 7 {
		t.Fatalf("失败瓦片总数错误: %d", diagnostics.FailedTiles)
	}
	if len(diagnostics.Samples) != 3 {
		t.Fatalf("样本上限错误: %d", len(diagnostics.Samples))
	}
}

// absFloat 返回浮点绝对值。
//
// Args:
//
//	value: 数值。
//
// Returns:
//
//	绝对值。
func absFloat(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
}
