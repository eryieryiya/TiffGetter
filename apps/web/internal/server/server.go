// Package server 组装 TiffGetter-Web 的 HTTP 路由、静态文件服务与 Web 适配层。
package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tg "github.com/eryieryiya/tiffgetter-go"
)

// schemaVersion 是 Web 适配层响应使用的契约版本。
const schemaVersion = "1.0"

// maxRequestBody 是 Web 适配层读取请求体的上限。
const maxRequestBody = 1 << 20

// maxScanDepth 是输出根目录下扫描 release 目录的最大深度。
const maxScanDepth = 4

// Config 是 Web 服务配置。
type Config struct {
	OutputRoot   string
	PythonPath   string
	ContractPath string
	DistDir      string
}

// handler 保存 Web 服务依赖。
type handler struct {
	cfg        Config
	api        http.Handler
	outputRoot string
}

// New 创建 Web 服务处理器。
//
// Args:
//
//	cfg: Web 服务配置。
//	api: TiffGetter-Go 的 /api/v1 处理器。
//
// Returns:
//
//	http.Handler。
func New(cfg Config, api http.Handler) http.Handler {
	h := &handler{cfg: cfg, api: api}
	outputRoot, err := filepath.Abs(cfg.OutputRoot)
	if err != nil {
		h.outputRoot = cfg.OutputRoot
	} else {
		h.outputRoot = outputRoot
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/preflight", h.preflight)
	mux.HandleFunc("GET /api/v1/cleanup/scan", h.scanCleanup)
	mux.HandleFunc("POST /api/v1/cleanup", h.runCleanup)
	mux.HandleFunc("POST /api/v1/jobs", h.createJob)
	mux.Handle("/api/v1/", h.api)
	mux.HandleFunc("/", h.static)
	return withCORS(mux)
}

// pythonStatus 是 Python 解释器与 rasterio 的预检状态。
type pythonStatus struct {
	Path      string `json:"path"`
	Available bool   `json:"available"`
	Rasterio  bool   `json:"rasterio"`
}

// contractStatus 是 TiffGetter-Contract 的预检状态。
type contractStatus struct {
	Path      string `json:"path"`
	Available bool   `json:"available"`
}

// proxyStatus 是代理环境变量的预检状态。
type proxyStatus struct {
	Detected  bool     `json:"detected"`
	Variables []string `json:"variables"`
}

// preflightResponse 是预检响应。
type preflightResponse struct {
	SchemaVersion  string         `json:"schema_version"`
	OutputRoot     string         `json:"output_root"`
	OutputWritable bool           `json:"output_writable"`
	Python         pythonStatus   `json:"python"`
	Contract       contractStatus `json:"contract"`
	Proxy          proxyStatus    `json:"proxy"`
	Hints          []string       `json:"hints"`
}

// preflight 返回输出目录、Python、契约与代理的预检结果。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (h *handler) preflight(w http.ResponseWriter, r *http.Request) {
	writable := outputWritable(h.outputRoot)
	python := pythonStatus{Path: h.cfg.PythonPath}
	python.Available = pythonAvailable(h.cfg.PythonPath)
	if python.Available {
		python.Rasterio = rasterioAvailable(h.cfg.PythonPath)
	}
	contractPath := h.cfg.ContractPath
	if contractPath != "" {
		if absolute, err := filepath.Abs(contractPath); err == nil {
			contractPath = absolute
		}
	}
	contract := contractStatus{Path: contractPath, Available: contractAvailable(contractPath)}
	proxy := readProxy()
	hints := make([]string, 0, 4)
	if !writable {
		hints = append(hints, "输出根目录不可写："+h.outputRoot)
	}
	if !python.Available {
		hints = append(hints, "未找到 Python 解释器（TIFFGETTER_PYTHON="+h.cfg.PythonPath+"），GeoTIFF、SHP 解析与 Google 源不可用，仅输出 PNG")
	} else if !python.Rasterio {
		hints = append(hints, "未安装 rasterio，仅输出 PNG；GeoTIFF 写入不可用")
	}
	if !contract.Available {
		hints = append(hints, "未找到 TiffGetter-Contract："+contractPath+"；SHP 解析、GeoTIFF 与 Google 源不可用，仅输出 PNG")
	}
	if proxy.Detected {
		hints = append(hints, "检测到代理环境变量："+strings.Join(proxy.Variables, "、")+"；如数据源连接异常请检查代理设置")
	}
	writeJSON(w, http.StatusOK, preflightResponse{
		SchemaVersion:  schemaVersion,
		OutputRoot:     h.outputRoot,
		OutputWritable: writable,
		Python:         python,
		Contract:       contract,
		Proxy:          proxy,
		Hints:          hints,
	})
}

// cleanupScanResponse 是残留扫描响应。
type cleanupScanResponse struct {
	SchemaVersion string           `json:"schema_version"`
	Root          string           `json:"root"`
	Items         []tg.CleanupItem `json:"items"`
}

