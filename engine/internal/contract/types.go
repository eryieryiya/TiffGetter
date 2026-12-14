// Package contract 定义 TiffGetter v1 契约类型、失败分类与退出码。
//
// 字段名与 TiffGetter-Contract/contract/v1 的 JSON Schema 完全一致。
package contract

// SchemaVersion 是当前契约版本。
const SchemaVersion = "1.0"

// 结果项状态。
const (
	StatusSuccess   = "success"
	StatusExisting  = "existing"
	StatusDuplicate = "duplicate"
	StatusFailed    = "failed"
)

// 运行状态。
const (
	RunSuccess   = "success"
	RunPartial   = "partial"
	RunFailed    = "failed"
	RunCancelled = "cancelled"
)

// 退出码。
const (
	ExitSuccess          = 0
	ExitParamError       = 2
	ExitPartial          = 3
	ExitFailed           = 4
	ExitInterfaceChanged = 5
	ExitCancelled        = 6
)

// FailureKind 表示瓦片、元数据或运行失败的分类。
type FailureKind string

// 失败分类取值。
const (
	FailureNoReleases       FailureKind = "no_releases"
	FailureOutOfRange       FailureKind = "out_of_range"
	FailureNetwork          FailureKind = "network"
	FailureTimeout          FailureKind = "timeout"
	FailureTLS              FailureKind = "tls"
	FailureHTTPError        FailureKind = "http_error"
	FailureForbidden        FailureKind = "forbidden"
	FailureRateLimited      FailureKind = "rate_limited"
	FailureServer           FailureKind = "server"
	FailureBlocked          FailureKind = "blocked"
	FailureInvalidContent   FailureKind = "invalid_content"
	FailureIncompleteTiles  FailureKind = "incomplete_tiles"
	FailureInterfaceChanged FailureKind = "interface_changed"
	FailureInternal         FailureKind = "internal"
	FailureCancelled        FailureKind = "cancelled"
)

// FailureKinds 按契约顺序返回全部失败分类。
func FailureKinds() []FailureKind {
	return []FailureKind{
		FailureNoReleases,
		FailureOutOfRange,
		FailureNetwork,
		FailureTimeout,
		FailureTLS,
		FailureHTTPError,
		FailureForbidden,
		FailureRateLimited,
		FailureServer,
		FailureBlocked,
		FailureInvalidContent,
		FailureIncompleteTiles,
		FailureInterfaceChanged,
		FailureInternal,
		FailureCancelled,
	}
}

// SourceNames 按注册表顺序返回全部数据源名称。
func SourceNames() []string {
	return []string{"wayback", "esri", "google", "bing", "osm"}
}

// IsValidSource 判断数据源名称是否在契约枚举内。
func IsValidSource(name string) bool {
	for _, item := range SourceNames() {
		if item == name {
			return true
		}
	}
	return false
}

// Point 是单个坐标点。
type Point struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

// FetchOptions 是抓取参数。
type FetchOptions struct {
	Zoom             int     `json:"zoom"`
	BufferRadiusM    int     `json:"buffer_radius_m"`
	DateStart        *string `json:"date_start"`
	DateEnd          *string `json:"date_end"`
	Dedup            bool    `json:"dedup"`
	CoordConcurrency int     `json:"coord_concurrency"`
}

// OutputOptions 是输出位置参数。
type OutputOptions struct {
	Root   *string `json:"root"`
	Layout string  `json:"layout"`
}

// FetchRequest 是 v1 抓取请求。
type FetchRequest struct {
	SchemaVersion string        `json:"schema_version"`
	RequestID     string        `json:"request_id"`
	Source        string        `json:"source"`
	Points        []Point       `json:"points"`
	Options       FetchOptions  `json:"options"`
	Output        OutputOptions `json:"output"`
}

// Bounds 是 WGS84 边界。
type Bounds struct {
	MinLon float64 `json:"min_lon"`
	MinLat float64 `json:"min_lat"`
	MaxLon float64 `json:"max_lon"`
	MaxLat float64 `json:"max_lat"`
}

