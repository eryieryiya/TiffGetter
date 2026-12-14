package main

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
	"testing"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/sources"
	"github.com/eryieryiya/tiffgetter-go/internal/tiles"
)

// cliSource 是 CLI 测试使用的假数据源。
type cliSource struct {
	info     contract.SourceInfo
	releases []sources.Release
	baseURL  string
	client   *http.Client
}

// Info 返回数据源能力。
//
// Returns:
//
//	SourceInfo。
func (s *cliSource) Info() contract.SourceInfo {
	return s.info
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
func (s *cliSource) AvailableReleases(ctx context.Context, lat float64, lon float64, zoom int) ([]sources.Release, error) {
	return append([]sources.Release(nil), s.releases...), nil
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
func (s *cliSource) FetchTile(ctx context.Context, z int, x int, y int, release sources.Release) tiles.TileResult {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/%d/%d/%d.png", s.baseURL, z, x, y), nil)
	if err != nil {
		return tiles.Failure(contract.FailureInternal, err.Error(), "", nil)
	}
	response, err := s.client.Do(request)
	if err != nil {
		return tiles.Failure(contract.FailureNetwork, err.Error(), "", nil)
	}
	defer response.Body.Close()
	buffer := &bytes.Buffer{}
	if _, err := buffer.ReadFrom(response.Body); err != nil {
		return tiles.Failure(contract.FailureNetwork, err.Error(), "", nil)
	}
	return tiles.Success(buffer.Bytes(), "")
}

// newCLITileServer 创建返回纯色瓦片的服务器。
//
// Args:
//
//	t: 测试。
//
// Returns:
//
//	*httptest.Server。
func newCLITileServer(t *testing.T) *httptest.Server {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 100, G: 120, B: 140, A: 255})
		}
	}
	encoded := &bytes.Buffer{}
	if err := png.Encode(encoded, img); err != nil {
		t.Fatalf("编码瓦片失败: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		writer.Write(encoded.Bytes())
	}))
	t.Cleanup(server.Close)
	return server
}

// loadFixtureRequest 读取 testdata 请求。
//
// Args:
//
//	t: 测试。
//
// Returns:
//
//	*contract.FetchRequest。
func loadFixtureRequest(t *testing.T) *contract.FetchRequest {
	t.Helper()
	file, err := os.Open(filepath.Join("..", "..", "testdata", "request.json"))
	if err != nil {
		t.Fatalf("打开 fixture 失败: %v", err)
	}
	defer file.Close()
	request, err := contract.DecodeRequest(file)
	if err != nil {
		t.Fatalf("解析 fixture 失败: %v", err)
	}
	return request
}

// TestRunSources 校验 sources 命令输出。
func TestRunSources(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := run([]string{"sources"}, &stdout, &stderr); code != contract.ExitSuccess {
		t.Fatalf("退出码错误: %d %s", code, stderr.String())
	}
	var infos []contract.SourceInfo
	if err := json.Unmarshal(stdout.Bytes(), &infos); err != nil {
		t.Fatalf("输出不是 JSON 数组: %v", err)
	}
	if len(infos) != 5 {
		t.Fatalf("数据源数量错误: %d", len(infos))
	}
}

// TestRunUsageErrors 校验参数错误退出码。
func TestRunUsageErrors(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != contract.ExitParamError {
		t.Fatalf("空参数应返回 2")
	}
	if code := run([]string{"unknown"}, &stdout, &stderr); code != contract.ExitParamError {
		t.Fatalf("未知命令应返回 2")
	}
	if code := run([]string{"serve"}, &stdout, &stderr); code != contract.ExitParamError {
		t.Fatalf("serve 应返回 2")
	}
}

