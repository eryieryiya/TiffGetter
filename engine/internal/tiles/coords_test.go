package tiles

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// TestLatLonToTileKnownPoint 校验东京塔在 zoom 17 的瓦片坐标与契约 A 一致。
func TestLatLonToTileKnownPoint(t *testing.T) {
	x, y := LatLonToTile(35.6586, 139.7454, 17)
	if x != 116415 || y != 51623 {
		t.Fatalf("瓦片坐标错误: (%d,%d)", x, y)
	}
}

// TestLatLonToTileBoundaries 覆盖原点与 zoom 边界。
func TestLatLonToTileBoundaries(t *testing.T) {
	cases := []struct {
		lat, lon float64
		zoom     int
		x, y     int
	}{
		{lat: 0, lon: 0, zoom: 0, x: 0, y: 0},
		{lat: 0, lon: 0, zoom: 1, x: 1, y: 1},
		{lat: 0, lon: 0, zoom: 2, x: 2, y: 2},
		{lat: 0, lon: -180, zoom: 1, x: 0, y: 1},
		{lat: 0, lon: 179.9, zoom: 1, x: 1, y: 1},
	}
	for _, testCase := range cases {
		x, y := LatLonToTile(testCase.lat, testCase.lon, testCase.zoom)
		if x != testCase.x || y != testCase.y {
			t.Fatalf("(%v,%v,%d) got (%d,%d) want (%d,%d)",
				testCase.lat, testCase.lon, testCase.zoom, x, y, testCase.x, testCase.y)
		}
	}
}

// TestTileToLonLatCorners 校验瓦片左上角经纬度。
func TestTileToLonLatCorners(t *testing.T) {
	merchantMax := math.Atan(math.Sinh(math.Pi)) * 180.0 / math.Pi
	lon, lat := TileToLonLat(0, 0, 0)
	if math.Abs(lon-(-180)) > 1e-9 || math.Abs(lat-merchantMax) > 1e-9 {
		t.Fatalf("zoom0 左上角错误: %v %v", lon, lat)
	}
	lon, lat = TileToLonLat(1, 1, 1)
	if math.Abs(lon) > 1e-9 || math.Abs(lat) > 1e-9 {
		t.Fatalf("zoom1 (1,1) 左上角错误: %v %v", lon, lat)
	}
}

// TestTileBoundsDegenerateSingleTile 校验单瓦片边界。
func TestTileBoundsDegenerateSingleTile(t *testing.T) {
	x, y, zoom := 200, 300, 9
	bounds := TileBoundsWGS84(x, x, y, y, zoom)
	lonNW, latNW := TileToLonLat(x, y, zoom)
	lonSE, latSE := TileToLonLat(x+1, y+1, zoom)
	if math.Abs(bounds.MinLon-lonNW) > 1e-12 || math.Abs(bounds.MaxLat-latNW) > 1e-12 {
		t.Fatalf("西北角不匹配: %+v", bounds)
	}
	if math.Abs(bounds.MaxLon-lonSE) > 1e-12 || math.Abs(bounds.MinLat-latSE) > 1e-12 {
		t.Fatalf("东南角不匹配: %+v", bounds)
	}
}

// TestGetTileCoordsRange 校验瓦片范围单调性与合法索引。
func TestGetTileCoordsRange(t *testing.T) {
	cases := []struct {
		lat, lon     float64
		zoom, buffer int
	}{
		{lat: 35.6586, lon: 139.7454, zoom: 17, buffer: 500},
		{lat: 35.6586, lon: 139.7454, zoom: 12, buffer: 2000},
		{lat: 0, lon: 0, zoom: 10, buffer: 1000},
		{lat: -33.8688, lon: 151.2093, zoom: 15, buffer: 800},
		{lat: 60, lon: -120, zoom: 8, buffer: 5000},
	}
	for _, testCase := range cases {
		xMin, xMax, yMin, yMax, err := GetTileCoords(testCase.lat, testCase.lon, testCase.zoom, testCase.buffer)
		if err != nil {
			t.Fatalf("计算失败: %v", err)
		}
		if xMin > xMax || yMin > yMax {
			t.Fatalf("范围非法: %d %d %d %d", xMin, xMax, yMin, yMax)
		}
		limit := 1<<uint(testCase.zoom) - 1
		if xMin < 0 || xMax > limit || yMin < 0 || yMax > limit {
			t.Fatalf("索引越界: %d %d %d %d limit=%d", xMin, xMax, yMin, yMax, limit)
		}
	}
}

