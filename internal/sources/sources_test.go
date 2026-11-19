package sources

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
)

// tileBytes 返回满足最小长度要求且带 PNG 文件头的瓦片内容。
//
// Returns:
//
//	字节内容。
func tileBytes() []byte {
	header := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	return append(header, bytes.Repeat([]byte{0x00}, 152)...)
}

// imageHandler 返回图片响应。
//
// Args:
//
//	writer: 响应。
//	request: 请求。
func imageHandler(writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("Content-Type", "image/png")
	writer.Write(tileBytes())
}

// TestRegistry 校验五个数据源能力描述。
func TestRegistry(t *testing.T) {
	infos := Registry()
	if len(infos) != 5 {
		t.Fatalf("数据源数量错误: %d", len(infos))
	}
	names := make([]string, 0, len(infos))
	for _, info := range infos {
		names = append(names, info.Name)
		if info.DisplayName == "" || info.Attribution == "" {
			t.Fatalf("数据源描述不完整: %+v", info)
		}
		if info.MinZoom < 1 || info.MaxZoom > 22 || info.MinZoom > info.MaxZoom {
			t.Fatalf("zoom 范围非法: %+v", info)
		}
		if info.MaxConcurrency < 1 {
			t.Fatalf("并发上限非法: %+v", info)
		}
	}
	expected := []string{"wayback", "esri", "google", "bing", "osm"}
	if strings.Join(names, ",") != strings.Join(expected, ",") {
		t.Fatalf("数据源顺序错误: %v", names)
	}
	wayback, ok := Info("wayback")
	if !ok || !wayback.SupportsHistory || wayback.VerifyTLS {
		t.Fatalf("wayback 能力描述错误: %+v", wayback)
	}
	google, ok := Info("google")
	if !ok || !google.Experimental || google.UsageNote == "" {
		t.Fatalf("google 能力描述错误: %+v", google)
	}
	osm, ok := Info("osm")
	if !ok || osm.UsageNote == "" || osm.MaxConcurrency != 2 {
		t.Fatalf("osm 能力描述错误: %+v", osm)
	}
	if _, ok := Info("unknown"); ok {
		t.Fatalf("未知数据源不应存在")
	}
}

// TestNewUnknownSource 校验未知数据源构造错误。
func TestNewUnknownSource(t *testing.T) {
	if _, err := New("unknown", Options{}); err == nil {
		t.Fatalf("未知数据源应报错")
	}
}

// TestWaybackOnlineAndCache 校验在线获取、内存缓存与磁盘缓存。
func TestWaybackOnlineAndCache(t *testing.T) {
	metadata, err := os.ReadFile(filepath.Join("..", "..", "testdata", "wayback_releases.json"))
	if err != nil {
		t.Fatalf("读取 fixture 失败: %v", err)
	}
	var count int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		atomic.AddInt32(&count, 1)
		writer.Header().Set("Content-Type", "application/json")
		writer.Write(metadata)
	}))
	defer server.Close()
	cachePath := filepath.Join(t.TempDir(), "wayback.json")
	options := Options{
		HTTPClient:  server.Client(),
		MetadataURL: server.URL,
		CachePath:   cachePath,
	}
	source, err := New("wayback", options)
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	releases, err := source.AvailableReleases(context.Background(), 35.0, 139.0, 17)
	if err != nil {
		t.Fatalf("获取 release 失败: %v", err)
	}
	if len(releases) != 3 {
		t.Fatalf("release 数量错误: %d", len(releases))
	}
	if releases[0].Date != "2023-02-23" || releases[2].Date != "2024-08-15" {
		t.Fatalf("release 未按日期升序: %+v", releases)
	}
	if releases[0].MetadataSource != "online" || releases[0].MetadataFetchedAt == "" {
		t.Fatalf("metadata_source 错误: %+v", releases[0])
	}
	if releases[0].ID != "296" {
		t.Fatalf("release id 错误: %s", releases[0].ID)
	}
	second, err := source.AvailableReleases(context.Background(), 35.0, 139.0, 17)
	if err != nil {
		t.Fatalf("二次获取失败: %v", err)
	}
	if second[0].MetadataSource != "cache" {
		t.Fatalf("内存缓存未生效: %+v", second[0])
	}
	if atomic.LoadInt32(&count) != 1 {
		t.Fatalf("内存缓存应避免重复请求: %d", count)
	}
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("磁盘缓存未写入: %v", err)
	}
	reloaded, err := New("wayback", options)
	if err != nil {
		t.Fatalf("重新构造失败: %v", err)
	}
	third, err := reloaded.AvailableReleases(context.Background(), 35.0, 139.0, 17)
	if err != nil {
		t.Fatalf("磁盘缓存获取失败: %v", err)
	}
	if third[0].MetadataSource != "cache" {
		t.Fatalf("磁盘缓存未生效: %+v", third[0])
	}
	if atomic.LoadInt32(&count) != 1 {
		t.Fatalf("磁盘缓存应避免请求: %d", count)
	}
}

