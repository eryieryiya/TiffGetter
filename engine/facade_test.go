package tiffgetter_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tg "github.com/eryieryiya/tiffgetter-go"
	"github.com/eryieryiya/tiffgetter-go/internal/contract"
)

// TestPublicFacade 校验外部项目可直接导入公共门面。
func TestPublicFacade(t *testing.T) {
	var _ tg.SourceInfo
	var _ tg.FetchRequest
	var _ tg.FetchResult
	var _ tg.FetchOptions
	var _ tg.OutputOptions
	var _ tg.Point
	var _ tg.Event
	var _ tg.CleanupItem
	var _ tg.CleanupResult
	var _ tg.Job
	if infos := tg.ListSources(); len(infos) != 5 {
		t.Fatalf("数据源数量错误: %d", len(infos))
	}
	if !strings.Contains(tg.CoordinateTemplateCSV(), "name,id,lat,lon") {
		t.Fatalf("坐标模板错误: %s", tg.CoordinateTemplateCSV())
	}
	root := t.TempDir()
	if items := tg.ScanCleanup(root); len(items) != 0 {
		t.Fatalf("空目录残留扫描错误: %+v", items)
	}
	cleanup := tg.RunCleanup(nil, false)
	if cleanup.SchemaVersion != contract.SchemaVersion {
		t.Fatalf("清理结果 schema 错误: %s", cleanup.SchemaVersion)
	}
	executor, err := tg.NewExecutor(tg.Config{OutputRoot: root})
	if err != nil {
		t.Fatalf("创建执行器失败: %v", err)
	}
	manager := tg.NewManager(executor)
	handler := tg.NewAPI(manager, tg.APIConfig{OutputRoot: root})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("health 状态码错误: %d", recorder.Code)
	}
	var health struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &health); err != nil {
		t.Fatalf("health 响应非法: %v", err)
	}
	if health.Status != "ok" {
		t.Fatalf("health 状态错误: %s", health.Status)
	}
	manager.Close()
	if err := executor.Close(); err != nil {
		t.Fatalf("关闭执行器失败: %v", err)
	}
}

// TestParseCoordinatesWithoutSidecar 校验未启用 sidecar 时明确报错。
func TestParseCoordinatesWithoutSidecar(t *testing.T) {
	executor, err := tg.NewExecutor(tg.Config{})
	if err != nil {
		t.Fatalf("创建执行器失败: %v", err)
	}
	if _, err := executor.ParseCoordinates(context.Background(), "points.csv"); err == nil {
		t.Fatalf("未启用 sidecar 时应返回错误")
	}
}