// scanCleanup 扫描输出根目录内的临时瓦片与 release 目录。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (h *handler) scanCleanup(w http.ResponseWriter, r *http.Request) {
	items := tg.ScanCleanup(h.outputRoot)
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		seen[pathKey(item.Path)] = true
	}
	collectReleaseDirs(h.outputRoot, 0, seen, &items)
	sort.Slice(items, func(i int, j int) bool { return items[i].MTime > items[j].MTime })
	writeJSON(w, http.StatusOK, cleanupScanResponse{
		SchemaVersion: schemaVersion,
		Root:          h.outputRoot,
		Items:         items,
	})
}

// cleanupRequest 是清理请求体。
type cleanupRequest struct {
	Paths    []string `json:"paths"`
	TempOnly bool     `json:"temp_only"`
}

// runCleanup 删除输出根目录内的指定残留。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (h *handler) runCleanup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	var request cleanupRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "请求 JSON 非法: "+err.Error())
		return
	}
	active := make(map[string]bool)
	for _, item := range tg.ScanCleanup(h.outputRoot) {
		if item.Active {
			active[pathKey(item.Path)] = true
		}
	}
	selected := make([]string, 0, len(request.Paths))
	for _, raw := range request.Paths {
		candidate := raw
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(h.outputRoot, filepath.FromSlash(strings.ReplaceAll(raw, "\\", "/")))
		}
		absolute, err := filepath.Abs(candidate)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "路径非法: "+raw)
			return
		}
		if absolute == h.outputRoot || !withinRoot(h.outputRoot, absolute) {
			writeError(w, http.StatusBadRequest, "invalid_request", "路径越界: "+raw)
			return
		}
		if active[pathKey(absolute)] {
			writeError(w, http.StatusBadRequest, "invalid_request", "使用中的临时目录不可删除: "+raw)
			return
		}
		selected = append(selected, absolute)
	}
	writeJSON(w, http.StatusOK, tg.RunCleanup(selected, request.TempOnly))
}

// createJob 校验输出子目录后转发到 TiffGetter-Go 的任务接口。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (h *handler) createJob(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "读取请求体失败: "+err.Error())
		return
	}
	var request tg.FetchRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "请求 JSON 非法: "+err.Error())
		return
	}
	if err := h.normalizeOutput(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(encoded))
	r.ContentLength = int64(len(encoded))
	h.api.ServeHTTP(w, r)
}

// normalizeOutput 把请求中的相对输出子目录解析为输出根下的绝对路径。
//
// Args:
//
//	request: 抓取请求。
//
// Returns:
//
//	校验错误；合法时返回 nil。
func (h *handler) normalizeOutput(request *tg.FetchRequest) error {
	if request.Output.Root == nil || strings.TrimSpace(*request.Output.Root) == "" {
		if request.Output.Layout == "explicit" {
			return fmt.Errorf("output.layout=explicit 时 root 必填")
		}
		if request.Output.Layout == "" {
			request.Output.Layout = "auto"
		}
		request.Output.Root = nil
		return nil
	}
	subdir, err := normalizeSubdir(*request.Output.Root)
	if err != nil {
		return err
	}
	absolute := filepath.Join(h.outputRoot, filepath.FromSlash(subdir))
	if !withinRoot(h.outputRoot, absolute) {
		return fmt.Errorf("输出子目录越界")
	}
	request.Output.Root = &absolute
	request.Output.Layout = "explicit"
	return nil
}

// normalizeSubdir 校验输出子目录必须为输出根下的相对路径。
//
// Args:
//
//	value: 原始子目录。
//
// Returns:
//
//	清理后的相对子目录。
func normalizeSubdir(value string) (string, error) {
	normalized := strings.ReplaceAll(strings.TrimSpace(value), "\\", "/")
	if normalized == "" {
		return "", fmt.Errorf("输出子目录不能为空")
	}
	if strings.HasPrefix(normalized, "/") {
		return "", fmt.Errorf("输出子目录必须是相对路径")
	}
	if len(normalized) >= 2 && normalized[1] == ':' {
		return "", fmt.Errorf("输出子目录必须是相对路径")
	}
	cleaned := path.Clean(normalized)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("输出子目录不能指向输出根本身或越界")
	}
	return cleaned, nil
}

// collectReleaseDirs 补充扫描输出根下的 release 目录。
//
// Args:
//
//	root: 当前目录。
//	depth: 当前相对深度。
//	seen: 已收录路径。
//	items: 结果收集。
func collectReleaseDirs(root string, depth int, seen map[string]bool, items *[]tg.CleanupItem) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, "temp_tiles_") {
			continue
		}
		full := filepath.Join(root, name)
		if isReleaseDir(full) {
			if !seen[pathKey(full)] {
				info, errInfo := os.Stat(full)
				if errInfo == nil {
					*items = append(*items, tg.CleanupItem{
						Path:      full,
						Kind:      "historical_date",
						SizeBytes: dirSize(full),
						MTime:     float64(info.ModTime().UnixNano()) / float64(time.Second),
						IsDir:     true,
						Active:    false,
					})
					seen[pathKey(full)] = true
				}
			}
			continue
		}
		if depth+1 >= maxScanDepth {
			continue
		}
		collectReleaseDirs(full, depth+1, seen, items)
	}
}

