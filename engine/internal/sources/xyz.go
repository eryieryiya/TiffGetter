package sources

import (
	"context"
	"fmt"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/tiles"
)

// buildURLFunc 构造瓦片 URL。
type buildURLFunc func(z int, x int, y int, release Release) string

// xyzSource 复用 “校验响应并返回字节” 的下载流程。
type xyzSource struct {
	info     contract.SourceInfo
	dl       *tiles.Downloader
	buildURL buildURLFunc
}

// Info 返回数据源能力描述。
//
// Returns:
//
//	SourceInfo。
func (s *xyzSource) Info() contract.SourceInfo {
	return s.info
}

// FetchTile 下载单张瓦片。
//
// Args:
//
//	ctx: 请求上下文。
//	z, x, y: 瓦片坐标。
//	release: 影像版本。
//
// Returns:
//
//	TileResult。
func (s *xyzSource) FetchTile(ctx context.Context, z int, x int, y int, release Release) tiles.TileResult {
	url := s.buildURL(z, x, y, release)
	if url == "" {
		return tiles.Failure(contract.FailureInternal, "空瓦片 URL", "", nil)
	}
	return s.dl.Fetch(ctx, url)
}

// newXYZSource 构造带默认 UA 的 XYZ 数据源。
//
// Args:
//
//	info: 数据源能力。
//	opts: 构造参数。
//	build: URL 构造函数。
//	headers: 额外请求头，可为 nil。
//
// Returns:
//
//	*xyzSource。
func newXYZSource(info contract.SourceInfo, opts Options, build buildURLFunc, headers map[string]string) *xyzSource {
	return &xyzSource{info: info, dl: newDownloader(info, opts, headers), buildURL: build}
}

// newDownloader 构造带默认 UA 的下载器。
//
// Args:
//
//	info: 数据源能力。
//	opts: 构造参数。
//	headers: 额外请求头，可为 nil。
//
// Returns:
//
//	*tiles.Downloader。
func newDownloader(info contract.SourceInfo, opts Options, headers map[string]string) *tiles.Downloader {
	dl := &tiles.Downloader{
		Client:        opts.HTTPClient,
		MaxRetries:    3,
		Backoff:       500 * time.Millisecond,
		RetryAfterCap: 30 * time.Second,
	}
	if dl.Client == nil {
		dl.Client = tiles.NewHTTPClient(info.VerifyTLS)
	}
	dl.Headers = map[string]string{"User-Agent": "TiffGetter/2.0"}
	for key, value := range headers {
		dl.Headers[key] = value
	}
	return dl
}

// esriCurrentSource 使用 ArcGIS World Imagery 瓦片地址，仅提供 current 版本。
type esriCurrentSource struct {
	*xyzSource
}

// newEsriCurrent 创建 ESRI 当前影像数据源。
//
// Args:
//
//	info: 数据源能力。
//	opts: 构造参数。
//
// Returns:
//
//	Source。
func newEsriCurrent(info contract.SourceInfo, opts Options) Source {
	template := "https://server.arcgisonline.com/arcgis/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}"
	if opts.TileURL != "" {
		template = opts.TileURL
	}
	base := newXYZSource(info, opts, func(z int, x int, y int, release Release) string {
		return formatTileURL(template, z, x, y, release)
	}, nil)
	return &esriCurrentSource{xyzSource: base}
}

// AvailableReleases 返回单个 current 版本。
//
// Args:
//
//	ctx: 请求上下文。
//	lat, lon: 坐标。
//	zoom: 缩放级别。
//
// Returns:
//
//	release 列表。
func (s *esriCurrentSource) AvailableReleases(ctx context.Context, lat float64, lon float64, zoom int) ([]Release, error) {
	if err := validateCoordinate(lat, lon, zoom, 1, 18); err != nil {
		return nil, err
	}
	return currentRelease(s.info), nil
}

// bingSource 使用 quadkey 瓦片地址，仅提供 current 版本。
type bingSource struct {
	*xyzSource
}

// newBing 创建 Bing 影像数据源。
//
// Args:
//
//	info: 数据源能力。
//	opts: 构造参数。
//
// Returns:
//
//	Source。
func newBing(info contract.SourceInfo, opts Options) Source {
	template := "https://t0.tiles.virtualearth.net/tiles/a{quadkey}?g=1"
	if opts.TileURL != "" {
		template = opts.TileURL
	}
	base := newXYZSource(info, opts, func(z int, x int, y int, release Release) string {
		if templateContains(template, "{quadkey}") {
			return replaceQuadkey(template, quadkey(x, y, z))
		}
		return formatTileURL(template, z, x, y, release)
	}, nil)
	return &bingSource{xyzSource: base}
}

