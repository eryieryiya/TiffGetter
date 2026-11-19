package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/tiles"
)

const (
	// WaybackMetadataURL 是 ESRI 在线 wayback 元数据地址。
	WaybackMetadataURL = "https://wayback.maptiles.arcgis.com/arcgis/rest/services/world_imagery/MapServer?f=json"
	// WaybackTileURL 是 wayback 瓦片主模板。
	WaybackTileURL = "https://wayback.maptiles.arcgis.com/arcgis/rest/services/world_imagery/MapServer/tile/{wayback_id}/{z}/{y}/{x}"
	// WaybackFallbackURL 是 wayback 备用 WMTS 模板。
	WaybackFallbackURL = "https://wayback-a.maptiles.arcgis.com/arcgis/rest/services/world_imagery/wmts/1.0.0/default028mm/mapserver/tile/{wayback_id}/{z}/{y}/{x}"
	// WaybackCacheTTL 是元数据缓存有效期。
	WaybackCacheTTL = 24 * time.Hour
	// WaybackKnownVerifiedAt 是内置回退列表最近一次人工确认的日期。
	WaybackKnownVerifiedAt = "2026-05-28"
)

// WaybackDefaultCachePath 返回默认磁盘缓存路径。
//
// Returns:
//
//	data/cache/wayback_releases.json。
func WaybackDefaultCachePath() string {
	return filepath.Join("data", "cache", "wayback_releases.json")
}

var waybackDatePattern = regexp.MustCompile(`Wayback[ \(](\d{4}-\d{2}-\d{2})\)`)

// knownWaybackVersions 是内置回退列表。
var knownWaybackVersions = []struct {
	ID   string
	Date string
}{
	{ID: "20512", Date: "2026-05-28"},
	{ID: "32553", Date: "2024-08-15"},
	{ID: "64776", Date: "2023-08-31"},
	{ID: "296", Date: "2023-02-23"},
	{ID: "273", Date: "2023-01-27"},
}

