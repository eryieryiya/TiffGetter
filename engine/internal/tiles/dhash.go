package tiles

import (
	"crypto/md5"
	"encoding/hex"
	"image"
	"io"
	"math/bits"
	"os"
)

// dHash 参数，与 Python 实现保持一致。
const (
	DHashSize          = 16
	DHashDupThreshold  = 6
	DHashTileThreshold = 4
)

// DHash 表示 16×16 位（256 bit）的差异哈希。
type DHash [4]uint64

// Hamming 返回两个 dHash 的汉明距。
//
// Args:
//
//	a: 哈希 A。
//	b: 哈希 B。
//
// Returns:
//
//	距离（0..256）。
func Hamming(a DHash, b DHash) int {
	total := 0
	for i := 0; i < 4; i++ {
		total += bits.OnesCount64(a[i] ^ b[i])
	}
	return total
}

// DHashImage 计算图像的 dHash。
//
// Args:
//
//	img: 已解码图像。
//	size: 哈希边长，默认 16。
//
// Returns:
//
//	差异哈希。
func DHashImage(img image.Image, size int) DHash {
	width := size + 1
	values := grayResample(img, width, size)
	var hash DHash
	index := 0
	for y := 0; y < size; y++ {
		row := y * width
		for x := 0; x < size; x++ {
			if values[row+x] > values[row+x+1] {
				hash[index/64] |= 1 << uint(index%64)
			}
			index++
		}
	}
	return hash
}

// DHashFromPath 计算图像文件的 dHash。
//
// Args:
//
//	path: 图像路径。
//	size: 哈希边长。
//
// Returns:
//
//	(dHash, error)。
func DHashFromPath(path string, size int) (DHash, error) {
	img, err := DecodeImageFile(path)
	if err != nil {
		return DHash{}, err
	}
	return DHashImage(img, size), nil
}

// grayResample 以区域平均把图像缩放为目标宽高并转灰度。
//
// 灰度按 0.299/0.587/0.114 加权，内部以千分之一为单位累加后取整，
// 保证纯色图在不同尺寸下的哈希稳定一致。
//
// Args:
//
//	img: 源图像。
//	dstWidth: 目标宽度。
//	dstHeight: 目标高度。
//
// Returns:
//
//	按行优先排列的灰度值（千分之一单位）。
func grayResample(img image.Image, dstWidth int, dstHeight int) []float64 {
	bounds := img.Bounds()
	srcWidth := bounds.Dx()
	srcHeight := bounds.Dy()
	values := make([]float64, dstWidth*dstHeight)
	for dy := 0; dy < dstHeight; dy++ {
		y0 := bounds.Min.Y + dy*srcHeight/dstHeight
		y1 := bounds.Min.Y + (dy+1)*srcHeight/dstHeight
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := 0; dx < dstWidth; dx++ {
			x0 := bounds.Min.X + dx*srcWidth/dstWidth
			x1 := bounds.Min.X + (dx+1)*srcWidth/dstWidth
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sum int64
			var count int64
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					r, g, b, _ := img.At(x, y).RGBA()
					sum += int64(r>>8)*299 + int64(g>>8)*587 + int64(b>>8)*114
					count++
				}
			}
			values[dy*dstWidth+dx] = float64(sum / count)
		}
	}
	return values
}

// FileMD5 流式计算文件字节级 MD5。
//
// Args:
//
//	path: 文件路径。
//
// Returns:
//
//	(十六进制 MD5, error)。
func FileMD5(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := md5.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
