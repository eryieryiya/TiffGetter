// Package api 提供 TiffGetter v1 HTTP API 与 SSE 事件流。
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/executor"
	"github.com/eryieryiya/tiffgetter-go/internal/jobs"
	"github.com/eryieryiya/tiffgetter-go/internal/sources"
)

// maxRequestBytes 是创建任务请求体的上限。
const maxRequestBytes = 1 << 20

// Config 是 HTTP API 配置。
type Config struct {
	OutputRoot       string
	ParseCoordinates func(ctx context.Context, path string) ([]contract.Point, error)
}

// server 保存 API 依赖。
type server struct {
	manager *jobs.Manager
	cfg     Config
}

// errorDetail 是错误响应中的详细信息。
type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// errorBody 是统一错误响应。
type errorBody struct {
	Error errorDetail `json:"error"`
}

// cleanupRequest 是清理请求体。
type cleanupRequest struct {
	Paths    []string `json:"paths"`
	TempOnly bool     `json:"temp_only"`
}

// cleanupScanResponse 是残留扫描响应。
type cleanupScanResponse struct {
	SchemaVersion string              `json:"schema_version"`
	Root          string              `json:"root"`
	Items         []contract.Residual `json:"items"`
}

// New 创建 HTTP API 处理器。
//
// Args:
//
//	manager: 任务管理器。
//	cfg: API 配置。
//
// Returns:
//
//	http.Handler。
func New(manager *jobs.Manager, cfg Config) http.Handler {
	handler := &server{manager: manager, cfg: cfg}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", handler.health)
	mux.HandleFunc("GET /api/v1/sources", handler.listSources)
	mux.HandleFunc("POST /api/v1/coordinates/preview", handler.coordinatePreview)
	mux.HandleFunc("GET /api/v1/coordinates/template", handler.coordinateTemplate)
	mux.HandleFunc("POST /api/v1/jobs", handler.createJob)
	mux.HandleFunc("GET /api/v1/jobs/{id}", handler.getJob)
	mux.HandleFunc("POST /api/v1/jobs/{id}/cancel", handler.cancelJob)
	mux.HandleFunc("GET /api/v1/jobs/{id}/events", handler.streamEvents)
	mux.HandleFunc("GET /api/v1/jobs/{id}/files/{asset...}", handler.serveAsset)
	mux.HandleFunc("GET /api/v1/files/{asset...}", handler.serveLatestAsset)
	mux.HandleFunc("GET /api/v1/cleanup/scan", handler.scanCleanup)
	mux.HandleFunc("POST /api/v1/cleanup", handler.runCleanup)
	mux.HandleFunc("/", handler.notFound)
	return mux
}

// health 返回服务健康状态。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"schema_version": contract.SchemaVersion,
	})
}

// listSources 返回全部数据源能力描述。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) listSources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, sources.Registry())
}

// createJob 创建并启动抓取任务。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) createJob(w http.ResponseWriter, r *http.Request) {
	var request contract.FetchRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxRequestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "请求 JSON 非法: "+err.Error())
		return
	}
	jobID, err := s.manager.Start(request)
	if err != nil {
		var invalid *jobs.InvalidRequestError
		switch {
		case errors.As(err, &invalid):
			writeError(w, http.StatusBadRequest, "invalid_request", invalid.Message)
		case errors.Is(err, jobs.ErrBusy):
			writeError(w, http.StatusConflict, "busy", err.Error())
		case errors.Is(err, jobs.ErrClosed):
			writeError(w, http.StatusServiceUnavailable, "unavailable", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "internal", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id": jobID,
		"status": jobs.StatusRunning,
	})
}

// getJob 返回任务快照。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) getJob(w http.ResponseWriter, r *http.Request) {
	job, ok := s.manager.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "任务不存在")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

// cancelJob 取消指定任务。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) cancelJob(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("id")
	err := s.manager.Cancel(jobID)
	switch {
	case errors.Is(err, jobs.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "任务不存在")
	case errors.Is(err, jobs.ErrNotRunning):
		writeError(w, http.StatusConflict, "job_not_running", "任务已结束，无法取消")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	default:
		writeJSON(w, http.StatusAccepted, map[string]any{
			"job_id": jobID,
			"status": "cancelling",
		})
	}
}

// streamEvents 以 SSE 推送任务事件。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) streamEvents(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("id")
	from, ok := parseFrom(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "from 或 Last-Event-ID 必须是非负整数")
		return
	}
	replay, channel, unsubscribe, exists := s.manager.Subscribe(jobID, from)
	if !exists {
		writeError(w, http.StatusNotFound, "not_found", "任务不存在")
		return
	}
	defer unsubscribe()

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal", "当前响应不支持流式输出")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	for _, event := range replay {
		if err := writeSSE(w, event); err != nil {
			return
		}
		flusher.Flush()
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case event, open := <-channel:
			if !open {
				return
			}
			if err := writeSSE(w, event); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// serveAsset 返回指定任务结果中的资产文件。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) serveAsset(w http.ResponseWriter, r *http.Request) {
	job, ok := s.manager.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "任务不存在")
		return
	}
	s.serveJobAsset(w, r, job, r.PathValue("asset"))
}

