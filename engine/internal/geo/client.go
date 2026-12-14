// Package geo 提供 TiffGetter Python sidecar 的 stdin/stdout JSON 行客户端。
package geo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
)

// ErrUnavailable 表示 sidecar 进程不可用。
var ErrUnavailable = errors.New("Python sidecar 不可用")

// Config 是 sidecar 启动配置。
type Config struct {
	Python     string
	ScriptPath string
	Env        []string
}

// Health 是 sidecar 健康状态。
type Health struct {
	Status        string   `json:"status"`
	SchemaVersion string   `json:"schema_version"`
	Version       string   `json:"version"`
	Python        string   `json:"python"`
	Rasterio      bool     `json:"rasterio"`
	Methods       []string `json:"methods"`
}

// SidecarError 是 sidecar 返回的结构化错误。
type SidecarError struct {
	Kind   string
	Detail string
}

// Error 返回错误说明。
func (e *SidecarError) Error() string {
	return e.Detail
}

// GoogleRelease 是 sidecar 返回的 Google Earth release。
type GoogleRelease struct {
	ID          string  `json:"id"`
	Date        string  `json:"date"`
	Name        string  `json:"name"`
	Source      string  `json:"source"`
	Attribution string  `json:"attribution"`
	GeLevel     *int    `json:"ge_level"`
	HexDate     *string `json:"hex_date"`
	Epoch       *int64  `json:"epoch"`
	IsCurrent   *bool   `json:"is_current"`
}

// GoogleAssets 是 sidecar 返回的资产路径。
type GoogleAssets struct {
	PNG      *string `json:"png"`
	TIF      *string `json:"tif"`
	Metadata *string `json:"metadata"`
}

// GoogleDownloadParams 是 google.download_release 参数。
type GoogleDownloadParams struct {
	Lat           float64
	Lon           float64
	Zoom          int
	BufferRadiusM int
	Date          string
	Name          string
	OutputDir     string
}

// GoogleDownloadResult 是 google.download_release 结果。
type GoogleDownloadResult struct {
	Status    string               `json:"status"`
	ExitCode  int                  `json:"exit_code"`
	OutputDir string               `json:"output_dir"`
	Assets    *GoogleAssets        `json:"assets"`
	Item      *contract.ItemResult `json:"item"`
}

// Transport 抽象一条请求/响应传输。
type Transport interface {
	RoundTrip(line []byte) ([]byte, error)
	Close() error
}

// Client 是串行的 sidecar 客户端。
type Client struct {
	transport Transport
	mu        sync.Mutex
	nextID    int
	health    *Health
}

// NewClient 使用给定传输创建客户端。
//
// Args:
//
//	transport: 请求/响应传输。
//
// Returns:
//
//	*Client。
func NewClient(transport Transport) *Client {
	return &Client{transport: transport}
}

// Start 启动 sidecar 进程并校验 schema 版本。
//
// Args:
//
//	cfg: 启动配置。
//
// Returns:
//
//	(*Client, error)；健康检查或版本校验失败时返回错误。
func Start(cfg Config) (*Client, error) {
	python := cfg.Python
	if python == "" {
		python = os.Getenv("TIFFGETTER_PYTHON")
	}
	if python == "" {
		python = "python"
	}
	script := cfg.ScriptPath
	if script == "" {
		script = findDefaultScript()
	}
	if script == "" {
		return nil, fmt.Errorf("%w: 找不到 python/sidecar.py", ErrUnavailable)
	}
	transport, err := startProcess(python, script, cfg.Env)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	client := NewClient(transport)
	health, err := client.Health(context.Background())
	if err != nil {
		transport.Close()
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if health.SchemaVersion != contract.SchemaVersion {
		transport.Close()
		return nil, fmt.Errorf("%w: schema_version=%s，期望 %s", ErrUnavailable, health.SchemaVersion, contract.SchemaVersion)
	}
	return client, nil
}

// findDefaultScript 在常见位置查找 python/sidecar.py。
//
// Returns:
//
//	脚本绝对路径；找不到时返回空字符串。
func findDefaultScript() string {
	candidates := make([]string, 0, 4)
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(cwd, "python", "sidecar.py"))
		candidates = append(candidates, filepath.Join(cwd, "..", "python", "sidecar.py"))
	}
	if executable, err := os.Executable(); err == nil {
		dir := filepath.Dir(executable)
		candidates = append(candidates, filepath.Join(dir, "python", "sidecar.py"))
		candidates = append(candidates, filepath.Join(dir, "..", "python", "sidecar.py"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			absolute, err := filepath.Abs(candidate)
			if err == nil {
				return absolute
			}
			return candidate
		}
	}
	return ""
}