// TestRunFetchCommandErrors 校验 fetch 参数与文件错误。
func TestRunFetchCommandErrors(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := run([]string{"fetch"}, &stdout, &stderr); code != contract.ExitParamError {
		t.Fatalf("缺少 request 应返回 2")
	}
	if code := run([]string{"fetch", "--request", filepath.Join(t.TempDir(), "missing.json")}, &stdout, &stderr); code != contract.ExitParamError {
		t.Fatalf("文件缺失应返回 2")
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if code := run([]string{"fetch", "--request", bad}, &stdout, &stderr); code != contract.ExitParamError {
		t.Fatalf("非法 JSON 应返回 2")
	}
}

// TestRunFetchCLI 校验 CLI fetch 输出事件与结果。
func TestRunFetchCLI(t *testing.T) {
	server := newCLITileServer(t)
	info, _ := sources.Info("wayback")
	source := &cliSource{
		info:     info,
		releases: []sources.Release{{ID: "cli1", Date: "2020-01-01", Name: "2020-01-01", Source: "wayback", Attribution: "Esri", MetadataSource: "online", MetadataFetchedAt: "2026-01-01T00:00:00Z"}},
		baseURL:  server.URL,
		client:   server.Client(),
	}
	factory := func(name string) (sources.Source, error) { return source, nil }
	request := loadFixtureRequest(t)
	root := t.TempDir()
	request.Output.Root = &root
	var stdout bytes.Buffer
	code := runFetch(context.Background(), request, true, factory, nil, &stdout)
	if code != contract.ExitSuccess {
		t.Fatalf("退出码错误: %d\n%s", code, stdout.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) < 3 {
		t.Fatalf("输出行数错误: %d", len(lines))
	}
	eventTypes := map[string]int{}
	for _, line := range lines[:len(lines)-1] {
		var event contract.Event
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("事件不是 JSON: %v\n%s", err, line)
		}
		if event.SchemaVersion != contract.SchemaVersion {
			t.Fatalf("事件 schema 错误: %s", event.SchemaVersion)
		}
		eventTypes[event.Type]++
	}
	if eventTypes["progress"] != 1 || eventTypes["date_result"] != 1 || eventTypes["run_summary"] != 1 {
		t.Fatalf("事件类型错误: %v", eventTypes)
	}
	var result contract.FetchResult
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &result); err != nil {
		t.Fatalf("结果不是 JSON: %v", err)
	}
	if result.ExitCode != contract.ExitSuccess || result.Status != contract.RunSuccess {
		t.Fatalf("结果错误: %+v", result)
	}
	if len(result.Items) != 1 || result.Items[0].Status != contract.StatusSuccess {
		t.Fatalf("结果项错误: %+v", result.Items)
	}
	if _, err := os.Stat(filepath.Join(root, "2020-01-01", "2020-01-01.png")); err != nil {
		t.Fatalf("PNG 未写出: %v", err)
	}
}

// TestRunFetchWithoutEvents 校验 --events 关闭时只输出结果。
func TestRunFetchWithoutEvents(t *testing.T) {
	server := newCLITileServer(t)
	info, _ := sources.Info("esri")
	source := &cliSource{
		info:     info,
		releases: []sources.Release{{ID: "current", Date: "current", Name: "当前影像", Source: "esri", Attribution: "Esri"}},
		baseURL:  server.URL,
		client:   server.Client(),
	}
	factory := func(name string) (sources.Source, error) { return source, nil }
	request := loadFixtureRequest(t)
	request.Source = "esri"
	request.Options.BufferRadiusM = 100
	root := t.TempDir()
	request.Output.Root = &root
	var stdout bytes.Buffer
	code := runFetch(context.Background(), request, false, factory, nil, &stdout)
	if code != contract.ExitSuccess {
		t.Fatalf("退出码错误: %d\n%s", code, stdout.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("应只输出结果行: %d", len(lines))
	}
	var result contract.FetchResult
	if err := json.Unmarshal([]byte(lines[0]), &result); err != nil {
		t.Fatalf("结果解析失败: %v", err)
	}
	if result.RequestID != request.RequestID {
		t.Fatalf("request_id 不匹配")
	}
}

// TestRunFetchValidationExitCode 校验参数错误退出码 2。
func TestRunFetchValidationExitCode(t *testing.T) {
	request := loadFixtureRequest(t)
	request.Options.Zoom = 30
	var stdout bytes.Buffer
	code := runFetch(context.Background(), request, false, nil, nil, &stdout)
	if code != contract.ExitParamError {
		t.Fatalf("退出码错误: %d", code)
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	var result contract.FetchResult
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &result); err != nil {
		t.Fatalf("结果解析失败: %v", err)
	}
	if result.ExitCode != contract.ExitParamError {
		t.Fatalf("结果退出码错误: %d", result.ExitCode)
	}
}

// TestRunCleanup 校验 cleanup 命令。
func TestRunCleanup(t *testing.T) {
	root := t.TempDir()
	tempDir, err := tiles.CreateTempDir(root, "wayback", "2020-01-01")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := run([]string{"cleanup", "--root", root, "--temp-only"}, &stdout, &stderr)
	if code != contract.ExitSuccess {
		t.Fatalf("退出码错误: %d %s", code, stderr.String())
	}
	var result contract.CleanupResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("结果解析失败: %v", err)
	}
	if len(result.Deleted) != 1 || !result.TempOnly {
		t.Fatalf("清理结果错误: %+v", result)
	}
	if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
		t.Fatalf("临时目录未删除: %v", err)
	}
	if code := run([]string{"cleanup"}, &stdout, &stderr); code != contract.ExitParamError {
		t.Fatalf("缺少 --root 应返回 2")
	}
}

