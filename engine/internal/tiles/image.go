package tiles

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
)

// IncompleteTilesError 表示实际瓦片数量少于期望数量。
type IncompleteTilesError struct {
	Actual   int
	Expected int
}

// Error 返回不完整瓦片说明。
func (e *IncompleteTilesError) Error() string {
	return fmt.Sprintf("瓦片下载不完整：实际 %d/%d", e.Actual, e.Expected)
}

// DecodeImageFile 解码 PNG/JPEG 瓦片或影像文件。
//
// Args:
//
//	path: 文件路径。
//
// Returns:
//
//	解码后的图像。
func DecodeImageFile(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	img, _, err := image.Decode(file)
	return img, err
}

// StitchTiles 把临时目录中的 tile_x_y_z.png 拼接为 PNG。
//
// Args:
//
//	tempDir: 瓦片目录。
//	expectedTileCount: 期望瓦片数量。
//	savePath: 输出 PNG 路径。
//
// Returns:
//
//	(ok, actualCount, error)；瓦片缺失时返回 *IncompleteTilesError。
func StitchTiles(tempDir string, expectedTileCount int, savePath string) (bool, int, error) {
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		return false, 0, err
	}
	type tileInfo struct {
		x    int
		y    int
		path string
	}
	tiles := make([]tileInfo, 0)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, "tile_") || !strings.HasSuffix(name, ".png") {
			continue
		}
		parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(name, "tile_"), ".png"), "_")
		if len(parts) != 3 {
			continue
		}
		x, errX := strconv.Atoi(parts[0])
		y, errY := strconv.Atoi(parts[1])
		if errX != nil || errY != nil {
			continue
		}
		tiles = append(tiles, tileInfo{x: x, y: y, path: filepath.Join(tempDir, name)})
	}
	if len(tiles) == 0 {
		return false, 0, nil
	}
	minX, maxX := tiles[0].x, tiles[0].x
	minY, maxY := tiles[0].y, tiles[0].y
	for _, tile := range tiles[1:] {
		if tile.x < minX {
			minX = tile.x
		}
		if tile.x > maxX {
			maxX = tile.x
		}
		if tile.y < minY {
			minY = tile.y
		}
		if tile.y > maxY {
			maxY = tile.y
		}
	}
	actualCount := len(tiles)
	if actualCount < expectedTileCount {
		return false, actualCount, &IncompleteTilesError{Actual: actualCount, Expected: expectedTileCount}
	}
	first, err := DecodeImageFile(tiles[0].path)
	if err != nil {
		return false, 0, err
	}
	bounds := first.Bounds()
	tileWidth := bounds.Dx()
	tileHeight := bounds.Dy()
	canvasWidth := (maxX - minX + 1) * tileWidth
	canvasHeight := (maxY - minY + 1) * tileHeight
	canvas := image.NewNRGBA(image.Rect(0, 0, canvasWidth, canvasHeight))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{R: 0, G: 0, B: 0, A: 255}}, image.Point{}, draw.Src)
	for _, tile := range tiles {
		img, err := DecodeImageFile(tile.path)
		if err != nil {
			return false, 0, err
		}
		offsetX := (tile.x - minX) * tileWidth
		offsetY := (tile.y - minY) * tileHeight
		target := image.Rect(offsetX, offsetY, offsetX+tileWidth, offsetY+tileHeight)
		draw.Draw(canvas, target, img, img.Bounds().Min, draw.Src)
	}
	return true, actualCount, savePNG(savePath, canvas)
}

// savePNG 把图像编码为 PNG 文件。
//
// Args:
//
//	path: 输出路径。
//	img: 图像。
//
// Returns:
//
//	写入错误。
func savePNG(path string, img image.Image) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return png.Encode(file, img)
}

