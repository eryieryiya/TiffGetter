package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tg "github.com/eryieryiya/tiffgetter-go"
)

// newTestHandler 创建测试用 Web 处理器与任务请求捕获器。
//
// Args:
//
//	t: 测试上下文。
//	root: 输出根目录。
//
// Returns:
//
//	(http.Handler, *[]byte)。
func newTestHandler(t *testing.T, root string) (http.Handler, *[]byte) {
	t.Helper()
	captured := make([]byte, 0)
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("读取转发请求失败: %v", err)
		}
		captured = body
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"job_id":"job-1","status":"running"}`))
	})
	dist := filepath.Join(t.TempDir(), "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatalf("创建静态目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("web-index"), 0o644); err != nil {
		t.Fatalf("写入入口文件失败: %v", err)
	}
	handler := New(Config{
		OutputRoot:   root,
		PythonPath:   "python",
		ContractPath: filepath.Join(root, "contract"),
		DistDir:      dist,
	}, api)
	return handler, &captured
}

// jobJSON 返回单点任务请求 JSON。
//
// Args:
//
//	root: 输出子目录。
//	layout: 输出布局。
//
// Returns:
//
//	请求 JSON 文本。
func jobJSON(root string, layout string) string {
	return `{"schema_version":"1.0","request_id":"req-1","source":"wayback","points":[{"id":"p1","name":"Tokyo","lat":35.6586,"lon":139.7454}],"options":{"zoom":18,"buffer_radius_m":500,"date_start":null,"date_end":null,"dedup":true,"coord_concurrency":1},"output":{"root":` + quote(root) + `,"layout":` + quote(layout) + `}}`
}

// quote 返回 JSON 字符串字面量。
//
// Args:
//
//	value: 原始字符串。
//
// Returns:
//
//	JSON 字符串。
func quote(value string) string {
	data, _ := json.Marshal(value)
	return string(data)
}

// TestCreateJobRewritesRelativeRoot 校验相对子目录被解析到输出根下。
func TestCreateJobRewritesRelativeRoot(t *testing.T) {
	root := t.TempDir()
	handler, captured := newTestHandler(t, root)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/jobs", strings.NewReader(jobJSON("historical", "explicit")))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("状态码错误: %d %s", recorder.Code, recorder.Body.String())
	}
	var forwarded tg.FetchRequest
	if err := json.Unmarshal(*captured, &forwarded); err != nil {
		t.Fatalf("转发请求非法: %v", err)
	}
	want := filepath.Join(root, "historical")
	if forwarded.Output.Root == nil || *forwarded.Output.Root != want {
		t.Fatalf("输出根未重写: %+v，期望 %s", forwarded.Output.Root, want)
	}
	if forwarded.Output.Layout != "explicit" {
		t.Fatalf("输出布局错误: %s", forwarded.Output.Layout)
	}
}

// TestCreateJobRejectsOutputEscapes 校验绝对路径与越界子目录被拒绝。
func TestCreateJobRejectsOutputEscapes(t *testing.T) {
	root := t.TempDir()
	handler, _ := newTestHandler(t, root)
	cases := []string{
		filepath.Join(root, "absolute"),
		"../outside",
		"nested/../../outside",
		"C:/temp/outside",
		"/tmp/outside",
	}
	for _, output := range cases {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/jobs", strings.NewReader(jobJSON(output, "explicit")))
		request.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("路径 %q 应返回 400，实际 %d", output, recorder.Code)
		}
	}
}

// TestCreateJobRejectsUnknownField 校验未知道具字段被拒绝。
func TestCreateJobRejectsUnknownField(t *testing.T) {
	root := t.TempDir()
	handler, _ := newTestHandler(t, root)
	body := strings.Replace(jobJSON("historical", "explicit"), `"source":"wayback"`, `"source":"wayback","extra":1`, 1)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/jobs", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("未知字段应返回 400，实际 %d", recorder.Code)
	}
}

// TestCORSRestrictedToViteOrigins 校验仅 Vite 源获得 CORS 头。
func TestCORSRestrictedToViteOrigins(t *testing.T) {
	root := t.TempDir()
	handler, _ := newTestHandler(t, root)
	allowed := httptest.NewRecorder()
	allowedRequest := httptest.NewRequest(http.MethodOptions, "/api/v1/jobs", nil)
	allowedRequest.Header.Set("Origin", "http://127.0.0.1:5173")
	handler.ServeHTTP(allowed, allowedRequest)
	if allowed.Code != http.StatusNoContent {
		t.Fatalf("预检状态码错误: %d", allowed.Code)
	}
	if allowed.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:5173" {
		t.Fatalf("缺少 CORS 头: %v", allowed.Header())
	}
	denied := httptest.NewRecorder()
	deniedRequest := httptest.NewRequest(http.MethodGet, "/api/v1/sources", nil)
	deniedRequest.Header.Set("Origin", "http://evil.example.com")
	handler.ServeHTTP(denied, deniedRequest)
	if denied.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("非 Vite 源不应获得 CORS 头")
	}
}

// TestStaticServesIndexAndAsset 校验静态文件与 SPA 回退。
func TestStaticServesIndexAndAsset(t *testing.T) {
	root := t.TempDir()
	handler, _ := newTestHandler(t, root)
	dist := filepath.Join(filepath.Dir(root), "dist")
	_ = dist
	indexRecorder := httptest.NewRecorder()
	handler.ServeHTTP(indexRecorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if indexRecorder.Code != http.StatusOK || !strings.Contains(indexRecorder.Body.String(), "web-index") {
		t.Fatalf("根路径未返回入口: %d %s", indexRecorder.Code, indexRecorder.Body.String())
	}
	spaRecorder := httptest.NewRecorder()
	handler.ServeHTTP(spaRecorder, httptest.NewRequest(http.MethodGet, "/workspace/single", nil))
	if spaRecorder.Code != http.StatusOK || !strings.Contains(spaRecorder.Body.String(), "web-index") {
		t.Fatalf("SPA 路由未回退入口: %d %s", spaRecorder.Code, spaRecorder.Body.String())
	}
	missingRecorder := httptest.NewRecorder()
	handler.ServeHTTP(missingRecorder, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil))
	if missingRecorder.Code != http.StatusNotFound {
		t.Fatalf("缺失资源应返回 404，实际 %d", missingRecorder.Code)
	}
}

// TestScanCleanupIncludesReleaseAndTempDirs 校验扫描同时覆盖临时目录与 release 目录。
func TestScanCleanupIncludesReleaseAndTempDirs(t *testing.T) {
	root := t.TempDir()
	tempDir := filepath.Join(root, "temp_tiles_wayback_2024-08-15_1")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	heartbeat := filepath.Join(tempDir, ".active")
	if err := os.WriteFile(heartbeat, []byte(""), 0o644); err != nil {
		t.Fatalf("创建心跳失败: %v", err)
	}
	releaseDir := filepath.Join(root, "historical", "2024-08-15")
	if err := os.MkdirAll(releaseDir, 0o755); err != nil {
		t.Fatalf("创建 release 目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(releaseDir, "metadata.json"), []byte("{}"), 0o644); err != nil {
		t.Fatalf("写入 metadata 失败: %v", err)
	}
	handler, _ := newTestHandler(t, root)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/cleanup/scan", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("扫描状态码错误: %d", recorder.Code)
	}
	var response cleanupScanResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("扫描响应非法: %v", err)
	}
	foundTemp := false
	foundRelease := false
	for _, item := range response.Items {
		if item.Kind == "temp_tiles" && item.Active {
			foundTemp = true
		}
		if item.Kind == "historical_date" && item.Path == releaseDir {
			foundRelease = true
		}
	}
	if !foundTemp || !foundRelease {
		t.Fatalf("扫描结果不完整: %+v", response.Items)
	}
}

// TestRunCleanupRejectsEscapeAndActive 校验清理拒绝越界路径与使用中的临时目录。
func TestRunCleanupRejectsEscapeAndActive(t *testing.T) {
	root := t.TempDir()
	tempDir := filepath.Join(root, "temp_tiles_wayback_2024-08-15_1")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	heartbeat := filepath.Join(tempDir, ".active")
	if err := os.WriteFile(heartbeat, []byte(""), 0o644); err != nil {
		t.Fatalf("创建心跳失败: %v", err)
	}
	handler, _ := newTestHandler(t, root)
	escape := httptest.NewRecorder()
	handler.ServeHTTP(escape, httptest.NewRequest(http.MethodPost, "/api/v1/cleanup", strings.NewReader(`{"paths":["../outside"],"temp_only":false}`)))
	if escape.Code != http.StatusBadRequest {
		t.Fatalf("越界路径应返回 400，实际 %d", escape.Code)
	}
	active := httptest.NewRecorder()
	handler.ServeHTTP(active, httptest.NewRequest(http.MethodPost, "/api/v1/cleanup", strings.NewReader(`{"paths":[`+quote(tempDir)+`],"temp_only":false}`)))
	if active.Code != http.StatusBadRequest {
		t.Fatalf("使用中的临时目录应返回 400，实际 %d", active.Code)
	}
	if _, err := os.Stat(tempDir); err != nil {
		t.Fatalf("使用中的临时目录不应被删除: %v", err)
	}
}

// TestPreflightReportsWritableOutput 校验预检返回输出根与可写状态。
func TestPreflightReportsWritableOutput(t *testing.T) {
	root := t.TempDir()
	handler, _ := newTestHandler(t, root)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/preflight", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("预检状态码错误: %d", recorder.Code)
	}
	var response preflightResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("预检响应非法: %v", err)
	}
	if response.SchemaVersion != schemaVersion || !response.OutputWritable {
		t.Fatalf("预检结果错误: %+v", response)
	}
	if response.OutputRoot != root {
		t.Fatalf("输出根错误: %s", response.OutputRoot)
	}
}

// TestReleaseDirsExcludeTempAndNested 校验补充扫描不会重复收录目录。
func TestReleaseDirsExcludeTempAndNested(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "batch", "point_1", "2024-08-15")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(nested, "2024-08-15.png"), []byte("png"), 0o644); err != nil {
		t.Fatalf("写入 PNG 失败: %v", err)
	}
	items := make([]tg.CleanupItem, 0)
	seen := map[string]bool{}
	start := time.Now()
	collectReleaseDirs(root, 0, seen, &items)
	if len(items) != 1 || items[0].Path != nested {
		t.Fatalf("release 扫描错误: %+v", items)
	}
	if items[0].MTime < float64(start.Add(-time.Minute).Unix()) {
		t.Fatalf("mtime 非法: %f", items[0].MTime)
	}
}
