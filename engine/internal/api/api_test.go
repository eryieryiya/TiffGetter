package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/jobs"
)

// apiRunner 是 API 测试使用的假执行器。
type apiRunner struct {
	events  []contract.Event
	result  contract.FetchResult
	block   chan struct{}
	started chan struct{}
	once    sync.Once
	root    string
}

// Fetch 发送预置事件并返回预置结果。
//
// Args:
//
//	ctx: 取消上下文。
//	req: 抓取请求。
//	sink: 事件接收函数。
//
// Returns:
//
//	(FetchResult, error)。
func (r *apiRunner) Fetch(ctx context.Context, req contract.FetchRequest, sink func(contract.Event)) (contract.FetchResult, error) {
	r.once.Do(func() {
		if r.started != nil {
			close(r.started)
		}
	})
	for _, event := range r.events {
		sink(event)
	}
	if r.block != nil {
		select {
		case <-r.block:
		case <-ctx.Done():
			return cancelledFetchResult(), nil
		}
	}
	if ctx.Err() != nil {
		return cancelledFetchResult(), nil
	}
	return r.result, nil
}

// OutputRoot 返回任务输出根目录。
//
// Args:
//
//	req: 抓取请求。
//
// Returns:
//
//	输出根目录。
func (r *apiRunner) OutputRoot(req contract.FetchRequest) string {
	return r.root
}

// cancelledFetchResult 构造取消结果。
//
// Returns:
//
//	FetchResult。
func cancelledFetchResult() contract.FetchResult {
	return contract.FetchResult{
		SchemaVersion: contract.SchemaVersion,
		Status:        contract.RunCancelled,
		ExitCode:      contract.ExitCancelled,
		Items:         []contract.ItemResult{},
		Diagnostics:   contract.NewDiagnostics(),
	}
}

// successFetchResult 构造成功结果。
//
// Returns:
//
//	FetchResult。
func successFetchResult() contract.FetchResult {
	return contract.FetchResult{
		SchemaVersion: contract.SchemaVersion,
		Status:        contract.RunSuccess,
		ExitCode:      contract.ExitSuccess,
		Items:         []contract.ItemResult{},
		Diagnostics:   contract.NewDiagnostics(),
	}
}

// apiValidRequest 返回可通过校验的抓取请求。
//
// Returns:
//
//	FetchRequest。
func apiValidRequest() contract.FetchRequest {
	return contract.FetchRequest{
		SchemaVersion: contract.SchemaVersion,
		RequestID:     "req-api-1",
		Source:        "esri",
		Points:        []contract.Point{{ID: "p1", Name: "P1", Lat: 35.0, Lon: 139.0}},
		Options:       contract.FetchOptions{Zoom: 10, BufferRadiusM: 100, CoordConcurrency: 1},
		Output:        contract.OutputOptions{Layout: "auto"},
	}
}

// newTestHandler 创建测试用 API 处理器。
//
// Args:
//
//	t: 测试。
//	runner: 假执行器。
//	parser: 坐标解析器，可为 nil。
//
// Returns:
//
//	(http.Handler, *jobs.Manager, 输出根目录)。
func newTestHandler(t *testing.T, runner *apiRunner, parser func(context.Context, string) ([]contract.Point, error)) (http.Handler, *jobs.Manager, string) {
	t.Helper()
	root := t.TempDir()
	runner.root = root
	manager := jobs.NewManager(runner)
	t.Cleanup(manager.Close)
	return New(manager, Config{OutputRoot: root, ParseCoordinates: parser}), manager, root
}