// CropPNGToWGS84Rect 按 WGS84 裁剪矩形裁剪 PNG 并原地覆盖写回。
//
// Args:
//
//	pngPath: 待裁剪的 PNG。
//	canvasBounds: 该 PNG 对应的 WGS84 边界。
//	clipRect: 目标裁剪矩形。
//
// Returns:
//
//	(newBounds, pixelBox, didCrop, error)。
func CropPNGToWGS84Rect(pngPath string, canvasBounds contract.Bounds, clipRect contract.Bounds) (contract.Bounds, PixelBox, bool, error) {
	intersectMinLon := math.Max(canvasBounds.MinLon, clipRect.MinLon)
	intersectMaxLon := math.Min(canvasBounds.MaxLon, clipRect.MaxLon)
	intersectMinLat := math.Max(canvasBounds.MinLat, clipRect.MinLat)
	intersectMaxLat := math.Min(canvasBounds.MaxLat, clipRect.MaxLat)
	if intersectMaxLon <= intersectMinLon || intersectMinLat >= intersectMaxLat {
		return contract.Bounds{}, PixelBox{}, false, fmt.Errorf(
			"裁剪矩形与画布无交集：clip=%v, canvas=%v", clipRect, canvasBounds,
		)
	}
	img, err := DecodeImageFile(pngPath)
	if err != nil {
		return contract.Bounds{}, PixelBox{}, false, err
	}
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	lonPerPx := (canvasBounds.MaxLon - canvasBounds.MinLon) / float64(width)
	latPerPx := (canvasBounds.MaxLat - canvasBounds.MinLat) / float64(height)
	pxLeftF := (intersectMinLon - canvasBounds.MinLon) / lonPerPx
	pxRightF := (intersectMaxLon - canvasBounds.MinLon) / lonPerPx
	pxTopF := (canvasBounds.MaxLat - intersectMaxLat) / latPerPx
	pxBottomF := (canvasBounds.MaxLat - intersectMinLat) / latPerPx
	noCropEast := math.Abs(pxLeftF) < 0.95 && math.Abs(float64(width)-pxRightF) < 0.95
	noCropNorth := math.Abs(pxTopF) < 0.95 && math.Abs(float64(height)-pxBottomF) < 0.95
	if noCropEast && noCropNorth {
		return canvasBounds, PixelBox{Left: 0, Top: 0, Right: width, Bottom: height}, false, nil
	}
	pxLeft := maxInt(0, int(math.Floor(pxLeftF)))
	pxTop := maxInt(0, int(math.Floor(pxTopF)))
	pxRight := minInt(width, int(math.Ceil(pxRightF)))
	pxBottom := minInt(height, int(math.Ceil(pxBottomF)))
	pxRight = maxInt(pxRight, pxLeft+1)
	pxBottom = maxInt(pxBottom, pxTop+1)
	sourceRect := image.Rect(bounds.Min.X+pxLeft, bounds.Min.Y+pxTop, bounds.Min.X+pxRight, bounds.Min.Y+pxBottom)
	cropped := image.NewNRGBA(image.Rect(0, 0, pxRight-pxLeft, pxBottom-pxTop))
	draw.Draw(cropped, cropped.Bounds(), img, sourceRect.Min, draw.Src)
	if err := savePNG(pngPath, cropped); err != nil {
		return contract.Bounds{}, PixelBox{}, false, err
	}
	newBounds := contract.Bounds{
		MinLon: canvasBounds.MinLon + float64(pxLeft)*lonPerPx,
		MaxLon: canvasBounds.MinLon + float64(pxRight)*lonPerPx,
		MaxLat: canvasBounds.MaxLat - float64(pxTop)*latPerPx,
		MinLat: canvasBounds.MaxLat - float64(pxBottom)*latPerPx,
	}
	return newBounds, PixelBox{Left: pxLeft, Top: pxTop, Right: pxRight, Bottom: pxBottom}, true, nil
}

// ImageSize 返回 PNG/JPEG 文件的像素尺寸。
//
// Args:
//
//	path: 文件路径。
//
// Returns:
//
//	(width, height, error)。
func ImageSize(path string) (int, int, error) {
	img, err := DecodeImageFile(path)
	if err != nil {
		return 0, 0, err
	}
	bounds := img.Bounds()
	return bounds.Dx(), bounds.Dy(), nil
}
