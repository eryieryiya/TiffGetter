package jobs

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
)

// fakeRunner 是任务管理器测试使用的假执行器。
type fakeRunner struct {
	events  []contract.Event
	result  contract.FetchResult
	err     error
	block   chan struct{}
	started chan struct{}
	once    sync.Once
	root    string
}

// Fetch 发送预置事件并返回预置结果。
//
// Args:
//
//	ctx: 取消上下文。
//	req: 抓取请求。
//	sink: 事件接收函数。
//
// Returns:
//
//	(FetchResult, error)。
func (f *fakeRunner) Fetch(ctx context.Context, req contract.FetchRequest, sink func(contract.Event)) (contract.FetchResult, error) {
	f.once.Do(func() {
		if f.started != nil {
			close(f.started)
		}
	})
	for _, event := range f.events {
		sink(event)
	}
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return cancelledResult(), nil
		}
	}
	if ctx.Err() != nil {
		return cancelledResult(), nil
	}
	return f.result, f.err
}

// OutputRoot 返回预置输出根目录。
//
// Args:
//
//	req: 抓取请求。
//
// Returns:
//
//	输出根目录。
func (f *fakeRunner) OutputRoot(req contract.FetchRequest) string {
	return f.root
}

// cancelledResult 构造取消结果。
//
// Returns:
//
//	FetchResult。
func cancelledResult() contract.FetchResult {
	return contract.FetchResult{
		SchemaVersion: contract.SchemaVersion,
		Status:        contract.RunCancelled,
		ExitCode:      contract.ExitCancelled,
		Items:         []contract.ItemResult{},
		Diagnostics:   contract.NewDiagnostics(),
	}
}

// validRequest 返回可通过的抓取请求。
//
// Returns:
//
//	FetchRequest。
func validRequest() contract.FetchRequest {
	return contract.FetchRequest{
		SchemaVersion: contract.SchemaVersion,
		RequestID:     "req-jobs-1",
		Source:        "esri",
		Points:        []contract.Point{{ID: "p1", Name: "P1", Lat: 35.0, Lon: 139.0}},
		Options:       contract.FetchOptions{Zoom: 10, BufferRadiusM: 100, CoordConcurrency: 1},
		Output:        contract.OutputOptions{Layout: "auto"},
	}
}

// waitStatus 等待任务进入指定状态。
//
// Args:
//
//	t: 测试。
//	manager: 任务管理器。
//	jobID: 任务 ID。
//	want: 期望状态。
//
// Returns:
//
//	任务快照。
func waitStatus(t *testing.T, manager *Manager, jobID string, want string) Job {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		job, ok := manager.Get(jobID)
		if ok && job.Status == want {
			return job
		}
		time.Sleep(5 * time.Millisecond)
	}
	job, _ := manager.Get(jobID)
	t.Fatalf("任务 %s 未进入状态 %s，当前为 %s", jobID, want, job.Status)
	return job
}

// TestManagerStartBusy 校验同一时刻仅允许一个任务。
func TestManagerStartBusy(t *testing.T) {
	runner := &fakeRunner{
		block:   make(chan struct{}),
		result:  contract.FetchResult{Status: contract.RunSuccess, ExitCode: contract.ExitSuccess, Items: []contract.ItemResult{}},
		root:    "out",
		started: make(chan struct{}),
	}
	manager := NewManager(runner)
	defer manager.Close()
	jobID, err := manager.Start(validRequest())
	if err != nil {
		t.Fatalf("启动任务失败: %v", err)
	}
	<-runner.started
	if _, err := manager.Start(validRequest()); !errors.Is(err, ErrBusy) {
		t.Fatalf("第二个任务应返回 ErrBusy，实际 %v", err)
	}
	if err := manager.Cancel(jobID); err != nil {
		t.Fatalf("取消任务失败: %v", err)
	}
	job := waitStatus(t, manager, jobID, StatusCancelled)
	if job.Result == nil || job.Result.ExitCode != contract.ExitCancelled {
		t.Fatalf("取消结果错误: %+v", job.Result)
	}
	close(runner.block)
	secondID, err := manager.Start(validRequest())
	if err != nil {
		t.Fatalf("取消后再次启动失败: %v", err)
	}
	second := waitStatus(t, manager, secondID, StatusSuccess)
	if second.Result == nil || second.Result.ExitCode != contract.ExitSuccess {
		t.Fatalf("第二个任务结果错误: %+v", second.Result)
	}
}

