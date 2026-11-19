package executor

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/tiles"
)

// maxOutputDepth 是 data/output 下允许扫描的最大相对深度。
const maxOutputDepth = 4

// ScanResiduals 扫描临时瓦片与历史 release 目录。
//
// Args:
//
//	root: 扫描根目录。
//
// Returns:
//
//	按 mtime 倒序排列的可清理项。
func ScanResiduals(root string) []contract.Residual {
	items := make([]contract.Residual, 0)
	entries, err := os.ReadDir(root)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() || !tiles.IsTempTileDir(entry.Name()) {
				continue
			}
			full := filepath.Join(root, entry.Name())
			info, errInfo := os.Stat(full)
			if errInfo != nil {
				continue
			}
			items = append(items, contract.Residual{
				Path:      full,
				Kind:      "temp_tiles",
				SizeBytes: dirSize(full),
				MTime:     float64(info.ModTime().UnixNano()) / float64(time.Second),
				IsDir:     true,
				Active:    tiles.IsTempDirActive(full, tiles.TempTTL),
			})
		}
	}
	outputRoot := filepath.Join(root, "data", "output")
	if info, errInfo := os.Stat(outputRoot); errInfo == nil && info.IsDir() {
		scanOutputTree(outputRoot, 0, &items)
	}
	sort.Slice(items, func(i int, j int) bool { return items[i].MTime > items[j].MTime })
	return items
}

// scanOutputTree 递归扫描 release 目录并剪枝。
//
// Args:
//
//	dir: 当前目录。
//	depth: 当前相对深度。
//	items: 结果收集。
func scanOutputTree(dir string, depth int, items *[]contract.Residual) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		child := filepath.Join(dir, entry.Name())
		childDepth := depth + 1
		if isReleaseDir(child) {
			info, errInfo := os.Stat(child)
			if errInfo != nil {
				continue
			}
			*items = append(*items, contract.Residual{
				Path:      child,
				Kind:      "historical_date",
				SizeBytes: dirSize(child),
				MTime:     float64(info.ModTime().UnixNano()) / float64(time.Second),
				IsDir:     true,
				Active:    false,
			})
			continue
		}
		if childDepth >= maxOutputDepth {
			continue
		}
		scanOutputTree(child, childDepth, items)
	}
}

// isReleaseDir 判断目录是否为 release 目录。
//
// Args:
//
//	dirPath: 目录路径。
//
// Returns:
//
//	True 表示包含 metadata.json 或同名 PNG。
func isReleaseDir(dirPath string) bool {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return false
	}
	base := filepath.Base(dirPath) + ".png"
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if entry.Name() == "metadata.json" || entry.Name() == base {
			return true
		}
	}
	return false
}

// dirSize 递归累计目录占用字节数。
//
// Args:
//
//	path: 目录路径。
//
// Returns:
//
//	字节数。
func dirSize(path string) int64 {
	var total int64
	_ = filepath.Walk(path, func(current string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		total += info.Size()
		return nil
	})
	return total
}

// Cleanup 删除给定残留路径。
//
// Args:
//
//	paths: 待删除路径。
//	tempOnly: 为 true 时仅删除 temp_tiles_* 目录。
//
// Returns:
//
//	CleanupResult。
func Cleanup(paths []string, tempOnly bool) contract.CleanupResult {
	requested := make([]string, 0, len(paths))
	for _, path := range paths {
		requested = append(requested, path)
	}
	selected := make([]string, 0, len(requested))
	skipped := make([]string, 0)
	for _, path := range requested {
		if tempOnly && !strings.HasPrefix(filepath.Base(filepath.Clean(path)), "temp_tiles_") {
			skipped = append(skipped, path)
			continue
		}
		selected = append(selected, path)
	}
	deleted := make([]string, 0)
	failed := make([]contract.CleanupFailure, 0)
	for _, path := range selected {
		info, err := os.Stat(path)
		if err != nil {
			failed = append(failed, contract.CleanupFailure{Path: path, Error: "路径不存在: " + path})
			continue
		}
		if info.IsDir() {
			err = os.RemoveAll(path)
		} else {
			err = os.Remove(path)
		}
		if err != nil {
			failed = append(failed, contract.CleanupFailure{Path: path, Error: err.Error()})
			continue
		}
		deleted = append(deleted, path)
	}
	return contract.CleanupResult{
		SchemaVersion: contract.SchemaVersion,
		TempOnly:      tempOnly,
		Requested:     requested,
		Deleted:       deleted,
		Skipped:       skipped,
		Failed:        failed,
	}
}
