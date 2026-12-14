package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
)

// 坐标上传与 ZIP 解压限制。
const (
	maxUploadBytes       int64 = 20 << 20
	maxUncompressedBytes int64 = 100 << 20
	maxZipEntries              = 1000
)

// 坐标模板 CSV。
const templateCSV = "name,id,lat,lon\nTokyo Tower,tokyo_tower,35.6586,139.7454\nTiananmen,tiananmen,39.9042,116.4074\n"

// errCoordinateParserUnavailable 表示缺少坐标解析器。
var errCoordinateParserUnavailable = errors.New("坐标解析器不可用（需要 Python sidecar）")

// CoordinateTemplateCSV 返回坐标 CSV 模板。
//
// Returns:
//
//	模板文本。
func CoordinateTemplateCSV() string {
	return templateCSV
}

// coordinateTemplate 输出坐标 CSV 模板。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) coordinateTemplate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="tiffgetter-coordinates-template.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, templateCSV)
}

// coordinatePreview 解析上传的 CSV、SHP 或 ZIP Shapefile 并返回预览。
//
// Args:
//
//	w: 响应。
//	r: 请求。
func (s *server) coordinatePreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "解析 multipart 失败: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "缺少 file 文件字段")
		return
	}
	defer file.Close()
	name := filepath.Base(header.Filename)
	extension := strings.ToLower(filepath.Ext(name))
	preview := contract.CoordinatePreview{
		SchemaVersion: contract.SchemaVersion,
		Path:          name,
	}
	switch extension {
	case ".csv":
		points, errParse := parseCSV(file)
		if errParse != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", errParse.Error())
			return
		}
		preview.Format = "csv"
		preview.Total = len(points)
		preview.Points = points
	case ".zip":
		points, errParse := s.parseZIP(r.Context(), file)
		if errParse != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", errParse.Error())
			return
		}
		preview.Format = "shp"
		preview.Total = len(points)
		preview.Points = points
	case ".shp":
		points, errParse := s.parseShapefile(r.Context(), file, name)
		if errParse != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", errParse.Error())
			return
		}
		preview.Format = "shp"
		preview.Total = len(points)
		preview.Points = points
	default:
		writeError(w, http.StatusBadRequest, "invalid_request", "仅支持 .csv、.zip（Shapefile 包）或 .shp 文件")
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

// parseCSV 解析 CSV 坐标文件。
//
// Args:
//
//	reader: CSV 内容。
//
// Returns:
//
//	(坐标点列表, error)。
func parseCSV(reader io.Reader) ([]contract.Point, error) {
	csvReader := csv.NewReader(reader)
	csvReader.FieldsPerRecord = -1
	records, err := csvReader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("CSV 解析失败: %v", err)
	}
	if len(records) == 0 {
		return nil, errors.New("CSV 为空")
	}
	header := records[0]
	latIndex := -1
	lonIndex := -1
	nameIndex := -1
	idIndex := -1
	for index, cell := range header {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(cell, "\ufeff")))
		switch key {
		case "lat", "latitude":
			if latIndex < 0 {
				latIndex = index
			}
		case "lon", "lng", "longitude":
			if lonIndex < 0 {
				lonIndex = index
			}
		case "name":
			nameIndex = index
		case "id":
			idIndex = index
		}
	}
	if latIndex < 0 || lonIndex < 0 {
		return nil, errors.New("CSV 缺少 lat、lon 列")
	}
	points := make([]contract.Point, 0, len(records)-1)
	for rowIndex, record := range records[1:] {
		if isEmptyRecord(record) {
			continue
		}
		if latIndex >= len(record) || lonIndex >= len(record) {
			return nil, fmt.Errorf("CSV 第 %d 行缺少 lat 或 lon", rowIndex+2)
		}
		lat, errLat := strconv.ParseFloat(strings.TrimSpace(record[latIndex]), 64)
		if errLat != nil || math.IsNaN(lat) || math.IsInf(lat, 0) {
			return nil, fmt.Errorf("CSV 第 %d 行 lat 非法", rowIndex+2)
		}
		lon, errLon := strconv.ParseFloat(strings.TrimSpace(record[lonIndex]), 64)
		if errLon != nil || math.IsNaN(lon) || math.IsInf(lon, 0) {
			return nil, fmt.Errorf("CSV 第 %d 行 lon 非法", rowIndex+2)
		}
		if lat < -90 || lat > 90 {
			return nil, fmt.Errorf("CSV 第 %d 行 lat 越界: %v", rowIndex+2, lat)
		}
		if lon < -180 || lon > 180 {
			return nil, fmt.Errorf("CSV 第 %d 行 lon 越界: %v", rowIndex+2, lon)
		}
		point := contract.Point{Lat: lat, Lon: lon}
		if nameIndex >= 0 && nameIndex < len(record) {
			point.Name = strings.TrimSpace(record[nameIndex])
		}
		if idIndex >= 0 && idIndex < len(record) {
			point.ID = strings.TrimSpace(record[idIndex])
		}
		points = append(points, point)
	}
	if len(points) == 0 {
		return nil, errors.New("CSV 没有有效坐标行")
	}
	return points, nil
}