// TestGetTileCoordsGrowsWithBuffer 校验 buffer 增大时范围只扩不缩。
func TestGetTileCoordsGrowsWithBuffer(t *testing.T) {
	ranges := make([][4]int, 0, 3)
	for _, buffer := range []int{100, 500, 2000} {
		xMin, xMax, yMin, yMax, err := GetTileCoords(35.6586, 139.7454, 17, buffer)
		if err != nil {
			t.Fatalf("计算失败: %v", err)
		}
		ranges = append(ranges, [4]int{xMin, xMax, yMin, yMax})
	}
	for index := 0; index+1 < len(ranges); index++ {
		smaller := ranges[index]
		larger := ranges[index+1]
		if larger[0] > smaller[0] || larger[1] < smaller[1] || larger[2] > smaller[2] || larger[3] < smaller[3] {
			t.Fatalf("范围未随 buffer 扩大: %v -> %v", smaller, larger)
		}
	}
}

// TestBufferRectSymmetry 校验裁剪矩形以中心对称且按 cos(lat) 修正。
func TestBufferRectSymmetry(t *testing.T) {
	lat, lon, buffer := 35.6586, 139.7454, 500
	bounds := BufferWGS84Rect(lat, lon, buffer)
	if math.Abs((bounds.MinLon+bounds.MaxLon)/2-lon) > 1e-12 {
		t.Fatalf("经度中心偏移: %+v", bounds)
	}
	if math.Abs((bounds.MinLat+bounds.MaxLat)/2-lat) > 1e-12 {
		t.Fatalf("纬度中心偏移: %+v", bounds)
	}
	expectedHalfLon := float64(buffer) / (111320.0 * math.Cos(math.Pi*lat/180.0))
	expectedHalfLat := float64(buffer) / 111320.0
	if math.Abs(bounds.MaxLon-lon-expectedHalfLon) > 1e-12 {
		t.Fatalf("经度半宽错误: %v", bounds.MaxLon-lon)
	}
	if math.Abs(bounds.MaxLat-lat-expectedHalfLat) > 1e-12 {
		t.Fatalf("纬度半宽错误: %v", bounds.MaxLat-lat)
	}
}

// TestGoldenAgainstContractA 校验 A 项目 fixture 中的已知瓦片坐标。
func TestGoldenAgainstContractA(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "golden.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 golden 失败: %v", err)
	}
	var golden struct {
		Lat        float64 `json:"lat"`
		Lon        float64 `json:"lon"`
		Zoom       int     `json:"zoom"`
		Buffer     int     `json:"buffer_radius_m"`
		TileX      int     `json:"tile_x"`
		TileY      int     `json:"tile_y"`
		CanvasMinW int     `json:"canvas_width_gt"`
		CanvasMinH int     `json:"canvas_height_gt"`
	}
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatalf("解析 golden 失败: %v", err)
	}
	x, y := LatLonToTile(golden.Lat, golden.Lon, golden.Zoom)
	if x != golden.TileX || y != golden.TileY {
		t.Fatalf("与 A fixture 瓦片坐标不一致: got (%d,%d) want (%d,%d)", x, y, golden.TileX, golden.TileY)
	}
	xMin, xMax, yMin, yMax, err := GetTileCoords(golden.Lat, golden.Lon, golden.Zoom, golden.Buffer)
	if err != nil {
		t.Fatalf("计算范围失败: %v", err)
	}
	if x < xMin || x > xMax || y < yMin || y > yMax {
		t.Fatalf("中心瓦片不在覆盖范围内: (%d,%d) [%d,%d]x[%d,%d]", x, y, xMin, xMax, yMin, yMax)
	}
	width := (xMax - xMin + 1) * 256
	height := (yMax - yMin + 1) * 256
	if width <= golden.CanvasMinW || height <= golden.CanvasMinH {
		t.Fatalf("画布尺寸异常: %dx%d", width, height)
	}
	if DHashDupThreshold != 6 || DHashTileThreshold != 4 || DHashSize != 16 {
		t.Fatalf("dHash 参数与 Python 不一致")
	}
}

// TestGetTileCoordsRejectsInvalidInput 校验几何入参错误。
func TestGetTileCoordsRejectsInvalidInput(t *testing.T) {
	if _, _, _, _, err := GetTileCoords(91, 0, 10, 500); err == nil {
		t.Fatalf("lat 越界应报错")
	}
	if _, _, _, _, err := GetTileCoords(0, 181, 10, 500); err == nil {
		t.Fatalf("lon 越界应报错")
	}
	if _, _, _, _, err := GetTileCoords(0, 0, 0, 500); err == nil {
		t.Fatalf("zoom 越界应报错")
	}
	if _, _, _, _, err := GetTileCoords(0, 0, 10, 5); err == nil {
		t.Fatalf("buffer 越界应报错")
	}
}