// TestWaybackFallback 校验在线失败时使用内置回退列表。
func TestWaybackFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusInternalServerError)
	}))
	url := server.URL
	server.Close()
	source, err := New("wayback", Options{
		MetadataURL: url,
		CachePath:   filepath.Join(t.TempDir(), "missing.json"),
	})
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	releases, err := source.AvailableReleases(context.Background(), 0, 0, 10)
	if err != nil {
		t.Fatalf("回退失败: %v", err)
	}
	if len(releases) != len(knownWaybackVersions) {
		t.Fatalf("回退数量错误: %d", len(releases))
	}
	if releases[0].MetadataSource != "fallback" || releases[0].MetadataFetchedAt != WaybackKnownVerifiedAt {
		t.Fatalf("回退元数据错误: %+v", releases[0])
	}
}

// TestWaybackTileFallback 校验主模板 403 时切换备用模板。
func TestWaybackTileFallback(t *testing.T) {
	var fallbackHit int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, "/primary") {
			writer.WriteHeader(http.StatusForbidden)
			return
		}
		atomic.AddInt32(&fallbackHit, 1)
		imageHandler(writer, request)
	}))
	defer server.Close()
	source, err := New("wayback", Options{
		HTTPClient:  server.Client(),
		MetadataURL: server.URL,
		TileURL:     server.URL + "/primary/{wayback_id}/{z}/{y}/{x}",
		FallbackURL: server.URL + "/fallback/{wayback_id}/{z}/{y}/{x}",
		CachePath:   filepath.Join(t.TempDir(), "cache.json"),
	})
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	result := source.FetchTile(context.Background(), 17, 116415, 51623, Release{ID: "32553", Date: "2024-08-15"})
	if !result.OK {
		t.Fatalf("备用模板应成功: %+v", result)
	}
	if atomic.LoadInt32(&fallbackHit) != 1 {
		t.Fatalf("备用模板命中次数错误: %d", fallbackHit)
	}
}

// TestWaybackTileMissingID 校验 release 缺少 id。
func TestWaybackTileMissingID(t *testing.T) {
	source, err := New("wayback", Options{})
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	result := source.FetchTile(context.Background(), 17, 1, 2, Release{Date: "2024-08-15"})
	if result.OK || result.Kind != contract.FailureInternal {
		t.Fatalf("缺少 id 应失败: %+v", result)
	}
}

// TestWaybackZoomOutOfRange 校验 wayback zoom 范围。
func TestWaybackZoomOutOfRange(t *testing.T) {
	source, err := New("wayback", Options{})
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	if _, err := source.AvailableReleases(context.Background(), 0, 0, 21); err == nil {
		t.Fatalf("zoom 21 应报错")
	}
}

// TestEsriTileURL 校验 ESRI URL 模板与 current release。
func TestEsriTileURL(t *testing.T) {
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		path = request.URL.Path
		imageHandler(writer, request)
	}))
	defer server.Close()
	source, err := New("esri", Options{HTTPClient: server.Client(), TileURL: server.URL + "/{z}/{y}/{x}"})
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	releases, err := source.AvailableReleases(context.Background(), 0, 0, 5)
	if err != nil {
		t.Fatalf("获取 release 失败: %v", err)
	}
	if len(releases) != 1 || releases[0].Date != "current" {
		t.Fatalf("esri release 错误: %+v", releases)
	}
	result := source.FetchTile(context.Background(), 5, 12, 7, releases[0])
	if !result.OK {
		t.Fatalf("瓦片下载失败: %+v", result)
	}
	if path != "/5/7/12" {
		t.Fatalf("URL 模板错误: %s", path)
	}
	if _, err := source.AvailableReleases(context.Background(), 0, 0, 19); err == nil {
		t.Fatalf("esri zoom 19 应报错")
	}
}

