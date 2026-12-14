package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// contractDir 返回契约镜像目录。
//
// Returns:
//
//	绝对或相对路径。
func contractDir() string {
	return filepath.Join("..", "..", "..", "contract", "v1")
}

// testdataDir 返回 fixture 目录。
//
// Returns:
//
//	绝对或相对路径。
func testdataDir() string {
	return filepath.Join("..", "..", "testdata")
}

// readJSON 读取并解析 JSON 文件。
//
// Args:
//
//	t: 测试。
//	path: 文件路径。
//
// Returns:
//
//	map 结构。
func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("解析 %s 失败: %v", path, err)
	}
	return result
}

// keysOf 返回 map 的键集合。
//
// Args:
//
//	value: map。
//
// Returns:
//
//	排序后的键。
func keysOf(value map[string]any) []string {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// requiredOf 读取 schema 的 required 字段。
//
// Args:
//
//	t: 测试。
//	schema: schema 根。
//
// Returns:
//
//	排序后的 required 键。
func requiredOf(t *testing.T, schema map[string]any) []string {
	t.Helper()
	raw, ok := schema["required"].([]any)
	if !ok {
		t.Fatalf("schema 缺少 required")
	}
	keys := make([]string, 0, len(raw))
	for _, item := range raw {
		keys = append(keys, item.(string))
	}
	sort.Strings(keys)
	return keys
}

// structKeys 把结构体序列化为 JSON 并返回键集合。
//
// Args:
//
//	t: 测试。
//	value: 结构体。
//
// Returns:
//
//	排序后的键。
func structKeys(t *testing.T, value any) []string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	return keysOf(decoded)
}