// isEmptyRecord 判断 CSV 行是否全部为空。
//
// Args:
//
//	record: 字段列表。
//
// Returns:
//
//	True 表示空行。
func isEmptyRecord(record []string) bool {
	for _, cell := range record {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

// parseZIP 解压 Shapefile ZIP 并调用坐标解析器。
//
// Args:
//
//	ctx: 请求上下文。
//	reader: ZIP 内容。
//
// Returns:
//
//	(坐标点列表, error)。
func (s *server) parseZIP(ctx context.Context, reader io.Reader) ([]contract.Point, error) {
	if s.cfg.ParseCoordinates == nil {
		return nil, errCoordinateParserUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxUploadBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxUploadBytes {
		return nil, errors.New("ZIP 超过大小限制")
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("ZIP 解析失败: %v", err)
	}
	if len(archive.File) > maxZipEntries {
		return nil, errors.New("ZIP 条目过多")
	}
	tempDir, err := os.MkdirTemp("", "tiffgetter_coords_")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tempDir)
	var total int64
	shpPath := ""
	for _, entry := range archive.File {
		cleaned, errPath := safeZipPath(entry.Name)
		if errPath != nil {
			return nil, errPath
		}
		if entry.FileInfo().IsDir() || cleaned == "" {
			continue
		}
		if entry.UncompressedSize64 > uint64(maxUncompressedBytes) {
			return nil, fmt.Errorf("ZIP 条目过大: %s", entry.Name)
		}
		if total+int64(entry.UncompressedSize64) > maxUncompressedBytes {
			return nil, errors.New("ZIP 解压后超过大小限制")
		}
		target := filepath.Join(tempDir, filepath.FromSlash(cleaned))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		source, errOpen := entry.Open()
		if errOpen != nil {
			return nil, errOpen
		}
		written, errCopy := writeZipEntry(target, source, maxUncompressedBytes-total)
		errClose := source.Close()
		if errCopy != nil {
			return nil, errCopy
		}
		if errClose != nil {
			return nil, errClose
		}
		total += written
		if strings.EqualFold(filepath.Ext(target), ".shp") && (shpPath == "" || target < shpPath) {
			shpPath = target
		}
	}
	if shpPath == "" {
		return nil, errors.New("ZIP 内未找到 .shp 文件")
	}
	return s.cfg.ParseCoordinates(ctx, shpPath)
}

// parseShapefile 保存单个 SHP 上传并调用坐标解析器。
//
// Args:
//
//	ctx: 请求上下文。
//	reader: SHP 内容。
//	name: 原始文件名。
//
// Returns:
//
//	(坐标点列表, error)。
func (s *server) parseShapefile(ctx context.Context, reader io.Reader, name string) ([]contract.Point, error) {
	if s.cfg.ParseCoordinates == nil {
		return nil, errCoordinateParserUnavailable
	}
	tempDir, err := os.MkdirTemp("", "tiffgetter_coords_")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tempDir)
	target := filepath.Join(tempDir, filepath.Base(name))
	file, err := os.Create(target)
	if err != nil {
		return nil, err
	}
	written, errCopy := io.Copy(file, io.LimitReader(reader, maxUploadBytes+1))
	errClose := file.Close()
	if errCopy != nil {
		return nil, errCopy
	}
	if errClose != nil {
		return nil, errClose
	}
	if written > maxUploadBytes {
		return nil, errors.New("SHP 超过大小限制")
	}
	return s.cfg.ParseCoordinates(ctx, target)
}

// safeZipPath 校验并规范化 ZIP 条目路径。
//
// Args:
//
//	name: 原始条目名。
//
// Returns:
//
//	(规范化相对路径, error)。
func safeZipPath(name string) (string, error) {
	normalized := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return "", fmt.Errorf("ZIP 包含绝对路径条目: %s", name)
	}
	if len(normalized) >= 2 && normalized[1] == ':' {
		return "", fmt.Errorf("ZIP 包含盘符路径条目: %s", name)
	}
	cleaned := path.Clean(normalized)
	if cleaned == "." {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("ZIP 包含越界路径条目: %s", name)
	}
	return cleaned, nil
}

// writeZipEntry 把 ZIP 条目写入目标文件并限制解压大小。
//
// Args:
//
//	target: 目标路径。
//	reader: 条目内容。
//	remaining: 剩余可解压字节数。
//
// Returns:
//
//	(写入字节数, error)。
func writeZipEntry(target string, reader io.Reader, remaining int64) (int64, error) {
	file, err := os.Create(target)
	if err != nil {
		return 0, err
	}
	written, errCopy := io.Copy(file, io.LimitReader(reader, remaining+1))
	errClose := file.Close()
	if errCopy != nil {
		return written, errCopy
	}
	if errClose != nil {
		return written, errClose
	}
	if written > remaining {
		return written, errors.New("ZIP 解压后超过大小限制")
	}
	return written, nil
}