// AvailableReleases 返回单个 current 版本。
//
// Args:
//
//	ctx: 请求上下文。
//	lat, lon: 坐标。
//	zoom: 缩放级别。
//
// Returns:
//
//	release 列表。
func (s *bingSource) AvailableReleases(ctx context.Context, lat float64, lon float64, zoom int) ([]Release, error) {
	if err := validateCoordinate(lat, lon, zoom, 1, 19); err != nil {
		return nil, err
	}
	return currentRelease(s.info), nil
}

// osmSource 使用 OSM 官方瓦片地址，仅提供 current 版本。
type osmSource struct {
	*xyzSource
}

// newOSM 创建 OpenStreetMap 数据源。
//
// Args:
//
//	info: 数据源能力。
//	opts: 构造参数。
//
// Returns:
//
//	Source。
func newOSM(info contract.SourceInfo, opts Options) Source {
	template := "https://tile.openstreetmap.org/{z}/{x}/{y}.png"
	if opts.TileURL != "" {
		template = opts.TileURL
	}
	headers := map[string]string{
		"User-Agent": "TiffGetter/2.0 (satellite imagery downloader; +https://github.com/eryieryiya/TiffGetter)",
		"Accept":     "image/png,image/*;q=0.8,*/*;q=0.5",
	}
	base := newXYZSource(info, opts, func(z int, x int, y int, release Release) string {
		return formatTileURL(template, z, x, y, release)
	}, headers)
	return &osmSource{xyzSource: base}
}

// AvailableReleases 返回单个 current 版本。
//
// Args:
//
//	ctx: 请求上下文。
//	lat, lon: 坐标。
//	zoom: 缩放级别。
//
// Returns:
//
//	release 列表。
func (s *osmSource) AvailableReleases(ctx context.Context, lat float64, lon float64, zoom int) ([]Release, error) {
	if err := validateCoordinate(lat, lon, zoom, 1, 19); err != nil {
		return nil, err
	}
	return currentRelease(s.info), nil
}

// currentRelease 构造非历史源的 current release。
//
// Args:
//
//	info: 数据源能力。
//
// Returns:
//
//	单元素 release 列表。
func currentRelease(info contract.SourceInfo) []Release {
	return []Release{{
		ID:          "current",
		Date:        "current",
		Name:        "当前影像",
		Source:      info.Name,
		Attribution: info.Attribution,
	}}
}

// validateCoordinate 校验坐标与 zoom 范围。
//
// Args:
//
//	lat, lon: 坐标。
//	zoom: 缩放级别。
//	minZoom, maxZoom: 数据源允许范围。
//
// Returns:
//
//	校验错误。
func validateCoordinate(lat float64, lon float64, zoom int, minZoom int, maxZoom int) error {
	if lat < -90.0 || lat > 90.0 {
		return &ProviderError{Kind: contract.FailureOutOfRange, Detail: fmt.Sprintf("lat 越界 %v，必须 ∈ [-90, 90]", lat)}
	}
	if lon < -180.0 || lon > 180.0 {
		return &ProviderError{Kind: contract.FailureOutOfRange, Detail: fmt.Sprintf("lon 越界 %v，必须 ∈ [-180, 180]", lon)}
	}
	if zoom < minZoom || zoom > maxZoom {
		return &ProviderError{Kind: contract.FailureOutOfRange, Detail: fmt.Sprintf("zoom 越界 %d，必须为 %d..%d 的整数", zoom, minZoom, maxZoom)}
	}
	return nil
}

// quadkey 按 Bing 规则逐位生成 quadkey。
//
// Args:
//
//	x, y: 瓦片坐标。
//	z: 缩放级别。
//
// Returns:
//
//	quadkey 字符串。
func quadkey(x int, y int, z int) string {
	digits := make([]byte, 0, z)
	for i := z - 1; i >= 0; i-- {
		tx := (x >> uint(i)) & 1
		ty := (y >> uint(i)) & 1
		digits = append(digits, byte('0'+tx+(ty<<1)))
	}
	return string(digits)
}