// equalStrings 判断两个字符串切片是否相同。
//
// Args:
//
//	a: 切片 A。
//	b: 切片 B。
//
// Returns:
//
//	True 表示相同。
func equalStrings(a []string, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

// TestFailureKindsMatchSchema 校验 Go 失败分类与契约枚举一致。
func TestFailureKindsMatchSchema(t *testing.T) {
	schema := readJSON(t, filepath.Join(contractDir(), "fetch_result.schema.json"))
	defs := schema["$defs"].(map[string]any)
	failure := defs["failure_kind"].(map[string]any)
	enum := failure["enum"].([]any)
	expected := make([]string, 0, len(enum))
	for _, item := range enum {
		if item == nil {
			continue
		}
		expected = append(expected, item.(string))
	}
	actual := make([]string, 0, len(FailureKinds()))
	for _, kind := range FailureKinds() {
		actual = append(actual, string(kind))
	}
	if !equalStrings(expected, actual) {
		t.Fatalf("失败分类不一致: schema=%v go=%v", expected, actual)
	}
}

// TestSchemaVersionConst 校验请求与结果 schema 的版本固定为 1.0。
func TestSchemaVersionConst(t *testing.T) {
	for _, name := range []string{"fetch_request.schema.json", "fetch_result.schema.json"} {
		schema := readJSON(t, filepath.Join(contractDir(), name))
		properties := schema["properties"].(map[string]any)
		version := properties["schema_version"].(map[string]any)
		if version["const"] != SchemaVersion {
			t.Fatalf("%s schema_version 不是 %s", name, SchemaVersion)
		}
	}
}

// TestRequestFixtureRoundTrip 校验请求 fixture 可严格解析并保持字段。
func TestRequestFixtureRoundTrip(t *testing.T) {
	file, err := os.Open(filepath.Join(testdataDir(), "request.json"))
	if err != nil {
		t.Fatalf("打开 fixture 失败: %v", err)
	}
	defer file.Close()
	request, err := DecodeRequest(file)
	if err != nil {
		t.Fatalf("解析 fixture 失败: %v", err)
	}
	if validation := ValidateRequest(request, true); validation != nil {
		t.Fatalf("fixture 应合法: %v", validation)
	}
	if request.Source != "wayback" || len(request.Points) != 1 {
		t.Fatalf("fixture 字段异常: %+v", request)
	}
	if request.Options.DateStart != nil || request.Options.DateEnd != nil {
		t.Fatalf("日期字段应为 null")
	}
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	schema := readJSON(t, filepath.Join(contractDir(), "fetch_request.schema.json"))
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	if !equalStrings(keysOf(decoded), requiredOf(t, schema)) {
		t.Fatalf("请求字段与 schema required 不一致: %v", keysOf(decoded))
	}
}

// TestStructFieldsMatchSchemas 校验核心结构体字段与 schema required 一致。
func TestStructFieldsMatchSchemas(t *testing.T) {
	requestSchema := readJSON(t, filepath.Join(contractDir(), "fetch_request.schema.json"))
	resultSchema := readJSON(t, filepath.Join(contractDir(), "fetch_result.schema.json"))
	eventSchema := readJSON(t, filepath.Join(contractDir(), "event.schema.json"))
	sourceSchema := readJSON(t, filepath.Join(contractDir(), "source_info.schema.json"))
	defs := resultSchema["$defs"].(map[string]any)
	itemSchema := defs["item"].(map[string]any)

	requestKeys := structKeys(t, FetchRequest{})
	if !equalStrings(requestKeys, requiredOf(t, requestSchema)) {
		t.Fatalf("FetchRequest 字段不一致: %v", requestKeys)
	}
	resultKeys := structKeys(t, FetchResult{})
	if !equalStrings(resultKeys, requiredOf(t, resultSchema)) {
		t.Fatalf("FetchResult 字段不一致: %v", resultKeys)
	}
	itemKeys := structKeys(t, ItemResult{})
	if !equalStrings(itemKeys, requiredOf(t, itemSchema)) {
		t.Fatalf("ItemResult 字段不一致: %v", itemKeys)
	}
	eventKeys := structKeys(t, Event{})
	if !equalStrings(eventKeys, requiredOf(t, eventSchema)) {
		t.Fatalf("Event 字段不一致: %v", eventKeys)
	}
	sourceKeys := structKeys(t, SourceInfo{})
	if !equalStrings(sourceKeys, requiredOf(t, sourceSchema)) {
		t.Fatalf("SourceInfo 字段不一致: %v", sourceKeys)
	}
}

// TestValidateRequestRejectsInvalidCases 覆盖参数校验分支。
func TestValidateRequestRejectsInvalidCases(t *testing.T) {
	newRequest := func() *FetchRequest {
		return &FetchRequest{
			SchemaVersion: SchemaVersion,
			RequestID:     "req",
			Source:        "wayback",
			Points:        []Point{{ID: "p", Name: "p", Lat: 0, Lon: 0}},
			Options:       FetchOptions{Zoom: 18, BufferRadiusM: 500, Dedup: true, CoordConcurrency: 1},
			Output:        OutputOptions{Layout: "auto"},
		}
	}
	dateStart := "2024-01-01"
	dateEnd := "2024-01-02"
	root := "out"
	cases := []struct {
		name            string
		mutate          func(*FetchRequest)
		supportsHistory bool
	}{
		{name: "schema", mutate: func(r *FetchRequest) { r.SchemaVersion = "0.9" }, supportsHistory: true},
		{name: "source", mutate: func(r *FetchRequest) { r.Source = "unknown" }, supportsHistory: true},
		{name: "request_id", mutate: func(r *FetchRequest) { r.RequestID = "" }, supportsHistory: true},
		{name: "points", mutate: func(r *FetchRequest) { r.Points = nil }, supportsHistory: true},
		{name: "lat", mutate: func(r *FetchRequest) { r.Points[0].Lat = 91 }, supportsHistory: true},
		{name: "lon", mutate: func(r *FetchRequest) { r.Points[0].Lon = -181 }, supportsHistory: true},
		{name: "zoom", mutate: func(r *FetchRequest) { r.Options.Zoom = 21 }, supportsHistory: true},
		{name: "buffer", mutate: func(r *FetchRequest) { r.Options.BufferRadiusM = 10 }, supportsHistory: true},
		{name: "concurrency", mutate: func(r *FetchRequest) { r.Options.CoordConcurrency = 0 }, supportsHistory: true},
		{name: "date pair", mutate: func(r *FetchRequest) { r.Options.DateStart = &dateStart }, supportsHistory: true},
		{name: "date format", mutate: func(r *FetchRequest) {
			bad := "2024/01/01"
			r.Options.DateStart = &bad
			r.Options.DateEnd = &dateEnd
		}, supportsHistory: true},
		{name: "date order", mutate: func(r *FetchRequest) {
			r.Options.DateStart = &dateEnd
			r.Options.DateEnd = &dateStart
		}, supportsHistory: true},
		{name: "history", mutate: func(r *FetchRequest) {
			r.Options.DateStart = &dateStart
			r.Options.DateEnd = &dateEnd
		}, supportsHistory: false},
		{name: "layout", mutate: func(r *FetchRequest) { r.Output.Layout = "other" }, supportsHistory: true},
		{name: "explicit root", mutate: func(r *FetchRequest) { r.Output.Layout = "explicit" }, supportsHistory: true},
		{name: "explicit ok", mutate: func(r *FetchRequest) {
			r.Output.Layout = "explicit"
			r.Output.Root = &root
		}, supportsHistory: true},
	}
	for _, testCase := range cases {
		request := newRequest()
		testCase.mutate(request)
		validation := ValidateRequest(request, testCase.supportsHistory)
		if testCase.name == "explicit ok" {
			if validation != nil {
				t.Fatalf("%s 应合法: %v", testCase.name, validation)
			}
			continue
		}
		if validation == nil {
			t.Fatalf("%s 应被拒绝", testCase.name)
		}
	}
}

// TestComputeStatus 覆盖状态与退出码计算。
func TestComputeStatus(t *testing.T) {
	interfaceChanged := FailureInterfaceChanged
	internal := FailureInternal
	successItem := ItemResult{Status: StatusSuccess}
	existingItem := ItemResult{Status: StatusExisting}
	duplicateItem := ItemResult{Status: StatusDuplicate}
	failedInternal := ItemResult{Status: StatusFailed, FailureKind: &internal}
	failedInterface := ItemResult{Status: StatusFailed, FailureKind: &interfaceChanged}

	cases := []struct {
		name      string
		items     []ItemResult
		cancelled bool
		status    string
		exit      int
	}{
		{name: "empty", items: nil, status: RunFailed, exit: ExitFailed},
		{name: "success", items: []ItemResult{successItem, existingItem, duplicateItem}, status: RunSuccess, exit: ExitSuccess},
		{name: "partial", items: []ItemResult{successItem, failedInternal}, status: RunPartial, exit: ExitPartial},
		{name: "failed", items: []ItemResult{failedInternal}, status: RunFailed, exit: ExitFailed},
		{name: "interface", items: []ItemResult{failedInterface}, status: RunFailed, exit: ExitInterfaceChanged},
		{name: "mixed failed", items: []ItemResult{failedInterface, failedInternal}, status: RunFailed, exit: ExitFailed},
		{name: "cancelled", items: []ItemResult{successItem}, cancelled: true, status: RunCancelled, exit: ExitCancelled},
	}
	for _, testCase := range cases {
		status, exit := ComputeStatus(testCase.items, testCase.cancelled)
		if status != testCase.status || exit != testCase.exit {
			t.Fatalf("%s: got (%s,%d) want (%s,%d)", testCase.name, status, exit, testCase.status, testCase.exit)
		}
	}
}

// TestSummaryStatus 覆盖运行汇总状态计算。
func TestSummaryStatus(t *testing.T) {
	total := 2
	status, exit := SummaryStatus(1, 1, &total, map[string]int{}, false)
	if status != RunPartial || exit != ExitPartial {
		t.Fatalf("partial 计算错误: %s %d", status, exit)
	}
	status, exit = SummaryStatus(0, 1, nil, map[string]int{"interface_changed": 3}, false)
	if status != RunFailed || exit != ExitInterfaceChanged {
		t.Fatalf("interface_changed 计算错误: %s %d", status, exit)
	}
	status, exit = SummaryStatus(0, 0, nil, map[string]int{}, true)
	if status != RunCancelled || exit != ExitCancelled {
		t.Fatalf("cancelled 计算错误: %s %d", status, exit)
	}
}
