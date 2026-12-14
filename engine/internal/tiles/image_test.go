package tiles

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
)

// TestStitchTiles 校验 2×2 拼接位置。
func TestStitchTiles(t *testing.T) {
	dir := t.TempDir()
	writeSolidPNG(t, filepath.Join(dir, "tile_0_0_17.png"), 10, 10, color.RGBA{R: 255, A: 255})
	writeSolidPNG(t, filepath.Join(dir, "tile_1_0_17.png"), 10, 10, color.RGBA{G: 255, A: 255})
	writeSolidPNG(t, filepath.Join(dir, "tile_0_1_17.png"), 10, 10, color.RGBA{B: 255, A: 255})
	writeSolidPNG(t, filepath.Join(dir, "tile_1_1_17.png"), 10, 10, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	output := filepath.Join(dir, "stitched.png")
	ok, actual, err := StitchTiles(dir, 4, output)
	if err != nil {
		t.Fatalf("拼接失败: %v", err)
	}
	if !ok || actual != 4 {
		t.Fatalf("拼接结果异常: ok=%v actual=%d", ok, actual)
	}
	img, err := DecodeImageFile(output)
	if err != nil {
		t.Fatalf("解码拼接结果失败: %v", err)
	}
	if img.Bounds().Dx() != 20 || img.Bounds().Dy() != 20 {
		t.Fatalf("画布尺寸错误: %v", img.Bounds())
	}
	red, green, blue, white := img.At(5, 5), img.At(15, 5), img.At(5, 15), img.At(15, 15)
	if r, g, b, _ := red.RGBA(); r != 65535 || g != 0 || b != 0 {
		t.Fatalf("左上瓦片颜色错误")
	}
	if r, g, b, _ := green.RGBA(); r != 0 || g != 65535 || b != 0 {
		t.Fatalf("右上瓦片颜色错误")
	}
	if r, g, b, _ := blue.RGBA(); r != 0 || g != 0 || b != 65535 {
		t.Fatalf("左下瓦片颜色错误")
	}
	if r, g, b, _ := white.RGBA(); r != 65535 || g != 65535 || b != 65535 {
		t.Fatalf("右下瓦片颜色错误")
	}
}

// TestStitchTilesIncomplete 校验缺瓦片时返回 IncompleteTilesError。
func TestStitchTilesIncomplete(t *testing.T) {
	dir := t.TempDir()
	writeSolidPNG(t, filepath.Join(dir, "tile_0_0_17.png"), 8, 8, color.RGBA{R: 255, A: 255})
	writeSolidPNG(t, filepath.Join(dir, "tile_1_0_17.png"), 8, 8, color.RGBA{G: 255, A: 255})
	ok, actual, err := StitchTiles(dir, 4, filepath.Join(dir, "out.png"))
	if ok || actual != 2 || err == nil {
		t.Fatalf("应判定不完整: ok=%v actual=%d err=%v", ok, actual, err)
	}
	if _, isIncomplete := err.(*IncompleteTilesError); !isIncomplete {
		t.Fatalf("错误类型应为 IncompleteTilesError: %T", err)
	}
}

// TestStitchTilesEmpty 校验空目录返回 false。
func TestStitchTilesEmpty(t *testing.T) {
	ok, actual, err := StitchTiles(t.TempDir(), 1, filepath.Join(t.TempDir(), "out.png"))
	if ok || actual != 0 || err != nil {
		t.Fatalf("空目录处理异常: ok=%v actual=%d err=%v", ok, actual, err)
	}
}

// TestCropPNGToWGS84Rect 校验裁剪像素框与新边界。
func TestCropPNGToWGS84Rect(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "canvas.png")
	writeSolidPNG(t, path, 100, 100, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	canvas := contract.Bounds{MinLon: 0, MinLat: 0, MaxLon: 2, MaxLat: 1}
	clip := contract.Bounds{MinLon: 0.5, MinLat: 0.25, MaxLon: 1.5, MaxLat: 0.75}
	bounds, box, didCrop, err := CropPNGToWGS84Rect(path, canvas, clip)
	if err != nil {
		t.Fatalf("裁剪失败: %v", err)
	}
	if !didCrop {
		t.Fatalf("应执行裁剪")
	}
	if box.Left != 25 || box.Top != 25 || box.Right != 75 || box.Bottom != 75 {
		t.Fatalf("像素框错误: %+v", box)
	}
	width, height, err := ImageSize(path)
	if err != nil {
		t.Fatalf("读取尺寸失败: %v", err)
	}
	if width != 50 || height != 50 {
		t.Fatalf("裁剪尺寸错误: %dx%d", width, height)
	}
	if !almostEqual(bounds.MinLon, 0.5) || !almostEqual(bounds.MaxLon, 1.5) ||
		!almostEqual(bounds.MinLat, 0.25) || !almostEqual(bounds.MaxLat, 0.75) {
		t.Fatalf("新边界错误: %+v", bounds)
	}
}

// TestCropPNGNoCropWhenNearlyFull 校验接近整幅时不裁剪。
func TestCropPNGNoCropWhenNearlyFull(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "canvas.png")
	writeSolidPNG(t, path, 100, 100, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	canvas := contract.Bounds{MinLon: 0, MinLat: 0, MaxLon: 2, MaxLat: 1}
	clip := contract.Bounds{MinLon: 0.00001, MinLat: 0.00001, MaxLon: 1.99999, MaxLat: 0.99999}
	bounds, _, didCrop, err := CropPNGToWGS84Rect(path, canvas, clip)
	if err != nil {
		t.Fatalf("裁剪失败: %v", err)
	}
	if didCrop {
		t.Fatalf("接近整幅时不应裁剪")
	}
	if bounds != canvas {
		t.Fatalf("边界应保持不变: %+v", bounds)
	}
	width, height, _ := ImageSize(path)
	if width != 100 || height != 100 {
		t.Fatalf("不应改变尺寸: %dx%d", width, height)
	}
}

// TestCropPNGWithoutIntersection 校验无交集时返回错误。
func TestCropPNGWithoutIntersection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "canvas.png")
	writeSolidPNG(t, path, 20, 20, color.RGBA{R: 10, A: 255})
	canvas := contract.Bounds{MinLon: 0, MinLat: 0, MaxLon: 1, MaxLat: 1}
	clip := contract.Bounds{MinLon: 2, MinLat: 2, MaxLon: 3, MaxLat: 3}
	if _, _, _, err := CropPNGToWGS84Rect(path, canvas, clip); err == nil {
		t.Fatalf("无交集应报错")
	}
}