// TestBingQuadkey 校验 Bing quadkey 地址。
func TestBingQuadkey(t *testing.T) {
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		path = request.URL.Path
		imageHandler(writer, request)
	}))
	defer server.Close()
	source, err := New("bing", Options{HTTPClient: server.Client(), TileURL: server.URL + "/{quadkey}"})
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	releases, err := source.AvailableReleases(context.Background(), 0, 0, 1)
	if err != nil {
		t.Fatalf("获取 release 失败: %v", err)
	}
	result := source.FetchTile(context.Background(), 1, 1, 1, releases[0])
	if !result.OK {
		t.Fatalf("瓦片下载失败: %+v", result)
	}
	if path != "/3" {
		t.Fatalf("quadkey 错误: %s", path)
	}
}

// TestOSMHeaders 校验 OSM UA 与 Accept。
func TestOSMHeaders(t *testing.T) {
	var userAgent string
	var accept string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		userAgent = request.Header.Get("User-Agent")
		accept = request.Header.Get("Accept")
		imageHandler(writer, request)
	}))
	defer server.Close()
	source, err := New("osm", Options{HTTPClient: server.Client(), TileURL: server.URL + "/{z}/{x}/{y}.png"})
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	releases, err := source.AvailableReleases(context.Background(), 0, 0, 10)
	if err != nil {
		t.Fatalf("获取 release 失败: %v", err)
	}
	if !source.FetchTile(context.Background(), 10, 1, 2, releases[0]).OK {
		t.Fatalf("瓦片下载失败")
	}
	if !strings.Contains(userAgent, "TiffGetter") {
		t.Fatalf("UA 错误: %s", userAgent)
	}
	if !strings.Contains(accept, "image/") {
		t.Fatalf("Accept 错误: %s", accept)
	}
}

// TestGoogleWithoutSidecar 校验 sidecar 缺失时明确报错。
func TestGoogleWithoutSidecar(t *testing.T) {
	source, err := New("google", Options{})
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	_, err = source.AvailableReleases(context.Background(), 0, 0, 17)
	if err == nil {
		t.Fatalf("无 sidecar 应报错")
	}
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.Kind != contract.FailureInterfaceChanged {
		t.Fatalf("错误分类错误: %v", err)
	}
	result := source.FetchTile(context.Background(), 17, 1, 2, Release{})
	if result.Kind != contract.FailureInterfaceChanged {
		t.Fatalf("google FetchTile 应返回 interface_changed")
	}
}

// TestCoordValidation 校验坐标校验。
func TestCoordValidation(t *testing.T) {
	if err := validateCoordinate(91, 0, 10, 1, 20); err == nil {
		t.Fatalf("lat 越界应报错")
	}
	if err := validateCoordinate(0, 181, 10, 1, 20); err == nil {
		t.Fatalf("lon 越界应报错")
	}
	if err := validateCoordinate(0, 0, 0, 1, 20); err == nil {
		t.Fatalf("zoom 越界应报错")
	}
	if err := validateCoordinate(0, 0, 10, 1, 20); err != nil {
		t.Fatalf("合法坐标不应报错: %v", err)
	}
}

// TestQuadkey 校验 quadkey 生成。
func TestQuadkey(t *testing.T) {
	cases := []struct {
		x, y, z int
		key     string
	}{
		{x: 0, y: 0, z: 1, key: "0"},
		{x: 1, y: 0, z: 1, key: "1"},
		{x: 0, y: 1, z: 1, key: "2"},
		{x: 1, y: 1, z: 1, key: "3"},
		{x: 3, y: 5, z: 3, key: "213"},
	}
	for _, testCase := range cases {
		key := quadkey(testCase.x, testCase.y, testCase.z)
		if key != testCase.key {
			t.Fatalf("(%d,%d,%d) got %s want %s", testCase.x, testCase.y, testCase.z, key, testCase.key)
		}
	}
}

// TestFormatTileURL 校验占位符替换。
func TestFormatTileURL(t *testing.T) {
	url := formatTileURL("https://example.com/{wayback_id}/{z}/{y}/{x}", 17, 116415, 51623, Release{ID: "32553"})
	expected := "https://example.com/32553/17/51623/116415"
	if url != expected {
		t.Fatalf("URL 错误: %s", url)
	}
	if !templateContains("a{quadkey}b", "{quadkey}") {
		t.Fatalf("占位符检测失败")
	}
	if replaceQuadkey("a{quadkey}b", "3") != "a3b" {
		t.Fatalf("quadkey 替换失败")
	}
}
