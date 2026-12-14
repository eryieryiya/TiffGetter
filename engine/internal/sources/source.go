// Package sources 实现五个瓦片数据源与 SourceInfo 注册表。
package sources

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/geo"
	"github.com/eryieryiya/tiffgetter-go/internal/tiles"
)

// Release 描述一个可用影像版本。
type Release struct {
	ID                string
	Date              string
	Name              string
	Source            string
	Attribution       string
	MetadataSource    string
	MetadataFetchedAt string
	Extra             map[string]any
}

// Source 是瓦片数据源接口。
type Source interface {
	Info() contract.SourceInfo
	AvailableReleases(ctx context.Context, lat float64, lon float64, zoom int) ([]Release, error)
	FetchTile(ctx context.Context, z int, x int, y int, release Release) tiles.TileResult
}

// ReleaseAsset 是数据源直接渲染的 release 产物。
type ReleaseAsset struct {
	PNG               string
	TIF               *string
	Bounds            *contract.Bounds
	Status            string
	FailureKind       *contract.FailureKind
	Detail            *string
	MetadataSource    *string
	MetadataFetchedAt *string
}

// AssetSource 表示可直接输出整幅 release 影像的数据源。
type AssetSource interface {
	DownloadRelease(ctx context.Context, lat float64, lon float64, zoom int, bufferRadius int, release Release, outputDir string) (*ReleaseAsset, error)
}

// ProviderError 表示数据源元数据或协议层失败。
type ProviderError struct {
	Kind   contract.FailureKind
	Detail string
}

// Error 返回失败说明。
func (e *ProviderError) Error() string {
	return e.Detail
}

// Options 是数据源构造参数。
type Options struct {
	HTTPClient  *http.Client
	MetadataURL string
	TileURL     string
	FallbackURL string
	CachePath   string
	Now         func() time.Time
	Geo         *geo.Client
}

// Registry 按固定顺序返回全部数据源能力描述。
//
// Returns:
//
//	SourceInfo 列表。
func Registry() []contract.SourceInfo {
	return []contract.SourceInfo{
		{
			Name:            "wayback",
			DisplayName:     "ESRI Wayback",
			SupportsHistory: true,
			MinZoom:         1,
			MaxZoom:         20,
			MaxConcurrency:  10,
			Attribution:     "Esri World Imagery Wayback",
			VerifyTLS:       false,
		},
		{
			Name:            "esri",
			DisplayName:     "ESRI 当前影像",
			SupportsHistory: false,
			MinZoom:         1,
			MaxZoom:         18,
			MaxConcurrency:  8,
			Attribution:     "Esri World Imagery",
			VerifyTLS:       false,
		},
		{
			Name:            "google",
			DisplayName:     "Google Earth（实验性）",
			SupportsHistory: true,
			MinZoom:         1,
			MaxZoom:         20,
			MaxConcurrency:  4,
			Attribution:     "Google",
			Experimental:    true,
			UsageNote:       "实验性：使用非公开接口，可能随时失效；不建议用于生产批量任务。",
			VerifyTLS:       true,
		},
		{
			Name:            "bing",
			DisplayName:     "Bing 影像",
			SupportsHistory: false,
			MinZoom:         1,
			MaxZoom:         19,
			MaxConcurrency:  4,
			Attribution:     "Microsoft Bing Maps",
			VerifyTLS:       true,
		},
		{
			Name:            "osm",
			DisplayName:     "OpenStreetMap",
			SupportsHistory: false,
			MinZoom:         1,
			MaxZoom:         19,
			MaxConcurrency:  2,
			Attribution:     "© OpenStreetMap contributors",
			UsageNote:       "OSM 公共瓦片仅适合轻量、单点使用；批量下载请改用 ESRI 或 Bing，否则可能被限流或封禁。",
			VerifyTLS:       true,
		},
	}
}

// Info 返回指定数据源的能力描述。
//
// Args:
//
//	name: 数据源名称。
//
// Returns:
//
//	(SourceInfo, 是否存在)。
func Info(name string) (contract.SourceInfo, bool) {
	for _, info := range Registry() {
		if info.Name == name {
			return info, true
		}
	}
	return contract.SourceInfo{}, false
}

// New 创建数据源实例。
//
// Args:
//
//	name: 数据源名称。
//	opts: 构造参数。
//
// Returns:
//
//	(Source, error)。
func New(name string, opts Options) (Source, error) {
	info, ok := Info(name)
	if !ok {
		return nil, &ProviderError{Kind: contract.FailureInternal, Detail: fmt.Sprintf("未知数据源: %q", name)}
	}
	switch name {
	case "wayback":
		return newWayback(info, opts), nil
	case "esri":
		return newEsriCurrent(info, opts), nil
	case "bing":
		return newBing(info, opts), nil
	case "osm":
		return newOSM(info, opts), nil
	case "google":
		return newGoogle(info, opts), nil
	}
	return nil, &ProviderError{Kind: contract.FailureInternal, Detail: fmt.Sprintf("未知数据源: %q", name)}
}