// TestDHashSolidImage 校验纯色图 dHash 为全零。
func TestDHashSolidImage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "solid.png")
	writeSolidPNG(t, path, 64, 64, color.RGBA{R: 100, G: 150, B: 200, A: 255})
	dhash, err := DHashFromPath(path, DHashSize)
	if err != nil {
		t.Fatalf("计算 dHash 失败: %v", err)
	}
	if dhash != (DHash{}) {
		t.Fatalf("纯色 dHash 应为 0: %v", dhash)
	}
	if Hamming(dhash, DHash{}) != 0 {
		t.Fatalf("汉明距应为 0")
	}
}

// TestDHashGradientDistance 校验反向渐变的汉明距大于阈值。
func TestDHashGradientDistance(t *testing.T) {
	dir := t.TempDir()
	forward := filepath.Join(dir, "forward.png")
	reverse := filepath.Join(dir, "reverse.png")
	writeGradientPNG(t, forward, 256, 256, false)
	writeGradientPNG(t, reverse, 256, 256, true)
	first, err := DHashFromPath(forward, DHashSize)
	if err != nil {
		t.Fatalf("计算正向 dHash 失败: %v", err)
	}
	second, err := DHashFromPath(reverse, DHashSize)
	if err != nil {
		t.Fatalf("计算反向 dHash 失败: %v", err)
	}
	distance := Hamming(first, second)
	if distance <= DHashDupThreshold {
		t.Fatalf("反向渐变应视为不同: %d", distance)
	}
}

