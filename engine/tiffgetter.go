// Package tiffgetter 是 TiffGetter Go 采集内核的公共门面。
//
// 外部项目只依赖本包，通过 type alias 与薄包装复用 internal 实现。
package tiffgetter

import (
	"context"
	"fmt"
	"net/http"
	"sync"

	"github.com/eryieryiya/tiffgetter-go/internal/api"
	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/executor"
	"github.com/eryieryiya/tiffgetter-go/internal/geo"
	"github.com/eryieryiya/tiffgetter-go/internal/jobs"
	"github.com/eryieryiya/tiffgetter-go/internal/sources"
)

// SourceInfo 是数据源能力描述。
type SourceInfo = contract.SourceInfo

// FetchRequest 是 v1 抓取请求。
type FetchRequest = contract.FetchRequest

// FetchResult 是 v1 抓取结果。
type FetchResult = contract.FetchResult

// FetchOptions 是抓取参数。
type FetchOptions = contract.FetchOptions

// OutputOptions 是输出位置参数。
type OutputOptions = contract.OutputOptions

// Point 是单个坐标点。
type Point = contract.Point

// Event 是 v1 运行事件。
type Event = contract.Event

// CleanupItem 是可清理残留项。
type CleanupItem = contract.Residual

// CleanupResult 是残留清理结果。
type CleanupResult = contract.CleanupResult

// Job 是任务快照。
type Job = jobs.Job

// APIConfig 是 HTTP API 配置。
type APIConfig = api.Config

// Config 是执行器配置。
type Config struct {
	PythonPath     string
	ContractPath   string
	OutputRoot     string
	SidecarEnabled bool
}

// Executor 懒启动 Python sidecar 并执行抓取请求。
type Executor struct {
	cfg        Config
	mu         sync.Mutex
	client     *geo.Client
	sidecarErr error
}

// NewExecutor 创建执行器；sidecar 在首次需要时启动。
//
// Args:
//
//	cfg: 执行器配置。
//
// Returns:
//
//	(*Executor, error)。
func NewExecutor(cfg Config) (*Executor, error) {
	return &Executor{cfg: cfg}, nil
}

// OutputRoot 返回请求的输出根目录。
//
// Args:
//
//	request: 抓取请求。
//
// Returns:
//
//	输出根目录。
func (e *Executor) OutputRoot(request FetchRequest) string {
	return executor.New(executor.Options{OutputRoot: e.cfg.OutputRoot}).OutputRoot(&request)
}

// Fetch 执行一次抓取请求。
//
// Args:
//
//	ctx: 取消上下文。
//	request: 抓取请求。
//	sink: 事件接收函数，可为 nil。
//
// Returns:
//
//	(FetchResult, error)。
func (e *Executor) Fetch(ctx context.Context, request FetchRequest, sink func(Event)) (FetchResult, error) {
	client, sidecarErr := e.sidecar()
	warnings := make([]string, 0, 1)
	if !e.cfg.SidecarEnabled {
		warnings = append(warnings, "Python sidecar 未启用，GeoTIFF/SHP/Google 功能不可用")
	} else if sidecarErr != nil {
		warnings = append(warnings, fmt.Sprintf("Python sidecar 不可用（%v），GeoTIFF/SHP/Google 功能不可用", sidecarErr))
	}
	options := executor.Options{
		Geo:             client,
		EventSink:       sink,
		StartupWarnings: warnings,
		OutputRoot:      e.cfg.OutputRoot,
		TempRoot:        e.cfg.OutputRoot,
	}
	result := executor.New(options).Run(ctx, &request)
	return *result, nil
}

// ParseCoordinates 调用 sidecar 解析 CSV/SHP 坐标文件。
//
// Args:
//
//	ctx: 请求上下文。
//	filePath: 坐标文件路径。
//
// Returns:
//
//	([]Point, error)。
func (e *Executor) ParseCoordinates(ctx context.Context, filePath string) ([]Point, error) {
	client, err := e.sidecar()
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, fmt.Errorf("%w: sidecar 未启用", geo.ErrUnavailable)
	}
	return client.ParseCoordinates(ctx, filePath)
}

// Close 终止已启动的 sidecar 进程。
//
// Returns:
//
//	关闭错误。
func (e *Executor) Close() error {
	e.mu.Lock()
	client := e.client
	e.client = nil
	e.mu.Unlock()
	if client != nil {
		return client.Close()
	}
	return nil
}

// sidecar 返回懒启动的 sidecar 客户端；未启用时返回 nil。
//
// Returns:
//
//	(*geo.Client, error)。
func (e *Executor) sidecar() (*geo.Client, error) {
	if !e.cfg.SidecarEnabled {
		return nil, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.client != nil {
		return e.client, nil
	}
	if e.sidecarErr != nil {
		return nil, e.sidecarErr
	}
	client, err := geo.Start(geo.Config{
		Python:       e.cfg.PythonPath,
		ContractPath: e.cfg.ContractPath,
	})
	if err != nil {
		e.sidecarErr = err
		return nil, err
	}
	e.client = client
	return client, nil
}

// ResolveContractPath 返回配置指定、随程序分发或位于仓库内的 Python 包目录。
func ResolveContractPath() string {
	return geo.ResolveContractPath()
}

// Manager 管理同一时刻唯一运行的任务。
type Manager struct {
	*jobs.Manager
	executor *Executor
}

// NewManager 创建任务管理器。
//
// Args:
//
//	ex: 抓取执行器。
//
// Returns:
//
//	*Manager。
func NewManager(ex *Executor) *Manager {
	return &Manager{Manager: jobs.NewManager(ex), executor: ex}
}

// NewAPI 创建 HTTP API 处理器。
//
// Args:
//
//	manager: 任务管理器。
//	cfg: API 配置。
//
// Returns:
//
//	http.Handler。
func NewAPI(manager *Manager, cfg APIConfig) http.Handler {
	if cfg.ParseCoordinates == nil && manager != nil && manager.executor != nil {
		cfg.ParseCoordinates = manager.executor.ParseCoordinates
	}
	return api.New(manager.Manager, cfg)
}

// ListSources 返回全部数据源能力描述。
//
// Returns:
//
//	SourceInfo 列表。
func ListSources() []SourceInfo {
	return sources.Registry()
}

// ScanCleanup 扫描根目录内的可清理残留。
//
// Args:
//
//	root: 扫描根目录。
//
// Returns:
//
//	可清理项列表。
func ScanCleanup(root string) []CleanupItem {
	return executor.ScanResiduals(root)
}

// RunCleanup 删除给定残留路径。
//
// Args:
//
//	paths: 待删除路径。
//	tempOnly: 为 true 时仅删除 temp_tiles_* 目录。
//
// Returns:
//
//	CleanupResult。
func RunCleanup(paths []string, tempOnly bool) CleanupResult {
	return executor.Cleanup(paths, tempOnly)
}

// CoordinateTemplateCSV 返回坐标 CSV 模板。
//
// Returns:
//
//	模板文本。
func CoordinateTemplateCSV() string {
	return api.CoordinateTemplateCSV()
}