// perform 执行一次请求。
//
// Args:
//
//	handler: 处理器。
//	request: 请求。
//
// Returns:
//
//	*httptest.ResponseRecorder。
func perform(handler http.Handler, request *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

// postJSON 发送 JSON 请求。
//
// Args:
//
//	t: 测试。
//	handler: 处理器。
//	target: 目标路径。
//	value: 请求体。
//
// Returns:
//
//	*httptest.ResponseRecorder。
func postJSON(t *testing.T, handler http.Handler, target string, value any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("序列化请求失败: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(data))
	request.Header.Set("Content-Type", "application/json")
	return perform(handler, request)
}

// decodeErrorBody 解析错误响应。
//
// Args:
//
//	t: 测试。
//	recorder: 响应。
//
// Returns:
//
//	errorBody。
func decodeErrorBody(t *testing.T, recorder *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("错误响应不是 JSON: %v，%s", err, recorder.Body.String())
	}
	return body
}

// waitJob 等待任务进入指定状态。
//
// Args:
//
//	t: 测试。
//	manager: 任务管理器。
//	jobID: 任务 ID。
//	want: 期望状态。
//
// Returns:
//
//	jobs.Job。
func waitJob(t *testing.T, manager *jobs.Manager, jobID string, want string) jobs.Job {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		job, ok := manager.Get(jobID)
		if ok && job.Status == want {
			return job
		}
		time.Sleep(5 * time.Millisecond)
	}
	job, _ := manager.Get(jobID)
	t.Fatalf("任务 %s 未进入状态 %s，当前为 %s", jobID, want, job.Status)
	return job
}

