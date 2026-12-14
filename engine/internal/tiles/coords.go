// Package tiles 提供瓦片坐标、下载、拼接、裁剪与 dHash 几何/影像工具。
package tiles

import (
	"fmt"
	"math"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
)

// LatLonToTile 返回覆盖 (lat, lon) 的 Web Mercator 瓦片坐标。
//
// Args:
//
//	lat: 纬度，度。
//	lon: 经度，度。
//	zoom: 缩放级别。
//
// Returns:
//
//	(x, y) 瓦片坐标。
func LatLonToTile(lat float64, lon float64, zoom int) (int, int) {
	latRad := math.Pi * lat / 180.0
	n := math.Pow(2.0, float64(zoom))
	xtile := int((lon + 180.0) / 360.0 * n)
	ytile := int((1.0 - math.Log(math.Tan(latRad)+1.0/math.Cos(latRad))/math.Pi) / 2.0 * n)
	return xtile, ytile
}

// TileToLonLat 返回瓦片 (x, y) 左上角的 WGS84 经纬度。
//
// Args:
//
//	x: 瓦片列号。
//	y: 瓦片行号。
//	zoom: 缩放级别。
//
// Returns:
//
//	(lon, lat)，度。
func TileToLonLat(x int, y int, zoom int) (float64, float64) {
	n := math.Pow(2.0, float64(zoom))
	lon := float64(x)/n*360.0 - 180.0
	latRad := math.Atan(math.Sinh(math.Pi * (1.0 - 2.0*float64(y)/n)))
	lat := latRad * 180.0 / math.Pi
	return lon, lat
}

// CenterTile 返回覆盖 (lat, lon, zoom) 的瓦片坐标，并限制在合法范围内。
//
// Args:
//
//	lat: 纬度，度。
//	lon: 经度，度。
//	zoom: 缩放级别。
//
// Returns:
//
//	(x, y) 瓦片坐标。
func CenterTile(lat float64, lon float64, zoom int) (int, int) {
	latRad := math.Pi * lat / 180.0
	n := math.Pow(2.0, float64(zoom))
	x := int((lon + 180.0) / 360.0 * n)
	y := int((1.0 - math.Asinh(math.Tan(latRad))/math.Pi) / 2.0 * n)
	maxIndex := int(n) - 1
	if x < 0 {
		x = 0
	}
	if x > maxIndex {
		x = maxIndex
	}
	if y < 0 {
		y = 0
	}
	if y > maxIndex {
		y = maxIndex
	}
	return x, y
}

// TileBoundsWGS84 基于瓦片四角计算覆盖范围的 WGS84 边界。
//
// Args:
//
//	xMin, xMax: 列号范围（含）。
//	yMin, yMax: 行号范围（含）。
//	zoom: 缩放级别。
//
// Returns:
//
//	WGS84 边界。
func TileBoundsWGS84(xMin int, xMax int, yMin int, yMax int, zoom int) contract.Bounds {
	lonNW, latNW := TileToLonLat(xMin, yMin, zoom)
	lonSE, latSE := TileToLonLat(xMax+1, yMax+1, zoom)
	return contract.Bounds{
		MinLon: lonNW,
		MinLat: latSE,
		MaxLon: lonSE,
		MaxLat: latNW,
	}
}

// BufferWGS84Rect 返回 (lat, lon) ± buffer 米 的 WGS84 裁剪矩形。
//
// Args:
//
//	lat: 中心纬度，度。
//	lon: 中心经度，度。
//	bufferSize: 中心到边缘的半径，米。
//
// Returns:
//
//	WGS84 边界。
func BufferWGS84Rect(lat float64, lon float64, bufferSize int) contract.Bounds {
	cosLat := math.Cos(math.Pi * lat / 180.0)
	if cosLat < 1e-6 {
		cosLat = 1e-6
	}
	halfLon := float64(bufferSize) / (111320.0 * cosLat)
	halfLat := float64(bufferSize) / 111320.0
	return contract.Bounds{
		MinLon: lon - halfLon,
		MinLat: lat - halfLat,
		MaxLon: lon + halfLon,
		MaxLat: lat + halfLat,
	}
}

// GetTileCoords 计算覆盖 (lat, lon) ± buffer 米 范围所需的瓦片坐标范围。
//
// Returns:
//
//	(xMin, xMax, yMin, yMax, error)，范围含两端。
func GetTileCoords(lat float64, lon float64, zoom int, bufferSize int) (int, int, int, int, error) {
	if lat < -90.0 || lat > 90.0 {
		return 0, 0, 0, 0, fmt.Errorf("lat 越界 %v，必须 ∈ [-90, 90]", lat)
	}
	if lon < -180.0 || lon > 180.0 {
		return 0, 0, 0, 0, fmt.Errorf("lon 越界 %v，必须 ∈ [-180, 180]", lon)
	}
	if zoom < 1 || zoom > 22 {
		return 0, 0, 0, 0, fmt.Errorf("zoom 越界 %d，必须为 1..22 的整数", zoom)
	}
	if bufferSize < 10 || bufferSize > 200000 {
		return 0, 0, 0, 0, fmt.Errorf("buffer_size 越界 %d，必须为 10..200000 的整数（米）", bufferSize)
	}
	cosLat := math.Cos(math.Pi * lat / 180.0)
	if cosLat < 1e-6 {
		cosLat = 1e-6
	}
	halfLonDeg := float64(bufferSize) / (111320.0 * cosLat)
	halfLatDeg := float64(bufferSize) / 111320.0
	if halfLatDeg > 5.0 {
		return 0, 0, 0, 0, fmt.Errorf(
			"buffer_size 换算异常：half_lat_deg=%.4f° 过大，请确认 buffer_size 的单位是否为米",
			halfLatDeg,
		)
	}
	sxTile, syTile := LatLonToTile(lat-halfLatDeg, lon-halfLonDeg, zoom)
	nxTile, nyTile := LatLonToTile(lat+halfLatDeg, lon+halfLonDeg, zoom)
	xMin := minInt(sxTile, nxTile)
	xMax := maxInt(sxTile, nxTile)
	yMin := minInt(syTile, nyTile)
	yMax := maxInt(syTile, nyTile)
	return xMin, xMax, yMin, yMax, nil
}

// minInt 返回两个整数中的较小值。
func minInt(a int, b int) int {
	if a < b {
		return a
	}
	return b
}

// maxInt 返回两个整数中的较大值。
func maxInt(a int, b int) int {
	if a > b {
		return a
	}
	return b
}

// PixelBox 表示裁剪后的像素框 (left, top, right, bottom)。
type PixelBox struct {
	Left   int
	Top    int
	Right  int
	Bottom int
}