// cachedRelease 是磁盘缓存中的 release。
type cachedRelease struct {
	ID          string `json:"id"`
	Date        string `json:"date"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	Attribution string `json:"attribution"`
	ReleaseID   string `json:"release_id,omitempty"`
}

// diskCache 是 wayback 元数据缓存文件结构。
type diskCache struct {
	FetchedAt string          `json:"fetched_at"`
	Releases  []cachedRelease `json:"releases"`
}

// waybackSource 从 ESRI 官方 endpoint 获取 release 并下载 wayback 瓦片。
type waybackSource struct {
	info        contract.SourceInfo
	dl          *tiles.Downloader
	client      *http.Client
	metadataURL string
	tileURL     string
	fallbackURL string
	cachePath   string
	now         func() time.Time

	mu       sync.Mutex
	memory   []Release
	memoryAt time.Time
}

// newWayback 创建 ESRI Wayback 数据源。
//
// Args:
//
//	info: 数据源能力。
//	opts: 构造参数。
//
// Returns:
//
//	Source。
func newWayback(info contract.SourceInfo, opts Options) Source {
	client := opts.HTTPClient
	if client == nil {
		client = tiles.NewHTTPClient(info.VerifyTLS)
	}
	metadataURL := opts.MetadataURL
	if metadataURL == "" {
		metadataURL = WaybackMetadataURL
	}
	tileURL := opts.TileURL
	if tileURL == "" {
		tileURL = WaybackTileURL
	}
	fallbackURL := opts.FallbackURL
	if fallbackURL == "" {
		fallbackURL = WaybackFallbackURL
	}
	cachePath := opts.CachePath
	if cachePath == "" {
		cachePath = WaybackDefaultCachePath()
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &waybackSource{
		info:        info,
		dl:          newDownloader(info, opts, nil),
		client:      client,
		metadataURL: metadataURL,
		tileURL:     tileURL,
		fallbackURL: fallbackURL,
		cachePath:   cachePath,
		now:         now,
	}
}

// Info 返回数据源能力描述。
//
// Returns:
//
//	SourceInfo。
func (s *waybackSource) Info() contract.SourceInfo {
	return s.info
}

// AvailableReleases 返回按日期升序的 release 列表。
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
func (s *waybackSource) AvailableReleases(ctx context.Context, lat float64, lon float64, zoom int) ([]Release, error) {
	if err := validateCoordinate(lat, lon, zoom, 1, 20); err != nil {
		return nil, err
	}
	releases, source, fetchedAt := s.resolveReleases(ctx)
	result := make([]Release, 0, len(releases))
	for _, release := range releases {
		copyRelease := release
		copyRelease.MetadataSource = source
		copyRelease.MetadataFetchedAt = fetchedAt
		result = append(result, copyRelease)
	}
	sort.Slice(result, func(i int, j int) bool { return result[i].Date < result[j].Date })
	return result, nil
}

// FetchTile 下载单张 wayback 瓦片，主模板失败时尝试备用模板。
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
func (s *waybackSource) FetchTile(ctx context.Context, z int, x int, y int, release Release) tiles.TileResult {
	if release.ID == "" {
		return tiles.Failure(contract.FailureInternal, "release 缺少 id", "", nil)
	}
	primaryURL := formatTileURL(s.tileURL, z, x, y, release)
	primary := s.dl.Fetch(ctx, primaryURL)
	if primary.OK {
		return primary
	}
	fallbackURL := formatTileURL(s.fallbackURL, z, x, y, release)
	fallback := s.dl.Fetch(ctx, fallbackURL)
	if fallback.OK {
		return fallback
	}
	detail := fmt.Sprintf(
		"主模板: %s - %s; 备用模板: %s - %s",
		primary.Kind, primary.Detail, fallback.Kind, fallback.Detail,
	)
	kind := fallback.Kind
	if kind == "" {
		kind = contract.FailureInternal
	}
	return tiles.Failure(kind, detail, fallbackURL, fallback.HTTPStatus)
}

// resolveReleases 按内存缓存 → 磁盘缓存 → 在线请求 → 内置回退的顺序解析 release。
//
// Args:
//
//	ctx: 请求上下文。
//
// Returns:
//
//	(releases, metadata_source, metadata_fetched_at)。
func (s *waybackSource) resolveReleases(ctx context.Context) ([]Release, string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if len(s.memory) > 0 && now.Sub(s.memoryAt) < WaybackCacheTTL {
		return append([]Release(nil), s.memory...), "cache", s.memoryAt.UTC().Format(time.RFC3339)
	}
	if releases, fetchedAt, ok := s.loadDiskCache(now); ok {
		s.memory = releases
		s.memoryAt = fetchedAt
		return append([]Release(nil), releases...), "cache", fetchedAt.UTC().Format(time.RFC3339)
	}
	online, err := s.fetchOnlineReleases(ctx)
	if err == nil && len(online) > 0 {
		fetchedAt := s.now()
		s.memory = online
		s.memoryAt = fetchedAt
		s.saveDiskCache(online, fetchedAt)
		return append([]Release(nil), online...), "online", fetchedAt.UTC().Format(time.RFC3339)
	}
	fallback := make([]Release, 0, len(knownWaybackVersions))
	for _, version := range knownWaybackVersions {
		fallback = append(fallback, Release{
			ID:          version.ID,
			Date:        version.Date,
			Name:        version.Date,
			Source:      s.info.Name,
			Attribution: s.info.Attribution,
		})
	}
	return fallback, "fallback", WaybackKnownVerifiedAt
}

// loadDiskCache 读取未过期的磁盘缓存。
//
// Args:
//
//	now: 当前时间。
//
// Returns:
//
//	(releases, fetchedAt, 是否可用)。
func (s *waybackSource) loadDiskCache(now time.Time) ([]Release, time.Time, bool) {
	data, err := os.ReadFile(s.cachePath)
	if err != nil {
		return nil, time.Time{}, false
	}
	var cache diskCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil, time.Time{}, false
	}
	if len(cache.Releases) == 0 {
		return nil, time.Time{}, false
	}
	fetchedAt, err := time.Parse(time.RFC3339, cache.FetchedAt)
	if err != nil {
		return nil, time.Time{}, false
	}
	if now.Sub(fetchedAt) >= WaybackCacheTTL {
		return nil, time.Time{}, false
	}
	releases := make([]Release, 0, len(cache.Releases))
	for _, item := range cache.Releases {
		releases = append(releases, Release{
			ID:          item.ID,
			Date:        item.Date,
			Name:        item.Name,
			Source:      item.Source,
			Attribution: item.Attribution,
		})
	}
	return releases, fetchedAt, true
}

// saveDiskCache 写入磁盘缓存。
//
// Args:
//
//	releases: release 列表。
//	fetchedAt: 获取时间。
func (s *waybackSource) saveDiskCache(releases []Release, fetchedAt time.Time) {
	cache := diskCache{FetchedAt: fetchedAt.UTC().Format(time.RFC3339)}
	for _, release := range releases {
		cache.Releases = append(cache.Releases, cachedRelease{
			ID:          release.ID,
			Date:        release.Date,
			Name:        release.Name,
			Source:      release.Source,
			Attribution: release.Attribution,
		})
	}
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return
	}
	directory := filepath.Dir(s.cachePath)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(s.cachePath, data, 0o644)
}

// fetchOnlineReleases 请求在线元数据。
//
// Args:
//
//	ctx: 请求上下文。
//
// Returns:
//
//	(release 列表, error)。
func (s *waybackSource) fetchOnlineReleases(ctx context.Context) ([]Release, error) {
	requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, s.metadataURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "TiffGetter/2.0")
	response, err := s.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wayback 元数据返回 HTTP %d", response.StatusCode)
	}
	var payload struct {
		Selection []struct {
			Name string `json:"Name"`
			M    string `json:"M"`
			ID   string `json:"ID"`
		} `json:"Selection"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return nil, err
	}
	releases := make([]Release, 0, len(payload.Selection))
	for _, item := range payload.Selection {
		if item.M == "" {
			continue
		}
		date := "1970-01-01"
		if match := waybackDatePattern.FindStringSubmatch(item.Name); match != nil {
			date = match[1]
		}
		releases = append(releases, Release{
			ID:          item.M,
			Date:        date,
			Name:        item.Name,
			Source:      s.info.Name,
			Attribution: s.info.Attribution,
		})
	}
	return releases, nil
}