// multipartFileRequest 构造 multipart 文件请求。
//
// Args:
//
//	t: 测试。
//	target: 目标路径。
//	filename: 文件名。
//	content: 文件内容。
//
// Returns:
//
//	*http.Request。
func multipartFileRequest(t *testing.T, target string, filename string, content []byte) *http.Request {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("创建表单失败: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("写入表单失败: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("关闭表单失败: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, target, body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return request
}

// buildZip 构造 ZIP 内容。
//
// Args:
//
//	t: 测试。
//	entries: 条目名到内容的映射。
//
// Returns:
//
//	ZIP 字节。
func buildZip(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	buffer := &bytes.Buffer{}
	writer := zip.NewWriter(buffer)
	for name, content := range entries {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatalf("创建 ZIP 条目失败: %v", err)
		}
		if _, err := file.Write(content); err != nil {
			t.Fatalf("写入 ZIP 条目失败: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("关闭 ZIP 失败: %v", err)
	}
	return buffer.Bytes()
}

// TestHealthAndSources 校验健康检查与数据源列表。
func TestHealthAndSources(t *testing.T) {
	handler, _, _ := newTestHandler(t, &apiRunner{result: successFetchResult()}, nil)
	health := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if health.Code != http.StatusOK {
		t.Fatalf("health 状态码错误: %d", health.Code)
	}
	var healthBody struct {
		Status        string `json:"status"`
		SchemaVersion string `json:"schema_version"`
	}
	if err := json.Unmarshal(health.Body.Bytes(), &healthBody); err != nil {
		t.Fatalf("health 响应非法: %v", err)
	}
	if healthBody.Status != "ok" || healthBody.SchemaVersion != contract.SchemaVersion {
		t.Fatalf("health 内容错误: %+v", healthBody)
	}
	sourcesRecorder := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/sources", nil))
	if sourcesRecorder.Code != http.StatusOK {
		t.Fatalf("sources 状态码错误: %d", sourcesRecorder.Code)
	}
	var infos []contract.SourceInfo
	if err := json.Unmarshal(sourcesRecorder.Body.Bytes(), &infos); err != nil {
		t.Fatalf("sources 响应非法: %v", err)
	}
	if len(infos) != 5 {
		t.Fatalf("数据源数量错误: %d", len(infos))
	}
}

// TestCoordinateTemplate 校验坐标模板。
func TestCoordinateTemplate(t *testing.T) {
	handler, _, _ := newTestHandler(t, &apiRunner{result: successFetchResult()}, nil)
	recorder := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/coordinates/template", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("模板状态码错误: %d", recorder.Code)
	}
	if !strings.HasPrefix(recorder.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("模板 Content-Type 错误: %s", recorder.Header().Get("Content-Type"))
	}
	if !strings.Contains(recorder.Body.String(), "name,id,lat,lon") {
		t.Fatalf("模板内容错误: %s", recorder.Body.String())
	}
}

// TestCoordinatePreviewCSV 校验 CSV 预览。
func TestCoordinatePreviewCSV(t *testing.T) {
	handler, _, _ := newTestHandler(t, &apiRunner{result: successFetchResult()}, nil)
	content := []byte("\ufeffname,id,lat,lon\nA,p1,10.5,20.5\nB,p2,-1.5,2.5\n")
	request := multipartFileRequest(t, "/api/v1/coordinates/preview", "points.csv", content)
	recorder := perform(handler, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("预览状态码错误: %d %s", recorder.Code, recorder.Body.String())
	}
	var preview contract.CoordinatePreview
	if err := json.Unmarshal(recorder.Body.Bytes(), &preview); err != nil {
		t.Fatalf("预览响应非法: %v", err)
	}
	if preview.Format != "csv" || preview.Total != 2 || len(preview.Points) != 2 {
		t.Fatalf("预览内容错误: %+v", preview)
	}
	if preview.Points[0].Name != "A" || preview.Points[0].ID != "p1" || preview.Points[0].Lat != 10.5 {
		t.Fatalf("首点错误: %+v", preview.Points[0])
	}
	bad := multipartFileRequest(t, "/api/v1/coordinates/preview", "points.csv", []byte("foo,bar\n1,2\n"))
	if code := perform(handler, bad).Code; code != http.StatusBadRequest {
		t.Fatalf("缺少 lat/lon 应返回 400，实际 %d", code)
	}
}

// TestCoordinatePreviewZIP 校验 Shapefile ZIP 解析与防穿越。
func TestCoordinatePreviewZIP(t *testing.T) {
	parser := func(ctx context.Context, filePath string) ([]contract.Point, error) {
		data, err := os.ReadFile(filePath)
		if err != nil {
			t.Fatalf("解析器读取 SHP 失败: %v", err)
		}
		if string(data) != "shp-data" {
			t.Fatalf("SHP 内容错误: %s", string(data))
		}
		return []contract.Point{{ID: "z1", Name: "Z1", Lat: 1.0, Lon: 2.0}}, nil
	}
	handler, _, _ := newTestHandler(t, &apiRunner{result: successFetchResult()}, parser)
	archive := buildZip(t, map[string][]byte{
		"shape/points.shp": []byte("shp-data"),
		"shape/points.dbf": []byte("dbf-data"),
	})
	recorder := perform(handler, multipartFileRequest(t, "/api/v1/coordinates/preview", "shape.zip", archive))
	if recorder.Code != http.StatusOK {
		t.Fatalf("ZIP 预览状态码错误: %d %s", recorder.Code, recorder.Body.String())
	}
	var preview contract.CoordinatePreview
	if err := json.Unmarshal(recorder.Body.Bytes(), &preview); err != nil {
		t.Fatalf("ZIP 预览响应非法: %v", err)
	}
	if preview.Format != "shp" || preview.Total != 1 || preview.Points[0].ID != "z1" {
		t.Fatalf("ZIP 预览内容错误: %+v", preview)
	}

	traversal := buildZip(t, map[string][]byte{"../evil.shp": []byte("evil")})
	traversalRecorder := perform(handler, multipartFileRequest(t, "/api/v1/coordinates/preview", "evil.zip", traversal))
	if traversalRecorder.Code != http.StatusBadRequest {
		t.Fatalf("越界 ZIP 应返回 400，实际 %d", traversalRecorder.Code)
	}

	missing := buildZip(t, map[string][]byte{"readme.txt": []byte("none")})
	missingRecorder := perform(handler, multipartFileRequest(t, "/api/v1/coordinates/preview", "missing.zip", missing))
	if missingRecorder.Code != http.StatusBadRequest {
		t.Fatalf("缺少 SHP 应返回 400，实际 %d", missingRecorder.Code)
	}
}

// TestJobLifecycle 校验任务创建、忙冲突、取消与查询。
func TestJobLifecycle(t *testing.T) {
	runner := &apiRunner{
		block:   make(chan struct{}),
		started: make(chan struct{}),
		result:  successFetchResult(),
	}
	handler, manager, _ := newTestHandler(t, runner, nil)
	first := postJSON(t, handler, "/api/v1/jobs", apiValidRequest())
	if first.Code != http.StatusAccepted {
		t.Fatalf("创建任务状态码错误: %d %s", first.Code, first.Body.String())
	}
	var created struct {
		JobID  string `json:"job_id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &created); err != nil {
		t.Fatalf("创建任务响应非法: %v", err)
	}
	if created.JobID == "" || created.Status != jobs.StatusRunning {
		t.Fatalf("创建任务响应错误: %+v", created)
	}
	<-runner.started
	second := postJSON(t, handler, "/api/v1/jobs", apiValidRequest())
	if second.Code != http.StatusConflict {
		t.Fatalf("忙冲突状态码错误: %d", second.Code)
	}
	if body := decodeErrorBody(t, second); body.Error.Code != "busy" {
		t.Fatalf("忙错误码错误: %+v", body)
	}
	jobRecorder := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+created.JobID, nil))
	if jobRecorder.Code != http.StatusOK {
		t.Fatalf("查询任务状态码错误: %d", jobRecorder.Code)
	}
	cancelRecorder := perform(handler, httptest.NewRequest(http.MethodPost, "/api/v1/jobs/"+created.JobID+"/cancel", nil))
	if cancelRecorder.Code != http.StatusAccepted {
		t.Fatalf("取消任务状态码错误: %d", cancelRecorder.Code)
	}
	waitJob(t, manager, created.JobID, jobs.StatusCancelled)
	close(runner.block)
	third := postJSON(t, handler, "/api/v1/jobs", apiValidRequest())
	if third.Code != http.StatusAccepted {
		t.Fatalf("取消后创建任务状态码错误: %d", third.Code)
	}
	var thirdCreated struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(third.Body.Bytes(), &thirdCreated); err != nil {
		t.Fatalf("第三个任务响应非法: %v", err)
	}
	waitJob(t, manager, thirdCreated.JobID, jobs.StatusSuccess)
	finishedCancel := perform(handler, httptest.NewRequest(http.MethodPost, "/api/v1/jobs/"+thirdCreated.JobID+"/cancel", nil))
	if finishedCancel.Code != http.StatusConflict {
		t.Fatalf("已结束任务取消应返回 409，实际 %d", finishedCancel.Code)
	}
	missingCancel := perform(handler, httptest.NewRequest(http.MethodPost, "/api/v1/jobs/missing/cancel", nil))
	if missingCancel.Code != http.StatusNotFound {
		t.Fatalf("未知任务取消应返回 404，实际 %d", missingCancel.Code)
	}
	missingJob := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/missing", nil))
	if missingJob.Code != http.StatusNotFound {
		t.Fatalf("未知任务查询应返回 404，实际 %d", missingJob.Code)
	}
}

// TestCreateJobInvalidRequest 校验非法任务请求。
func TestCreateJobInvalidRequest(t *testing.T) {
	handler, _, _ := newTestHandler(t, &apiRunner{result: successFetchResult()}, nil)
	invalid := postJSON(t, handler, "/api/v1/jobs", map[string]string{"source": "esri"})
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("非法请求应返回 400，实际 %d", invalid.Code)
	}
	if body := decodeErrorBody(t, invalid); body.Error.Code != "invalid_request" {
		t.Fatalf("非法请求错误码错误: %+v", body)
	}
	badBody := perform(handler, httptest.NewRequest(http.MethodPost, "/api/v1/jobs", strings.NewReader("{not json")))
	if badBody.Code != http.StatusBadRequest {
		t.Fatalf("非法 JSON 应返回 400，实际 %d", badBody.Code)
	}
}

// TestJobEventsReplay 校验 SSE 回放与 Last-Event-ID。
func TestJobEventsReplay(t *testing.T) {
	events := []contract.Event{
		{Type: "log", SchemaVersion: contract.SchemaVersion, Sequence: 1, Item: map[string]any{"message": "one"}},
		{Type: "progress", SchemaVersion: contract.SchemaVersion, Sequence: 2, Item: map[string]any{"current": 1}},
		{Type: "run_summary", SchemaVersion: contract.SchemaVersion, Sequence: 3, Item: map[string]any{"status": "success"}},
	}
	handler, manager, _ := newTestHandler(t, &apiRunner{events: events, result: successFetchResult()}, nil)
	created := postJSON(t, handler, "/api/v1/jobs", apiValidRequest())
	var response struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &response); err != nil {
		t.Fatalf("创建任务响应非法: %v", err)
	}
	waitJob(t, manager, response.JobID, jobs.StatusSuccess)

	full := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+response.JobID+"/events?from=0", nil))
	if full.Code != http.StatusOK {
		t.Fatalf("SSE 状态码错误: %d", full.Code)
	}
	if !strings.HasPrefix(full.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("SSE Content-Type 错误: %s", full.Header().Get("Content-Type"))
	}
	if count := strings.Count(full.Body.String(), "\n\n"); count != 3 {
		t.Fatalf("SSE 事件数量错误: %d，%s", count, full.Body.String())
	}
	if !strings.Contains(full.Body.String(), `"job_id":"`+response.JobID+`"`) {
		t.Fatalf("SSE 事件缺少 job_id: %s", full.Body.String())
	}

	lastIDRequest := httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+response.JobID+"/events", nil)
	lastIDRequest.Header.Set("Last-Event-ID", "1")
	lastID := perform(handler, lastIDRequest)
	if strings.Count(lastID.Body.String(), "\n\n") != 2 || strings.HasPrefix(lastID.Body.String(), "id: 1\n") {
		t.Fatalf("Last-Event-ID 回放错误: %s", lastID.Body.String())
	}

	fromRequest := httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+response.JobID+"/events?from=2", nil)
	fromRecorder := perform(handler, fromRequest)
	if strings.Count(fromRecorder.Body.String(), "\n\n") != 2 || !strings.HasPrefix(fromRecorder.Body.String(), "id: 2\n") {
		t.Fatalf("from 回放错误: %s", fromRecorder.Body.String())
	}

	invalid := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+response.JobID+"/events?from=abc", nil))
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("非法 from 应返回 400，实际 %d", invalid.Code)
	}
	missing := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/missing/events", nil))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("未知任务事件应返回 404，实际 %d", missing.Code)
	}
	empty := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+response.JobID+"/events", nil))
	if empty.Code != http.StatusOK || empty.Body.Len() != 0 {
		t.Fatalf("无参数订阅应只推送新事件: %d %s", empty.Code, empty.Body.String())
	}
}

// TestServeAsset 校验任务资产下载与路径限制。
func TestServeAsset(t *testing.T) {
	runner := &apiRunner{}
	handler, manager, root := newTestHandler(t, runner, nil)
	pngPath := filepath.Join(root, "site", "2020-01-01", "2020-01-01.png")
	if err := os.MkdirAll(filepath.Dir(pngPath), 0o755); err != nil {
		t.Fatalf("创建资产目录失败: %v", err)
	}
	if err := os.WriteFile(pngPath, []byte("png-bytes"), 0o644); err != nil {
		t.Fatalf("写入资产失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatalf("写入越界文件失败: %v", err)
	}
	runner.result = contract.FetchResult{
		SchemaVersion: contract.SchemaVersion,
		Status:        contract.RunSuccess,
		ExitCode:      contract.ExitSuccess,
		Items: []contract.ItemResult{{
			PointID:     "site",
			Status:      contract.StatusSuccess,
			Assets:      contract.Assets{PNG: &pngPath},
			Diagnostics: contract.NewDiagnostics(),
		}},
		Diagnostics: contract.NewDiagnostics(),
	}
	created := postJSON(t, handler, "/api/v1/jobs", apiValidRequest())
	var response struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &response); err != nil {
		t.Fatalf("创建任务响应非法: %v", err)
	}
	waitJob(t, manager, response.JobID, jobs.StatusSuccess)
	asset := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+response.JobID+"/files/site/2020-01-01/2020-01-01.png", nil))
	if asset.Code != http.StatusOK || asset.Body.String() != "png-bytes" {
		t.Fatalf("资产下载错误: %d %s", asset.Code, asset.Body.String())
	}
	latest := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/files/site/2020-01-01/2020-01-01.png", nil))
	if latest.Code != http.StatusOK || latest.Body.String() != "png-bytes" {
		t.Fatalf("最近任务资产下载错误: %d %s", latest.Code, latest.Body.String())
	}
	latestTraversal := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/files/..%5Csecret.txt", nil))
	if latestTraversal.Code != http.StatusBadRequest {
		t.Fatalf("最近任务越界资产应返回 400，实际 %d", latestTraversal.Code)
	}
	notAsset := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+response.JobID+"/files/secret.txt", nil))
	if notAsset.Code != http.StatusNotFound {
		t.Fatalf("非结果资产应返回 404，实际 %d", notAsset.Code)
	}
	traversal := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+response.JobID+"/files/..%5Csecret.txt", nil))
	if traversal.Code != http.StatusBadRequest {
		t.Fatalf("越界资产应返回 400，实际 %d", traversal.Code)
	}
	missingAsset := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/"+response.JobID+"/files/nope.png", nil))
	if missingAsset.Code != http.StatusNotFound {
		t.Fatalf("不存在资产应返回 404，实际 %d", missingAsset.Code)
	}
	missingJob := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/jobs/missing/files/nope.png", nil))
	if missingJob.Code != http.StatusNotFound {
		t.Fatalf("未知任务资产应返回 404，实际 %d", missingJob.Code)
	}
}

// TestCleanupEndpoints 校验残留扫描与路径限制。
func TestCleanupEndpoints(t *testing.T) {
	handler, _, root := newTestHandler(t, &apiRunner{result: successFetchResult()}, nil)
	tempDir := filepath.Join(root, "temp_tiles_test_1")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	releaseDir := filepath.Join(root, "data", "output", "site", "2020-01-01")
	if err := os.MkdirAll(releaseDir, 0o755); err != nil {
		t.Fatalf("创建 release 目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(releaseDir, "2020-01-01.png"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写入 release 文件失败: %v", err)
	}
	scan := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/cleanup/scan", nil))
	if scan.Code != http.StatusOK {
		t.Fatalf("扫描状态码错误: %d", scan.Code)
	}
	var scanBody cleanupScanResponse
	if err := json.Unmarshal(scan.Body.Bytes(), &scanBody); err != nil {
		t.Fatalf("扫描响应非法: %v", err)
	}
	kinds := map[string]bool{}
	for _, item := range scanBody.Items {
		kinds[item.Kind] = true
	}
	if !kinds["temp_tiles"] || !kinds["historical_date"] {
		t.Fatalf("扫描结果错误: %+v", scanBody.Items)
	}
	cleanup := postJSON(t, handler, "/api/v1/cleanup", cleanupRequest{Paths: []string{"temp_tiles_test_1"}, TempOnly: true})
	if cleanup.Code != http.StatusOK {
		t.Fatalf("清理状态码错误: %d %s", cleanup.Code, cleanup.Body.String())
	}
	var cleanupResult contract.CleanupResult
	if err := json.Unmarshal(cleanup.Body.Bytes(), &cleanupResult); err != nil {
		t.Fatalf("清理响应非法: %v", err)
	}
	if len(cleanupResult.Deleted) != 1 {
		t.Fatalf("清理结果错误: %+v", cleanupResult)
	}
	if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
		t.Fatalf("临时目录未删除")
	}
	traversal := postJSON(t, handler, "/api/v1/cleanup", cleanupRequest{Paths: []string{"../outside"}})
	if traversal.Code != http.StatusBadRequest {
		t.Fatalf("越界清理应返回 400，实际 %d", traversal.Code)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	absolute := postJSON(t, handler, "/api/v1/cleanup", cleanupRequest{Paths: []string{outside}})
	if absolute.Code != http.StatusBadRequest {
		t.Fatalf("绝对路径越界应返回 400，实际 %d", absolute.Code)
	}
	invalid := perform(handler, httptest.NewRequest(http.MethodPost, "/api/v1/cleanup", strings.NewReader("{bad")))
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("非法清理请求应返回 400，实际 %d", invalid.Code)
	}
}

// TestUnknownRoute 校验未知接口的 JSON 404。
func TestUnknownRoute(t *testing.T) {
	handler, _, _ := newTestHandler(t, &apiRunner{result: successFetchResult()}, nil)
	recorder := perform(handler, httptest.NewRequest(http.MethodGet, "/api/v1/unknown", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("未知接口应返回 404，实际 %d", recorder.Code)
	}
	if body := decodeErrorBody(t, recorder); body.Error.Code != "not_found" {
		t.Fatalf("未知接口错误码错误: %+v", body)
	}
}

// TestSafeZipPath 校验 ZIP 路径规范化。
func TestSafeZipPath(t *testing.T) {
	cases := []struct {
		name string
		ok   bool
	}{
		{name: "shape/points.shp", ok: true},
		{name: "points.shp", ok: true},
		{name: "../evil.shp", ok: false},
		{name: "/abs/evil.shp", ok: false},
		{name: `C:\evil.shp`, ok: false},
		{name: "folder/../../evil.shp", ok: false},
	}
	for _, item := range cases {
		_, err := safeZipPath(item.name)
		if item.ok && err != nil {
			t.Fatalf("%s 应合法: %v", item.name, err)
		}
		if !item.ok && err == nil {
			t.Fatalf("%s 应非法", item.name)
		}
	}
}