// TestManagerEventsBuffer 校验事件缓冲仅保留最近 1000 条。
func TestManagerEventsBuffer(t *testing.T) {
	events := make([]contract.Event, 0, 1200)
	for index := 1; index <= 1200; index++ {
		events = append(events, contract.Event{
			Type:          "log",
			SchemaVersion: contract.SchemaVersion,
			Sequence:      index,
			Item:          map[string]any{"message": "event"},
		})
	}
	runner := &fakeRunner{
		events: events,
		result: contract.FetchResult{Status: contract.RunSuccess, ExitCode: contract.ExitSuccess, Items: []contract.ItemResult{}},
	}
	manager := NewManager(runner)
	defer manager.Close()
	jobID, err := manager.Start(validRequest())
	if err != nil {
		t.Fatalf("启动任务失败: %v", err)
	}
	waitStatus(t, manager, jobID, StatusSuccess)
	buffered, ok := manager.Events(jobID)
	if !ok {
		t.Fatalf("任务事件不存在")
	}
	if len(buffered) != maxBufferedEvents {
		t.Fatalf("缓冲事件数量错误: %d", len(buffered))
	}
	if buffered[0].Sequence != 201 || buffered[len(buffered)-1].Sequence != 1200 {
		t.Fatalf("缓冲事件序号错误: %d ~ %d", buffered[0].Sequence, buffered[len(buffered)-1].Sequence)
	}
	if buffered[len(buffered)-1].JobID != jobID {
		t.Fatalf("事件 job_id 未覆盖: %s", buffered[len(buffered)-1].JobID)
	}
}

// TestManagerSubscribeReplay 校验事件回放语义。
func TestManagerSubscribeReplay(t *testing.T) {
	events := make([]contract.Event, 0, 5)
	for index := 1; index <= 5; index++ {
		events = append(events, contract.Event{
			Type:          "progress",
			SchemaVersion: contract.SchemaVersion,
			Sequence:      index,
			Item:          map[string]any{"current": index},
		})
	}
	runner := &fakeRunner{
		events: events,
		result: contract.FetchResult{Status: contract.RunSuccess, ExitCode: contract.ExitSuccess, Items: []contract.ItemResult{}},
	}
	manager := NewManager(runner)
	defer manager.Close()
	jobID, err := manager.Start(validRequest())
	if err != nil {
		t.Fatalf("启动任务失败: %v", err)
	}
	waitStatus(t, manager, jobID, StatusSuccess)
	replay, channel, unsubscribe, ok := manager.Subscribe(jobID, 2)
	defer unsubscribe()
	if !ok {
		t.Fatalf("任务不存在")
	}
	if len(replay) != 4 || replay[0].Sequence != 2 || replay[3].Sequence != 5 {
		t.Fatalf("回放事件错误: %+v", replay)
	}
	if _, open := <-channel; open {
		t.Fatalf("已完成任务的订阅通道应关闭")
	}
	emptyReplay, emptyChannel, emptyCancel, ok := manager.Subscribe(jobID, -1)
	defer emptyCancel()
	if !ok || len(emptyReplay) != 0 {
		t.Fatalf("from=-1 不应回放: %+v", emptyReplay)
	}
	if _, open := <-emptyChannel; open {
		t.Fatalf("已完成任务的订阅通道应关闭")
	}
}

// TestManagerCancel 校验取消与错误语义。
func TestManagerCancel(t *testing.T) {
	runner := &fakeRunner{block: make(chan struct{}), started: make(chan struct{})}
	manager := NewManager(runner)
	defer manager.Close()
	jobID, err := manager.Start(validRequest())
	if err != nil {
		t.Fatalf("启动任务失败: %v", err)
	}
	<-runner.started
	if err := manager.Cancel(jobID); err != nil {
		t.Fatalf("取消任务失败: %v", err)
	}
	job := waitStatus(t, manager, jobID, StatusCancelled)
	if !job.Cancelled || job.Result == nil || job.Result.ExitCode != contract.ExitCancelled {
		t.Fatalf("取消状态错误: %+v", job)
	}
	if err := manager.Cancel(jobID); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("重复取消应返回 ErrNotRunning，实际 %v", err)
	}
	if err := manager.Cancel("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未知任务应返回 ErrNotFound，实际 %v", err)
	}
}

// TestManagerInvalidRequest 校验非法请求。
func TestManagerInvalidRequest(t *testing.T) {
	manager := NewManager(&fakeRunner{})
	defer manager.Close()
	_, err := manager.Start(contract.FetchRequest{})
	var invalid *InvalidRequestError
	if !errors.As(err, &invalid) {
		t.Fatalf("非法请求应返回 *InvalidRequestError，实际 %v", err)
	}
}

// TestManagerCloseCancelsRunning 校验关闭时取消运行中任务。
func TestManagerCloseCancelsRunning(t *testing.T) {
	runner := &fakeRunner{block: make(chan struct{}), started: make(chan struct{})}
	manager := NewManager(runner)
	jobID, err := manager.Start(validRequest())
	if err != nil {
		t.Fatalf("启动任务失败: %v", err)
	}
	<-runner.started
	manager.Close()
	job, ok := manager.Get(jobID)
	if !ok || job.Status != StatusCancelled {
		t.Fatalf("关闭后任务状态错误: %+v", job)
	}
}