// Sample 是一条失败样本。
type Sample struct {
	Kind       string `json:"kind"`
	HTTPStatus *int   `json:"http_status"`
	URL        string `json:"url"`
	Detail     string `json:"detail"`
}

// Diagnostics 是瓦片级失败诊断。
type Diagnostics struct {
	ByKind      map[string]int `json:"by_kind"`
	FailedTiles int            `json:"failed_tiles"`
	Samples     []Sample       `json:"samples"`
}

// NewDiagnostics 返回空的诊断信息。
func NewDiagnostics() Diagnostics {
	return Diagnostics{
		ByKind:  map[string]int{},
		Samples: []Sample{},
	}
}

// Assets 是单个 release 的产物路径。
type Assets struct {
	PNG      *string `json:"png"`
	TIF      *string `json:"tif"`
	Metadata *string `json:"metadata"`
}

// ItemResult 是单个 release 的处理结果。
type ItemResult struct {
	PointID           string       `json:"point_id"`
	PointName         string       `json:"point_name"`
	Date              string       `json:"date"`
	ReleaseID         *string      `json:"release_id"`
	Status            string       `json:"status"`
	FailureKind       *FailureKind `json:"failure_kind"`
	Detail            *string      `json:"detail"`
	EffectiveZoom     int          `json:"effective_zoom"`
	Assets            Assets       `json:"assets"`
	Bounds            *Bounds      `json:"bounds"`
	Diagnostics       Diagnostics  `json:"diagnostics"`
	MetadataSource    *string      `json:"metadata_source"`
	MetadataFetchedAt *string      `json:"metadata_fetched_at"`
}

// FetchResult 是 v1 抓取结果。
type FetchResult struct {
	SchemaVersion string       `json:"schema_version"`
	RequestID     string       `json:"request_id"`
	Status        string       `json:"status"`
	ExitCode      int          `json:"exit_code"`
	StartedAt     string       `json:"started_at"`
	FinishedAt    string       `json:"finished_at"`
	Items         []ItemResult `json:"items"`
	Diagnostics   Diagnostics  `json:"diagnostics"`
}

// Event 是 v1 运行事件。
type Event struct {
	Type          string         `json:"type"`
	SchemaVersion string         `json:"schema_version"`
	JobID         string         `json:"job_id"`
	Sequence      int            `json:"sequence"`
	Timestamp     string         `json:"timestamp"`
	Item          map[string]any `json:"item"`
}

// SourceInfo 是数据源静态能力描述。
type SourceInfo struct {
	Name            string `json:"name"`
	DisplayName     string `json:"display_name"`
	SupportsHistory bool   `json:"supports_history"`
	MinZoom         int    `json:"min_zoom"`
	MaxZoom         int    `json:"max_zoom"`
	MaxConcurrency  int    `json:"max_concurrency"`
	Attribution     string `json:"attribution"`
	Experimental    bool   `json:"experimental"`
	UsageNote       string `json:"usage_note"`
	VerifyTLS       bool   `json:"verify_tls"`
}

// CleanupFailure 是一条删除失败记录。
type CleanupFailure struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// CleanupResult 是残留清理结果。
type CleanupResult struct {
	SchemaVersion string           `json:"schema_version"`
	TempOnly      bool             `json:"temp_only"`
	Requested     []string         `json:"requested"`
	Deleted       []string         `json:"deleted"`
	Skipped       []string         `json:"skipped"`
	Failed        []CleanupFailure `json:"failed"`
}

// Residual 是一条可清理残留。
type Residual struct {
	Path      string  `json:"path"`
	Kind      string  `json:"kind"`
	SizeBytes int64   `json:"size_bytes"`
	MTime     float64 `json:"mtime"`
	IsDir     bool    `json:"is_dir"`
	Active    bool    `json:"active"`
}

// CoordinatePreview 是坐标文件解析结果。
type CoordinatePreview struct {
	SchemaVersion string  `json:"schema_version"`
	Path          string  `json:"path"`
	Format        string  `json:"format"`
	Total         int     `json:"total"`
	Points        []Point `json:"points"`
}
