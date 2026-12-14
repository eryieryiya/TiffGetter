package sources

import (
	"strconv"
	"strings"
)

// formatTileURL 替换模板中的 z/x/y 与 release id 占位符。
//
// Args:
//
//	template: URL 模板。
//	z, x, y: 瓦片坐标。
//	release: 影像版本，用于 {wayback_id}。
//
// Returns:
//
//	完整 URL。
func formatTileURL(template string, z int, x int, y int, release Release) string {
	replacer := strings.NewReplacer(
		"{z}", strconv.Itoa(z),
		"{x}", strconv.Itoa(x),
		"{y}", strconv.Itoa(y),
		"{wayback_id}", release.ID,
	)
	return replacer.Replace(template)
}

// templateContains 判断模板是否包含指定占位符。
//
// Args:
//
//	template: URL 模板。
//	placeholder: 占位符。
//
// Returns:
//
//	是否包含。
func templateContains(template string, placeholder string) bool {
	return strings.Contains(template, placeholder)
}

// replaceQuadkey 替换模板中的 quadkey 占位符。
//
// Args:
//
//	template: URL 模板。
//	key: quadkey 字符串。
//
// Returns:
//
//	完整 URL。
func replaceQuadkey(template string, key string) string {
	return strings.ReplaceAll(template, "{quadkey}", key)
}
