package geo

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
)

// mockTransport 是进程内 sidecar 模拟传输。
type mockTransport struct {
	handler func(method string, params map[string]any) (any, map[string]any)
	closed  bool
	calls   []string
}

// RoundTrip 解析请求并返回模拟响应。
//
// Args:
//
//	line: JSON 请求行。
//
// Returns:
//
//	(响应行, error)。
func (m *mockTransport) RoundTrip(line []byte) ([]byte, error) {
	var request struct {
		ID     string         `json:"id"`
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal(line, &request); err != nil {
		return nil, err
	}
	m.calls = append(m.calls, request.Method)
	result, failure := m.handler(request.Method, request.Params)
	response := map[string]any{"id": request.ID}
	if failure != nil {
		response["ok"] = false
		response["error"] = failure
	} else {
		response["ok"] = true
		response["result"] = result
	}
	return json.Marshal(response)
}

// Close 标记传输关闭。
func (m *mockTransport) Close() error {
	m.closed = true
	return nil
}

// newMockClient 构造带模拟传输的客户端。
//
// Args:
//
//	handler: 方法处理器。
//
// Returns:
//
//	(*Client, *mockTransport)。
func newMockClient(handler func(method string, params map[string]any) (any, map[string]any)) (*Client, *mockTransport) {
	transport := &mockTransport{handler: handler}
	return NewClient(transport), transport
}

// TestHealth 校验 health 解码。
func TestHealth(t *testing.T) {
	client, _ := newMockClient(func(method string, params map[string]any) (any, map[string]any) {
		if method != "health" {
			t.Fatalf("方法错误: %s", method)
		}
		return map[string]any{
			"status":         "ok",
			"schema_version": "1.0",
			"version":        "0.1.0",
			"python":         "3.11",
			"rasterio":       true,
			"methods":        []string{"health", "parse_coordinates"},
		}, nil
	})
	health, err := client.Health(context.Background())
	if err != nil {
		t.Fatalf("健康检查失败: %v", err)
	}
	if health.Status != "ok" || health.SchemaVersion != contract.SchemaVersion || !health.Rasterio {
		t.Fatalf("健康状态错误: %+v", health)
	}
	if len(health.Methods) != 2 {
		t.Fatalf("方法列表错误: %v", health.Methods)
	}
	cached, ok := client.CachedHealth()
	if !ok || cached.Version != "0.1.0" {
		t.Fatalf("缓存健康状态错误: %+v", cached)
	}
}

// TestHealthUnhealthy 校验非 ok 状态报错。
func TestHealthUnhealthy(t *testing.T) {
	client, _ := newMockClient(func(method string, params map[string]any) (any, map[string]any) {
		return map[string]any{"status": "error", "schema_version": "1.0"}, nil
	})
	if _, err := client.Health(context.Background()); err == nil {
		t.Fatalf("非 ok 状态应报错")
	}
}

// TestParseCoordinates 校验坐标解析。
func TestParseCoordinates(t *testing.T) {
	client, transport := newMockClient(func(method string, params map[string]any) (any, map[string]any) {
		if method != "parse_coordinates" {
			t.Fatalf("方法错误: %s", method)
		}
		if params["path"] != "points.csv" {
			t.Fatalf("参数错误: %v", params)
		}
		return []map[string]any{
			{"id": "p1", "name": "P1", "lat": 35.1, "lon": 139.2},
			{"id": "p2", "name": "P2", "lat": -33.8, "lon": 151.2},
		}, nil
	})
	points, err := client.ParseCoordinates(context.Background(), "points.csv")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(points) != 2 || points[0].ID != "p1" || points[1].Lon != 151.2 {
		t.Fatalf("坐标错误: %+v", points)
	}
	if len(transport.calls) != 1 {
		t.Fatalf("调用次数错误: %v", transport.calls)
	}
}

// TestWriteGeoTIFF 校验 GeoTIFF 写入结果。
func TestWriteGeoTIFF(t *testing.T) {
	client, _ := newMockClient(func(method string, params map[string]any) (any, map[string]any) {
		if method != "write_geotiff" {
			t.Fatalf("方法错误: %s", method)
		}
		if params["png_path"] != "a.png" || params["tif_path"] != "a.tif" {
			t.Fatalf("参数错误: %v", params)
		}
		bounds, ok := params["bounds"].(map[string]any)
		if !ok || bounds["min_lon"] != 1.0 {
			t.Fatalf("bounds 参数错误: %v", params["bounds"])
		}
		return true, nil
	})
	written, err := client.WriteGeoTIFF(context.Background(), "a.png", "a.tif", contract.Bounds{MinLon: 1})
	if err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if !written {
		t.Fatalf("应返回成功")
	}
}

// TestWriteGeoTIFFUnavailable 校验 rasterio 不可用返回 false。
func TestWriteGeoTIFFUnavailable(t *testing.T) {
	client, _ := newMockClient(func(method string, params map[string]any) (any, map[string]any) {
		return false, nil
	})
	written, err := client.WriteGeoTIFF(context.Background(), "a.png", "a.tif", contract.Bounds{})
	if err != nil {
		t.Fatalf("不应报错: %v", err)
	}
	if written {
		t.Fatalf("应返回 false")
	}
}

// TestGoogleReleases 校验 Google release 列表解码。
func TestGoogleReleases(t *testing.T) {
	client, _ := newMockClient(func(method string, params map[string]any) (any, map[string]any) {
		if method != "google.releases" {
			t.Fatalf("方法错误: %s", method)
		}
		if params["zoom"] != float64(17) {
			t.Fatalf("zoom 参数错误: %v", params["zoom"])
		}
		return []map[string]any{
			{"id": "r1", "date": "2005-01-01", "name": "2005-01-01", "source": "google", "attribution": "Google", "ge_level": 2},
			{"id": "r2", "date": "2024-06-30", "name": "2024-06-30", "source": "google", "attribution": "Google", "is_current": true},
		}, nil
	})
	releases, err := client.GoogleReleases(context.Background(), 35.0, 139.0, 17)
	if err != nil {
		t.Fatalf("获取失败: %v", err)
	}
	if len(releases) != 2 || releases[0].Date != "2005-01-01" || releases[1].IsCurrent == nil || !*releases[1].IsCurrent {
		t.Fatalf("release 错误: %+v", releases)
	}
}

// TestGoogleDownloadRelease 校验 Google release 下载结果解码。
func TestGoogleDownloadRelease(t *testing.T) {
	client, _ := newMockClient(func(method string, params map[string]any) (any, map[string]any) {
		if method != "google.download_release" {
			t.Fatalf("方法错误: %s", method)
		}
		if params["date"] != "2005-01-01" || params["buffer_radius_m"] != float64(500) {
			t.Fatalf("参数错误: %v", params)
		}
		return map[string]any{
			"status":     "success",
			"exit_code":  0,
			"output_dir": "temp",
			"assets": map[string]any{
				"png":      "temp/2005-01-01.png",
				"tif":      nil,
				"metadata": "temp/2005-01-01.json",
			},
			"item": map[string]any{
				"point_id":       "p1",
				"point_name":     "P1",
				"date":           "2005-01-01",
				"release_id":     "r1",
				"status":         "success",
				"failure_kind":   nil,
				"detail":         nil,
				"effective_zoom": 17,
				"assets": map[string]any{
					"png":      "temp/2005-01-01.png",
					"tif":      nil,
					"metadata": "temp/2005-01-01.json",
				},
				"bounds": map[string]any{
					"min_lon": 139.7,
					"min_lat": 35.6,
					"max_lon": 139.8,
					"max_lat": 35.7,
				},
				"diagnostics": map[string]any{
					"by_kind":      map[string]any{},
					"failed_tiles": 0,
					"samples":      []any{},
				},
				"metadata_source":     "native",
				"metadata_fetched_at": nil,
			},
		}, nil
	})
	result, err := client.GoogleDownloadRelease(context.Background(), GoogleDownloadParams{
		Lat: 35.0, Lon: 139.0, Zoom: 17, BufferRadiusM: 500,
		Date: "2005-01-01", Name: "2005-01-01", OutputDir: "temp",
	})
	if err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	if result.Status != contract.StatusSuccess || result.Assets == nil || result.Assets.PNG == nil {
		t.Fatalf("结果错误: %+v", result)
	}
	if result.Item == nil || result.Item.Bounds == nil || result.Item.Bounds.MinLon != 139.7 {
		t.Fatalf("item 错误: %+v", result.Item)
	}
}

// TestSidecarError 校验结构化错误透传。
func TestSidecarError(t *testing.T) {
	client, _ := newMockClient(func(method string, params map[string]any) (any, map[string]any) {
		return nil, map[string]any{"kind": "internal", "detail": "boom"}
	})
	_, err := client.ParseCoordinates(context.Background(), "x.csv")
	if err == nil {
		t.Fatalf("应返回错误")
	}
	var sidecarErr *SidecarError
	if !errors.As(err, &sidecarErr) || sidecarErr.Kind != "internal" || sidecarErr.Detail != "boom" {
		t.Fatalf("错误内容错误: %v", err)
	}
}

// TestCallCancelled 校验取消上下文。
func TestCallCancelled(t *testing.T) {
	client, _ := newMockClient(func(method string, params map[string]any) (any, map[string]any) {
		return map[string]any{}, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.ParseCoordinates(ctx, "x.csv"); !errors.Is(err, context.Canceled) {
		t.Fatalf("应返回取消错误: %v", err)
	}
}

// TestClose 校验关闭传输。
func TestClose(t *testing.T) {
	client, transport := newMockClient(func(method string, params map[string]any) (any, map[string]any) {
		return map[string]any{}, nil
	})
	if err := client.Close(); err != nil {
		t.Fatalf("关闭失败: %v", err)
	}
	if !transport.closed {
		t.Fatalf("传输未关闭")
	}
}

// TestHealthSchemaMismatchDocumented 校验健康状态暴露 schema 版本供启动校验。
func TestHealthSchemaMismatchDocumented(t *testing.T) {
	client, _ := newMockClient(func(method string, params map[string]any) (any, map[string]any) {
		return map[string]any{"status": "ok", "schema_version": "9.9", "rasterio": false}, nil
	})
	health, err := client.Health(context.Background())
	if err != nil {
		t.Fatalf("健康检查失败: %v", err)
	}
	if health.SchemaVersion == contract.SchemaVersion {
		t.Fatalf("应暴露不同 schema 版本")
	}
}
