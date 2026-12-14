package executor

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/sources"
)

var (
	invalidSubdirChars = regexp.MustCompile(`[\\/:\*\?"<>\|\x00-\x1f]`)
	multiUnderscore    = regexp.MustCompile(`_+`)
)

// metadataFiles 是 metadata.json 中的文件列表。
type metadataFiles struct {
	PNG string  `json:"png"`
	TIF *string `json:"tif"`
}

// metadataRecord 是 metadata.json 结构。
type metadataRecord struct {
	SchemaVersion     string               `json:"schema_version"`
	Source            string               `json:"source"`
	ReleaseID         *string              `json:"release_id"`
	ReleaseDate       *string              `json:"release_date"`
	Attribution       string               `json:"attribution"`
	MetadataSource    string               `json:"metadata_source"`
	MetadataFetchedAt string               `json:"metadata_fetched_at"`
	Lat               float64              `json:"lat"`
	Lon               float64              `json:"lon"`
	Zoom              int                  `json:"zoom"`
	Buffer            int                  `json:"buffer"`
	Bounds            contract.Bounds      `json:"bounds"`
	CreatedAt         string               `json:"created_at"`
	Files             metadataFiles        `json:"files"`
	Diagnostics       contract.Diagnostics `json:"diagnostics"`
}

// writeMetadata 在 release 输出目录写入 metadata.json。
//
// Args:
//
//	dateDir: 日期目录。
//	info: 数据源能力。
//	release: release。
//	point: 坐标点。
//	zoom: 生效 zoom。
//	bufferSize: 缓冲半径，米。
//	bounds: 输出 WGS84 边界。
//	pngName: PNG 文件名。
//	tifPath: GeoTIFF 路径，可为 nil。
//	diagnostics: 诊断信息。
//
// Returns:
//
//	写入错误。
func writeMetadata(dateDir string, info contract.SourceInfo, release sources.Release, point contract.Point, zoom int, bufferSize int, bounds contract.Bounds, pngName string, tifPath *string, diagnostics contract.Diagnostics) error {
	attribution := release.Attribution
	if attribution == "" {
		attribution = info.Attribution
	}
	metadataSource := release.MetadataSource
	if metadataSource == "" {
		metadataSource = "native"
	}
	var tifName *string
	if tifPath != nil {
		base := filepath.Base(*tifPath)
		tifName = &base
	}
	var releaseID *string
	if release.ID != "" {
		releaseID = strPtr(release.ID)
	}
	var releaseDate *string
	if release.Date != "" {
		releaseDate = strPtr(release.Date)
	}
	record := metadataRecord{
		SchemaVersion:     contract.SchemaVersion,
		Source:            info.Name,
		ReleaseID:         releaseID,
		ReleaseDate:       releaseDate,
		Attribution:       attribution,
		MetadataSource:    metadataSource,
		MetadataFetchedAt: release.MetadataFetchedAt,
		Lat:               point.Lat,
		Lon:               point.Lon,
		Zoom:              zoom,
		Buffer:            bufferSize,
		Bounds:            bounds,
		CreatedAt:         time.Now().Format("2006-01-02T15:04:05-07:00"),
		Files:             metadataFiles{PNG: pngName, TIF: tifName},
		Diagnostics:       diagnostics,
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dateDir, "metadata.json"), data, 0o644)
}

// readMetadataSource 读取 release 目录的数据源；缺失或损坏时按 wayback 处理。
//
// Args:
//
//	dateDir: 日期目录。
//
// Returns:
//
//	数据源名称。
func readMetadataSource(dateDir string) string {
	data, err := os.ReadFile(filepath.Join(dateDir, "metadata.json"))
	if err != nil {
		return "wayback"
	}
	var record struct {
		Source string `json:"source"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return "wayback"
	}
	if record.Source == "" {
		return "wayback"
	}
	return record.Source
}

// sanitizeSubdir 把坐标点 ID/名称清洗为安全的子目录名。
//
// Args:
//
//	point: 坐标点。
//	index: 1 起始序号。
//
// Returns:
//
//	子目录名。
func sanitizeSubdir(point contract.Point, index int) string {
	raw := point.ID
	if raw == "" {
		raw = point.Name
	}
	if raw == "" {
		raw = fmt.Sprintf("point_%d_%.6f_%.6f", index, point.Lat, point.Lon)
	}
	safe := invalidSubdirChars.ReplaceAllString(raw, "_")
	safe = strings.ReplaceAll(safe, " ", "_")
	safe = multiUnderscore.ReplaceAllString(safe, "_")
	safe = strings.Trim(safe, "._")
	runes := []rune(safe)
	if len(runes) > 64 {
		safe = strings.TrimRight(string(runes[:64]), "._")
	}
	if safe == "" {
		safe = fmt.Sprintf("point_%d", index)
	}
	return safe
}

// sanitizeFileName 把 release id 清洗为安全文件名。
//
// Args:
//
//	value: 原值。
//
// Returns:
//
//	安全文件名。
func sanitizeFileName(value string) string {
	safe := invalidSubdirChars.ReplaceAllString(value, "_")
	return strings.ReplaceAll(safe, "/", "_")
}

// probeRootPath 返回中心瓦片预筛目录。
//
// Args:
//
//	outputDir: 输出目录。
//	zoom: 缩放级别。
//	lat, lon: 坐标。
//
// Returns:
//
//	预筛目录路径。
func probeRootPath(outputDir string, zoom int, lat float64, lon float64) string {
	name := fmt.Sprintf("_probe_%d_%.5f_%.5f", zoom, lat, lon)
	name = strings.ReplaceAll(name, "-", "m")
	name = strings.ReplaceAll(name, ".", "p")
	return filepath.Join(outputDir, name)
}

// copyFile 复制文件。
//
// Args:
//
//	sourcePath: 源文件。
//	targetPath: 目标文件。
//
// Returns:
//
//	复制错误。
func copyFile(sourcePath string, targetPath string) error {
	source, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.Create(targetPath)
	if err != nil {
		return err
	}
	defer target.Close()
	_, err = io.Copy(target, source)
	return err
}