// Close 关闭 sidecar 进程。
func (c *Client) Close() error {
	if c.transport == nil {
		return nil
	}
	return c.transport.Close()
}

// Health 调用 health 并返回健康状态。
//
// Args:
//
//	ctx: 请求上下文。
//
// Returns:
//
//	(*Health, error)。
func (c *Client) Health(ctx context.Context) (*Health, error) {
	var health Health
	if err := c.call(ctx, "health", map[string]any{}, &health); err != nil {
		return nil, err
	}
	if health.Status != "ok" {
		return nil, fmt.Errorf("sidecar 状态异常: %s", health.Status)
	}
	c.mu.Lock()
	c.health = &health
	c.mu.Unlock()
	return &health, nil
}

// CachedHealth 返回最近一次健康状态。
//
// Returns:
//
//	(*Health, 是否存在)。
func (c *Client) CachedHealth() (*Health, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.health == nil {
		return nil, false
	}
	copyHealth := *c.health
	return &copyHealth, true
}

// ParseCoordinates 调用 sidecar 解析 CSV/SHP 坐标文件。
//
// Args:
//
//	ctx: 请求上下文。
//	path: 坐标文件路径。
//
// Returns:
//
//	(坐标点列表, error)。
func (c *Client) ParseCoordinates(ctx context.Context, path string) ([]contract.Point, error) {
	var points []contract.Point
	if err := c.call(ctx, "parse_coordinates", map[string]any{"path": path}, &points); err != nil {
		return nil, err
	}
	return points, nil
}

// WriteGeoTIFF 调用 sidecar 把 PNG 写入 GeoTIFF。
//
// Args:
//
//	ctx: 请求上下文。
//	pngPath: 输入 PNG 路径。
//	tifPath: 输出 GeoTIFF 路径。
//	bounds: WGS84 边界。
//
// Returns:
//
//	(是否成功, error)。
func (c *Client) WriteGeoTIFF(ctx context.Context, pngPath string, tifPath string, bounds contract.Bounds) (bool, error) {
	params := map[string]any{
		"png_path": pngPath,
		"tif_path": tifPath,
		"bounds":   bounds,
	}
	var written bool
	if err := c.call(ctx, "write_geotiff", params, &written); err != nil {
		return false, err
	}
	return written, nil
}

// GoogleReleases 调用 sidecar 获取 Google Earth release 列表。
//
// Args:
//
//	ctx: 请求上下文。
//	lat, lon: 坐标。
//	zoom: 缩放级别。
//
// Returns:
//
//	(release 列表, error)。
func (c *Client) GoogleReleases(ctx context.Context, lat float64, lon float64, zoom int) ([]GoogleRelease, error) {
	params := map[string]any{"lat": lat, "lon": lon, "zoom": zoom}
	var releases []GoogleRelease
	if err := c.call(ctx, "google.releases", params, &releases); err != nil {
		return nil, err
	}
	return releases, nil
}