// TestRunCleanupExplicitPaths 校验 --path 显式删除。
func TestRunCleanupExplicitPaths(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "somefile.txt")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := run([]string{"cleanup", "--root", root, "--path", target}, &stdout, &stderr)
	if code != contract.ExitSuccess {
		t.Fatalf("退出码错误: %d %s", code, stderr.String())
	}
	var result contract.CleanupResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("结果解析失败: %v", err)
	}
	if len(result.Deleted) != 1 || len(result.Skipped) != 0 {
		t.Fatalf("显式删除结果错误: %+v", result)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("文件未删除")
	}
}

// TestStartSidecarNotRequired 校验无 sidecar 时 fetch 仍可完成原生源。
func TestStartSidecarNotRequired(t *testing.T) {
	server := newCLITileServer(t)
	info, _ := sources.Info("bing")
	source := &cliSource{
		info:     info,
		releases: []sources.Release{{ID: "current", Date: "current", Name: "当前影像", Source: "bing", Attribution: "Bing"}},
		baseURL:  server.URL,
		client:   server.Client(),
	}
	factory := func(name string) (sources.Source, error) { return source, nil }
	request := loadFixtureRequest(t)
	request.Source = "bing"
	request.Options.BufferRadiusM = 100
	root := t.TempDir()
	request.Output.Root = &root
	var stdout bytes.Buffer
	code := runFetch(context.Background(), request, false, factory, nil, &stdout)
	if code != contract.ExitSuccess {
		t.Fatalf("无 sidecar 时原生源应成功: %d", code)
	}
	if _, err := os.Stat(filepath.Join(root, "current", "current.png")); err != nil {
		t.Fatalf("PNG 未写出: %v", err)
	}
}

// TestFetchDurationGuard 校验测试内请求不会长时间阻塞。
func TestFetchDurationGuard(t *testing.T) {
	started := time.Now()
	server := newCLITileServer(t)
	info, _ := sources.Info("esri")
	source := &cliSource{
		info:     info,
		releases: []sources.Release{{ID: "current", Date: "current", Name: "当前影像", Source: "esri", Attribution: "Esri"}},
		baseURL:  server.URL,
		client:   server.Client(),
	}
	factory := func(name string) (sources.Source, error) { return source, nil }
	request := loadFixtureRequest(t)
	request.Source = "esri"
	request.Options.BufferRadiusM = 50
	root := t.TempDir()
	request.Output.Root = &root
	var stdout bytes.Buffer
	if code := runFetch(context.Background(), request, false, factory, nil, &stdout); code != contract.ExitSuccess {
		t.Fatalf("运行失败: %d", code)
	}
	if time.Since(started) > 30*time.Second {
		t.Fatalf("请求耗时异常")
	}
}
