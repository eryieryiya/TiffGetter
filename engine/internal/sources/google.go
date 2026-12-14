package sources

import (
	"context"
	"fmt"
	"sort"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/geo"
	"github.com/eryieryiya/tiffgetter-go/internal/tiles"
)

// googleSource 通过 Python sidecar 桥接 Google Earth 实验性协议。
type googleSource struct {
	info   contract.SourceInfo
	client *geo.Client
}

// newGoogle 创建 Google Earth 数据源。
//
// Args:
//
//	info: 数据源能力。
//	opts: 构造参数。
//
// Returns:
//
//	Source。
func newGoogle(info contract.SourceInfo, opts Options) Source {
	return &googleSource{info: info, client: opts.Geo}
}

// Info 返回数据源能力描述。
//
// Returns:
//
//	SourceInfo。
func (s *googleSource) Info() contract.SourceInfo {
	return s.info
}

// AvailableReleases 通过 sidecar 获取 release 列表。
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
func (s *googleSource) AvailableReleases(ctx context.Context, lat float64, lon float64, zoom int) ([]Release, error) {
	if err := validateCoordinate(lat, lon, zoom, 1, s.info.MaxZoom); err != nil {
		return nil, err
	}
	if s.client == nil {
		return nil, &ProviderError{
			Kind:   contract.FailureInterfaceChanged,
			Detail: "Python sidecar 不可用，Google Earth 数据源无法使用",
		}
	}
	items, err := s.client.GoogleReleases(ctx, lat, lon, zoom)
	if err != nil {
		return nil, &ProviderError{Kind: contract.FailureInterfaceChanged, Detail: err.Error()}
	}
	releases := make([]Release, 0, len(items))
	for _, item := range items {
		releases = append(releases, Release{
			ID:             item.ID,
			Date:           item.Date,
			Name:           item.Name,
			Source:         s.info.Name,
			Attribution:    s.info.Attribution,
			MetadataSource: "native",
		})
	}
	sort.Slice(releases, func(i int, j int) bool { return releases[i].Date < releases[j].Date })
	return releases, nil
}

// FetchTile 不会被调用；Google 使用整幅 release 资产。
//
// Args:
//
//	ctx: 请求上下文。
//	z, x, y: 瓦片坐标。
//	release: 影像版本。
//
// Returns:
//
//	固定返回 interface_changed 失败。
func (s *googleSource) FetchTile(ctx context.Context, z int, x int, y int, release Release) tiles.TileResult {
	return tiles.Failure(contract.FailureInterfaceChanged, "Google 数据源不支持逐瓦片输出", "", nil)
}

// DownloadRelease 通过 sidecar 渲染指定 release 并返回 PNG 与边界。
//
// Args:
//
//	ctx: 请求上下文。
//	lat, lon: 坐标。
//	zoom: 缩放级别。
//	bufferRadius: 缓冲半径，米。
//	release: 影像版本。
//	outputDir: sidecar 临时输出目录。
//
// Returns:
//
//	(*ReleaseAsset, error)。
func (s *googleSource) DownloadRelease(ctx context.Context, lat float64, lon float64, zoom int, bufferRadius int, release Release, outputDir string) (*ReleaseAsset, error) {
	if s.client == nil {
		return nil, &ProviderError{
			Kind:   contract.FailureInterfaceChanged,
			Detail: "Python sidecar 不可用，Google Earth 数据源无法使用",
		}
	}
	result, err := s.client.GoogleDownloadRelease(ctx, geo.GoogleDownloadParams{
		Lat:           lat,
		Lon:           lon,
		Zoom:          zoom,
		BufferRadiusM: bufferRadius,
		Date:          release.Date,
		Name:          release.Name,
		OutputDir:     outputDir,
	})
	if err != nil {
		return nil, &ProviderError{Kind: contract.FailureInterfaceChanged, Detail: err.Error()}
	}
	asset := &ReleaseAsset{
		Status:            result.Status,
		MetadataSource:    strPtr("native"),
		MetadataFetchedAt: nil,
	}
	if result.Assets != nil && result.Assets.PNG != nil {
		asset.PNG = *result.Assets.PNG
	}
	if result.Assets != nil && result.Assets.TIF != nil {
		asset.TIF = result.Assets.TIF
	}
	if result.Item != nil {
		asset.Bounds = result.Item.Bounds
		asset.FailureKind = result.Item.FailureKind
		asset.Detail = result.Item.Detail
		asset.MetadataSource = result.Item.MetadataSource
		asset.MetadataFetchedAt = result.Item.MetadataFetchedAt
		if result.Item.Status != "" {
			asset.Status = result.Item.Status
		}
	}
	if asset.PNG == "" && asset.Status == contract.StatusSuccess {
		return nil, &ProviderError{Kind: contract.FailureInterfaceChanged, Detail: fmt.Sprintf("Google release %s 未返回 PNG 资产", release.Date)}
	}
	return asset, nil
}

// strPtr 返回字符串指针。
//
// Args:
//
//	value: 字符串。
//
// Returns:
//
//	*string。
func strPtr(value string) *string {
	return &value
}