// GoogleDownloadRelease 调用 sidecar 渲染单个 Google release。
//
// Args:
//
//	ctx: 请求上下文。
//	params: 下载参数。
//
// Returns:
//
//	(*GoogleDownloadResult, error)。
func (c *Client) GoogleDownloadRelease(ctx context.Context, params GoogleDownloadParams) (*GoogleDownloadResult, error) {
	payload := map[string]any{
		"lat":             params.Lat,
		"lon":             params.Lon,
		"zoom":            params.Zoom,
		"buffer_radius_m": params.BufferRadiusM,
		"date":            params.Date,
		"name":            params.Name,
		"output_dir":      params.OutputDir,
	}
	var result GoogleDownloadResult
	if err := c.call(ctx, "google.download_release", payload, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// call 发送一条请求并解析响应。
//
// Args:
//
//	ctx: 请求上下文。
//	method: sidecar 方法名。
//	params: 参数对象。
//	out: 结果目标；nil 表示不解析。
//
// Returns:
//
//	传输、协议或业务错误。
func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	if c.transport == nil {
		return ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	c.nextID++
	id := strconv.Itoa(c.nextID)
	c.mu.Unlock()
	request := map[string]any{
		"id":     id,
		"method": method,
		"params": params,
	}
	line, err := json.Marshal(request)
	if err != nil {
		return err
	}
	responseLine, err := c.transport.RoundTrip(line)
	if err != nil {
		return err
	}
	var response struct {
		ID     string          `json:"id"`
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Kind   string `json:"kind"`
			Detail string `json:"detail"`
		} `json:"error"`
	}
	if err := json.Unmarshal(responseLine, &response); err != nil {
		return fmt.Errorf("解析 sidecar 响应失败: %v", err)
	}
	if !response.OK {
		if response.Error == nil {
			return &SidecarError{Kind: string(contract.FailureInternal), Detail: "sidecar 未返回错误详情"}
		}
		return &SidecarError{Kind: response.Error.Kind, Detail: response.Error.Detail}
	}
	if out != nil {
		if err := json.Unmarshal(response.Result, out); err != nil {
			return fmt.Errorf("解析 sidecar 结果失败: %v", err)
		}
	}
	return nil
}

// processTransport 通过子进程 stdin/stdout 交换 JSON 行。
type processTransport struct {
	command *exec.Cmd
	stdin   io.WriteCloser
	stdout  *bufio.Reader
	stderr  *bytes.Buffer
	mu      sync.Mutex
}

// startProcess 启动 sidecar 子进程。
//
// Args:
//
//	python: Python 解释器。
//	script: sidecar 脚本路径。
//	extraEnv: 追加环境变量。
//
// Returns:
//
//	(Transport, error)。
func startProcess(python string, script string, extraEnv []string) (Transport, error) {
	command := exec.Command(python, script)
	command.Env = append(os.Environ(), extraEnv...)
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &bytes.Buffer{}
	command.Stderr = stderr
	if err := command.Start(); err != nil {
		return nil, err
	}
	return &processTransport{
		command: command,
		stdin:   stdin,
		stdout:  bufio.NewReader(stdout),
		stderr:  stderr,
	}, nil
}

// RoundTrip 写入一行请求并读取一行响应。
//
// Args:
//
//	line: JSON 请求。
//
// Returns:
//
//	(响应行, error)。
func (t *processTransport) RoundTrip(line []byte) ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, err := t.stdin.Write(append(line, '\n')); err != nil {
		return nil, fmt.Errorf("%w: %v %s", ErrUnavailable, err, t.stderrText())
	}
	response, err := t.stdout.ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("%w: %v %s", ErrUnavailable, err, t.stderrText())
	}
	return response, nil
}

// Close 关闭 stdin 并等待进程退出。
func (t *processTransport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stdin != nil {
		_ = t.stdin.Close()
	}
	if t.command == nil || t.command.Process == nil {
		return nil
	}
	return t.command.Wait()
}

// stderrText 返回子进程 stderr 文本。
//
// Returns:
//
//	stderr 内容。
func (t *processTransport) stderrText() string {
	if t.stderr == nil {
		return ""
	}
	return t.stderr.String()
}
