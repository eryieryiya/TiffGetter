package contract

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
)

var datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// ValidationError 表示请求参数非法。
type ValidationError struct {
	Message string
}

// Error 返回校验错误说明。
func (e *ValidationError) Error() string {
	return e.Message
}

// DecodeRequest 严格解析 v1 请求 JSON，拒绝未知字段。
func DecodeRequest(reader io.Reader) (*FetchRequest, error) {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	var request FetchRequest
	if err := decoder.Decode(&request); err != nil {
		return nil, err
	}
	return &request, nil
}

// ValidateRequest 校验请求；supportsHistory 表示数据源是否支持历史日期。
//
// Returns:
// 合法时返回 nil，否则返回 *ValidationError。
func ValidateRequest(request *FetchRequest, supportsHistory bool) *ValidationError {
	if request == nil {
		return &ValidationError{Message: "请求为空"}
	}
	if request.SchemaVersion != SchemaVersion {
		return &ValidationError{Message: fmt.Sprintf("schema_version 必须为 %s", SchemaVersion)}
	}
	if !IsValidSource(request.Source) {
		return &ValidationError{Message: fmt.Sprintf("未知数据源: %q", request.Source)}
	}
	if request.RequestID == "" {
		return &ValidationError{Message: "request_id 不能为空"}
	}
	if len(request.Points) == 0 {
		return &ValidationError{Message: "points 至少需要 1 个坐标点"}
	}
	for _, point := range request.Points {
		if point.Lat < -90.0 || point.Lat > 90.0 {
			return &ValidationError{Message: fmt.Sprintf("lat 越界: %v", point.Lat)}
		}
		if point.Lon < -180.0 || point.Lon > 180.0 {
			return &ValidationError{Message: fmt.Sprintf("lon 越界: %v", point.Lon)}
		}
	}
	options := request.Options
	if options.Zoom < 0 || options.Zoom > 20 {
		return &ValidationError{Message: fmt.Sprintf("zoom 越界: %d", options.Zoom)}
	}
	if options.BufferRadiusM < 50 || options.BufferRadiusM > 5000 {
		return &ValidationError{Message: fmt.Sprintf("buffer_radius_m 越界: %d", options.BufferRadiusM)}
	}
	if options.CoordConcurrency < 1 || options.CoordConcurrency > 16 {
		return &ValidationError{Message: fmt.Sprintf("coord_concurrency 越界: %d", options.CoordConcurrency)}
	}
	hasStart := options.DateStart != nil
	hasEnd := options.DateEnd != nil
	if hasStart != hasEnd {
		return &ValidationError{Message: "date_start 与 date_end 必须同时为空或同时提供"}
	}
	if hasStart {
		if !datePattern.MatchString(*options.DateStart) {
			return &ValidationError{Message: fmt.Sprintf("date_start 格式错误: %q", *options.DateStart)}
		}
		if !datePattern.MatchString(*options.DateEnd) {
			return &ValidationError{Message: fmt.Sprintf("date_end 格式错误: %q", *options.DateEnd)}
		}
		if *options.DateStart > *options.DateEnd {
			return &ValidationError{Message: "date_start 不能晚于 date_end"}
		}
		if !supportsHistory {
			return &ValidationError{Message: fmt.Sprintf("数据源 %s 不支持历史日期", request.Source)}
		}
	}
	if request.Output.Layout != "auto" && request.Output.Layout != "explicit" {
		return &ValidationError{Message: fmt.Sprintf("output.layout 非法: %q", request.Output.Layout)}
	}
	if request.Output.Layout == "explicit" && (request.Output.Root == nil || *request.Output.Root == "") {
		return &ValidationError{Message: "output.layout=explicit 时 root 必填"}
	}
	return nil
}
