package tiles

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

// writeSolidPNG 生成纯色 PNG。
//
// Args:
//
//	t: 测试。
//	path: 输出路径。
//	width, height: 尺寸。
//	value: 颜色。
func writeSolidPNG(t *testing.T, path string, width int, height int, value color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, value)
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建 PNG 失败: %v", err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatalf("编码 PNG 失败: %v", err)
	}
}

// writeGradientPNG 生成水平渐变灰度 PNG。
//
// Args:
//
//	t: 测试。
//	path: 输出路径。
//	width, height: 尺寸。
//	reverse: 是否反转渐变方向。
func writeGradientPNG(t *testing.T, path string, width int, height int, reverse bool) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			value := uint8(255 * x / (width - 1))
			if reverse {
				value = 255 - value
			}
			img.SetRGBA(x, y, color.RGBA{R: value, G: value, B: value, A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建渐变 PNG 失败: %v", err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatalf("编码渐变 PNG 失败: %v", err)
	}
}