// TestDHashSolidVsDecreasingGradient 校验纯色与递减渐变图 dHash 距离远大于阈值。
func TestDHashSolidVsDecreasingGradient(t *testing.T) {
	dir := t.TempDir()
	solidPath := filepath.Join(dir, "solid.png")
	gradientPath := filepath.Join(dir, "gradient.png")
	writeSolidPNG(t, solidPath, 256, 256, color.RGBA{R: 120, G: 130, B: 140, A: 255})
	writeGradientPNG(t, gradientPath, 256, 256, true)
	solid, err := DHashFromPath(solidPath, DHashSize)
	if err != nil {
		t.Fatalf("计算纯色 dHash 失败: %v", err)
	}
	gradient, err := DHashFromPath(gradientPath, DHashSize)
	if err != nil {
		t.Fatalf("计算渐变 dHash 失败: %v", err)
	}
	gradientImage, err := DecodeImageFile(gradientPath)
	if err != nil {
		t.Fatalf("解码渐变失败: %v", err)
	}
	if directHash := DHashImage(gradientImage, DHashSize); directHash != gradient {
		t.Fatalf("文件与内存 dHash 不一致: direct=%x file=%x", directHash, gradient)
	}
	if distance := Hamming(solid, gradient); distance <= DHashDupThreshold {
		t.Fatalf("渐变与纯色应可区分: %d solid=%x gradient=%x", distance, solid, gradient)
	}
}

// TestFileMD5 校验字节级 MD5 与内容相关。
func TestFileMD5(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "a.png")
	second := filepath.Join(dir, "b.png")
	writeSolidPNG(t, first, 10, 10, color.RGBA{R: 255, A: 255})
	writeSolidPNG(t, second, 10, 10, color.RGBA{G: 255, A: 255})
	firstHash, err := FileMD5(first)
	if err != nil {
		t.Fatalf("计算 MD5 失败: %v", err)
	}
	secondHash, err := FileMD5(second)
	if err != nil {
		t.Fatalf("计算 MD5 失败: %v", err)
	}
	if len(firstHash) != 32 || firstHash == secondHash {
		t.Fatalf("MD5 异常: %s %s", firstHash, secondHash)
	}
}

// TestImageSize 校验尺寸读取。
func TestImageSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "size.png")
	writeSolidPNG(t, path, 33, 17, color.RGBA{A: 255})
	width, height, err := ImageSize(path)
	if err != nil {
		t.Fatalf("读取尺寸失败: %v", err)
	}
	if width != 33 || height != 17 {
		t.Fatalf("尺寸错误: %dx%d", width, height)
	}
}

// TestDecodeImageFileMissing 校验不存在文件返回错误。
func TestDecodeImageFileMissing(t *testing.T) {
	if _, err := DecodeImageFile(filepath.Join(t.TempDir(), "missing.png")); err == nil {
		t.Fatalf("缺失文件应报错")
	}
}

// TestGrayResampleSize 校验灰度重采样输出长度。
func TestGrayResampleSize(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 30, 20))
	values := grayResample(img, DHashSize+1, DHashSize)
	if len(values) != (DHashSize+1)*DHashSize {
		t.Fatalf("采样长度错误: %d", len(values))
	}
}

// almostEqual 判断浮点近似相等。
//
// Args:
//
//	a: 值 A。
//	b: 值 B。
//
// Returns:
//
//	True 表示误差小于 1e-9。
func almostEqual(a float64, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

// TestSavePNGError 校验写入非法路径返回错误。
func TestSavePNGError(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	if err := os.MkdirAll(filepath.Join(t.TempDir(), "dir"), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := savePNG(filepath.Join(t.TempDir(), "missing", "out.png"), img); err == nil {
		t.Fatalf("非法路径应报错")
	}
}
