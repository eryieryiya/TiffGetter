package tiles

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// TempHeartbeatName 是临时目录心跳文件名。
const TempHeartbeatName = ".active"

// TempTTL 是临时目录的默认过期时间。
const TempTTL = 1800 * time.Second

var tempPrefixSanitizer = regexp.MustCompile(`[\\/:\*\?"<>\|\x00-\x1f\s]`)

// CreateTempDir 创建带心跳的临时瓦片目录。
//
// Args:
//
//	root: 父目录。
//	source: 数据源名称。
//	date: release 日期。
//
// Returns:
//
//	(目录绝对路径, error)。
func CreateTempDir(root string, source string, date string) (string, error) {
	safeSource := tempPrefixSanitizer.ReplaceAllString(source, "_")
	safeDate := tempPrefixSanitizer.ReplaceAllString(date, "_")
	prefix := "temp_tiles_" + safeSource + "_" + safeDate + "_"
	path, err := os.MkdirTemp(root, prefix)
	if err != nil {
		return "", err
	}
	TouchHeartbeat(path)
	return path, nil
}

// TouchHeartbeat 刷新目录心跳文件 mtime。
//
// Args:
//
//	dirPath: 目录路径。
func TouchHeartbeat(dirPath string) {
	heartbeat := filepath.Join(dirPath, TempHeartbeatName)
	file, err := os.OpenFile(heartbeat, os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	file.Close()
	now := time.Now()
	_ = os.Chtimes(heartbeat, now, now)
}

// IsTempDirActive 依据心跳判断临时目录是否仍在使用。
//
// Args:
//
//	dirPath: 目录路径。
//	ttl: 心跳有效期。
//
// Returns:
//
//	True 表示仍在使用。
func IsTempDirActive(dirPath string, ttl time.Duration) bool {
	heartbeat := filepath.Join(dirPath, TempHeartbeatName)
	info, err := os.Stat(heartbeat)
	if err != nil {
		info, err = os.Stat(dirPath)
		if err != nil {
			return false
		}
	}
	return time.Since(info.ModTime()) < ttl
}

// IsTempTileDir 判断目录名是否为临时瓦片目录。
//
// Args:
//
//	name: 目录名。
//
// Returns:
//
//	True 表示 temp_tiles_* 目录。
func IsTempTileDir(name string) bool {
	return strings.HasPrefix(name, "temp_tiles_")
}