// serveLatestAsset 返回最近任务结果中的资产文件。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) serveLatestAsset(w http.ResponseWriter, r *http.Request) {
	job, ok := s.manager.Latest()
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "尚无任务")
		return
	}
	s.serveJobAsset(w, r, job, r.PathValue("asset"))
}

// serveJobAsset 校验并返回任务结果资产。
//
// Args:
//
//	w: 响应。
//	r: 请求。
//	job: 任务快照。
//	asset: 资产相对路径。
func (s *server) serveJobAsset(w http.ResponseWriter, r *http.Request, job jobs.Job, asset string) {
	if job.Result == nil {
		writeError(w, http.StatusNotFound, "not_found", "任务尚无结果")
		return
	}
	normalized := strings.ReplaceAll(asset, "\\", "/")
	relative := path.Clean(normalized)
	if relative == "" || relative == "." || relative == ".." || strings.HasPrefix(relative, "../") || strings.HasPrefix(relative, "/") {
		writeError(w, http.StatusBadRequest, "invalid_request", "资产路径非法")
		return
	}
	root := job.OutputRoot
	if root == "" {
		root = s.cfg.OutputRoot
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "输出根目录非法: "+err.Error())
		return
	}
	target := filepath.Join(rootAbs, filepath.FromSlash(relative))
	if !withinRoot(rootAbs, target) {
		writeError(w, http.StatusBadRequest, "invalid_request", "资产路径越界")
		return
	}
	if !isResultAsset(job, target) {
		writeError(w, http.StatusNotFound, "not_found", "资产不属于任务结果")
		return
	}
	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "not_found", "资产不存在")
		return
	}
	http.ServeFile(w, r, target)
}

// scanCleanup 扫描输出根目录内的可清理残留。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) scanCleanup(w http.ResponseWriter, r *http.Request) {
	root := s.cfg.OutputRoot
	if root == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "未配置输出根目录")
		return
	}
	writeJSON(w, http.StatusOK, cleanupScanResponse{
		SchemaVersion: contract.SchemaVersion,
		Root:          root,
		Items:         executor.ScanResiduals(root),
	})
}

// runCleanup 删除输出根目录内的指定路径。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) runCleanup(w http.ResponseWriter, r *http.Request) {
	root := s.cfg.OutputRoot
	if root == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "未配置输出根目录")
		return
	}
	var request cleanupRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxRequestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "请求 JSON 非法: "+err.Error())
		return
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "输出根目录非法: "+err.Error())
		return
	}
	selected := make([]string, 0, len(request.Paths))
	for _, item := range request.Paths {
		candidate := item
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(rootAbs, filepath.FromSlash(strings.ReplaceAll(candidate, "\\", "/")))
		}
		absolute, err := filepath.Abs(candidate)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "路径非法: "+item)
			return
		}
		if absolute == rootAbs || !withinRoot(rootAbs, absolute) {
			writeError(w, http.StatusBadRequest, "invalid_request", "路径越界: "+item)
			return
		}
		selected = append(selected, absolute)
	}
	writeJSON(w, http.StatusOK, executor.Cleanup(selected, request.TempOnly))
}

// notFound 返回统一 JSON 404。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not_found", "接口不存在")
}

// parseFrom 解析 SSE 回放起点。
//
// Args:
//
//	r: 请求。
//
// Returns:
//
//	(起点序号, 是否合法)；无参数时返回 -1 表示只推送新事件。
func parseFrom(r *http.Request) (int, bool) {
	if raw := r.URL.Query().Get("from"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			return 0, false
		}
		return value, true
	}
	if raw := r.Header.Get("Last-Event-ID"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			return 0, false
		}
		return value + 1, true
	}
	return -1, true
}

// writeSSE 写入一条 SSE 事件。
//
// Args:
//
//	w: 输出目标。
//	event: 事件。
//
// Returns:
//
//	写入错误。
func writeSSE(w io.Writer, event contract.Event) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, "id: "+strconv.Itoa(event.Sequence)+"\nevent: "+event.Type+"\ndata: "+string(data)+"\n\n")
	return err
}

// withinRoot 判断目标路径是否位于根目录内。
//
// Args:
//
//	root: 根目录绝对路径。
//	target: 目标绝对路径。
//
// Returns:
//
//	True 表示位于根目录内。
func withinRoot(root string, target string) bool {
	relative, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
		return false
	}
	return !filepath.IsAbs(relative)
}

// isResultAsset 判断路径是否为任务结果中的资产。
//
// Args:
//
//	job: 任务快照。
//	target: 目标绝对路径。
//
// Returns:
//
//	True 表示资产属于该任务。
func isResultAsset(job jobs.Job, target string) bool {
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	for _, item := range job.Result.Items {
		for _, asset := range []*string{item.Assets.PNG, item.Assets.TIF, item.Assets.Metadata} {
			if asset == nil {
				continue
			}
			candidate, err := filepath.Abs(*asset)
			if err != nil {
				continue
			}
			if candidate == targetAbs {
				return true
			}
		}
	}
	return false
}

// writeJSON 输出 JSON 响应。
//
// Args:
//
//	w: 响应。
//	status: HTTP 状态码。
//	value: 响应体。
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

// writeError 输出统一错误响应。
//
// Args:
//
//	w: 响应。
//	status: HTTP 状态码。
//	code: 错误码。
//	message: 错误说明。
func writeError(w http.ResponseWriter, status int, code string, message string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}