// isReleaseDir 判断目录是否为 release 目录。
//
// Args:
//
//	dirPath: 目录路径。
//
// Returns:
//
//	True 表示包含 metadata.json 或同名 PNG。
func isReleaseDir(dirPath string) bool {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return false
	}
	pngName := filepath.Base(dirPath) + ".png"
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if entry.Name() == "metadata.json" || entry.Name() == pngName {
			return true
		}
	}
	return false
}

// dirSize 递归累计目录占用字节数。
//
// Args:
//
//	dirPath: 目录路径。
//
// Returns:
//
//	字节数。
func dirSize(dirPath string) int64 {
	var total int64
	_ = filepath.Walk(dirPath, func(current string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		total += info.Size()
		return nil
	})
	return total
}

// static 提供 web/dist 静态文件与 SPA 回退。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (h *handler) static(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "not_found", "接口不存在")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
		return
	}
	dist, err := filepath.Abs(h.cfg.DistDir)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "未找到前端构建产物")
		return
	}
	relative := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if relative == "" {
		h.serveIndex(w, r, dist)
		return
	}
	target := filepath.Join(dist, filepath.FromSlash(relative))
	if withinRoot(dist, target) {
		if info, errStat := os.Stat(target); errStat == nil && !info.IsDir() {
			http.ServeFile(w, r, target)
			return
		}
	}
	if strings.Contains(path.Base(relative), ".") {
		writeError(w, http.StatusNotFound, "not_found", "文件不存在")
		return
	}
	h.serveIndex(w, r, dist)
}

// serveIndex 返回前端入口文件。
//
// Args:
//
//	w: 响应。
//	r: 请求。
//	dist: 构建目录。
func (h *handler) serveIndex(w http.ResponseWriter, r *http.Request, dist string) {
	index := filepath.Join(dist, "index.html")
	if info, err := os.Stat(index); err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "not_found", "未找到前端构建产物，请先执行 bun run build")
		return
	}
	http.ServeFile(w, r, index)
}

// withCORS 为 Vite 开发服务器追加 CORS 响应头。
//
// Args:
//
//	next: 下游处理器。
//
// Returns:
//
//	http.Handler。
func withCORS(next http.Handler) http.Handler {
	origins := map[string]bool{
		"http://127.0.0.1:5173": true,
		"http://localhost:5173": true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origins[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Last-Event-ID")
			w.Header().Set("Access-Control-Max-Age", "600")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// outputWritable 判断输出根目录是否可创建文件。
//
// Args:
//
//	root: 输出根目录。
//
// Returns:
//
//	True 表示可写。
func outputWritable(root string) bool {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return false
	}
	file, err := os.CreateTemp(root, ".tiffgetter-write-*")
	if err != nil {
		return false
	}
	name := file.Name()
	_ = file.Close()
	_ = os.Remove(name)
	return true
}

// pythonAvailable 判断 Python 解释器是否可用。
//
// Args:
//
//	python: 解释器路径或命令。
//
// Returns:
//
//	True 表示可执行。
func pythonAvailable(python string) bool {
	if python == "" {
		return false
	}
	if filepath.IsAbs(python) {
		info, err := os.Stat(python)
		return err == nil && !info.IsDir()
	}
	_, err := exec.LookPath(python)
	return err == nil
}

// rasterioAvailable 判断 Python 环境是否安装 rasterio。
//
// Args:
//
//	python: 解释器路径或命令。
//
// Returns:
//
//	True 表示可导入 rasterio。
func rasterioAvailable(python string) bool {
	if python == "" {
		return false
	}
	command := exec.Command(python, "-c", "import rasterio")
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	return command.Run() == nil
}

// contractAvailable 判断 TiffGetter-Contract 目录是否可用。
//
// Args:
//
//	root: 契约项目根目录。
//
// Returns:
//
//	True 表示包含 tiffgetter 包。
func contractAvailable(root string) bool {
	if root == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(root, "tiffgetter", "sidecar.py"))
	return err == nil && info.Mode().IsRegular()
}

// readProxy 读取代理环境变量名称。
//
// Returns:
//
//	代理预检状态。
func readProxy() proxyStatus {
	names := []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY"}
	found := make([]string, 0, len(names))
	for _, name := range names {
		if strings.TrimSpace(os.Getenv(name)) != "" {
			found = append(found, name)
		}
	}
	return proxyStatus{Detected: len(found) > 0, Variables: found}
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

// pathKey 返回用于去重与比较的路径键。
//
// Args:
//
//	value: 路径。
//
// Returns:
//
//	小写规范化路径。
func pathKey(value string) string {
	return strings.ToLower(filepath.Clean(value))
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
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}
