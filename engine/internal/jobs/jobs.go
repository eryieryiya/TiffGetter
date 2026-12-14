// Package jobs 提供单并发抓取任务模型、事件缓冲、SSE 订阅与取消。
package jobs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/sources"
)

// 任务状态。
const (
	StatusRunning   = "running"
	StatusSuccess   = "success"
	StatusPartial   = "partial"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// 事件缓冲区上限。
const maxBufferedEvents = 1000

// 任务不存在。
var ErrNotFound = errors.New("任务不存在")

// 已有任务正在运行。
var ErrBusy = errors.New("已有任务正在运行")

// 任务已结束。
var ErrNotRunning = errors.New("任务已结束")

// 管理器已关闭。
var ErrClosed = errors.New("任务管理器已关闭")

// InvalidRequestError 表示请求参数非法。
type InvalidRequestError struct {
	Message string
}

// Error 返回错误说明。
func (e *InvalidRequestError) Error() string {
	return e.Message
}

// Runner 执行一次抓取；由采集执行器实现。
type Runner interface {
	Fetch(ctx context.Context, req contract.FetchRequest, sink func(contract.Event)) (contract.FetchResult, error)
	OutputRoot(req contract.FetchRequest) string
}

// Job 是任务快照。
type Job struct {
	ID         string                `json:"id"`
	Status     string                `json:"status"`
	Request    contract.FetchRequest `json:"request"`
	Result     *contract.FetchResult `json:"result"`
	Error      string                `json:"error"`
	OutputRoot string                `json:"output_root"`
	CreatedAt  string                `json:"created_at"`
	StartedAt  string                `json:"started_at"`
	FinishedAt string                `json:"finished_at"`
	Cancelled  bool                  `json:"cancelled"`
}

// jobState 是任务内部状态。
type jobState struct {
	job      Job
	cancel   context.CancelFunc
	finished bool
	events   []contract.Event
	subs     map[chan contract.Event]struct{}
}

// Manager 管理同一时刻唯一运行的任务。
type Manager struct {
	mu        sync.Mutex
	runner    Runner
	jobs      map[string]*jobState
	current   *jobState
	latest    string
	parent    context.Context
	cancel    context.CancelFunc
	closed    bool
	counter   uint64
	waitGroup sync.WaitGroup
}

// NewManager 创建任务管理器。
//
// Args:
//
//	runner: 抓取执行器。
//
// Returns:
//
//	*Manager。
func NewManager(runner Runner) *Manager {
	parent, cancel := context.WithCancel(context.Background())
	return &Manager{
		runner: runner,
		jobs:   map[string]*jobState{},
		parent: parent,
		cancel: cancel,
	}
}

// Start 创建并启动任务。
//
// Args:
//
//	req: 抓取请求。
//
// Returns:
//
//	(jobID, error)；忙时返回 ErrBusy，参数错误返回 *InvalidRequestError。
func (m *Manager) Start(req contract.FetchRequest) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", ErrClosed
	}
	if m.current != nil && !m.current.finished {
		return "", ErrBusy
	}
	info, ok := sources.Info(req.Source)
	if !ok {
		return "", &InvalidRequestError{Message: fmt.Sprintf("未知数据源: %q", req.Source)}
	}
	if validation := contract.ValidateRequest(&req, info.SupportsHistory); validation != nil {
		return "", &InvalidRequestError{Message: validation.Message}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	jobID := m.newJobID()
	ctx, cancel := context.WithCancel(m.parent)
	state := &jobState{
		job: Job{
			ID:         jobID,
			Status:     StatusRunning,
			Request:    req,
			OutputRoot: m.runner.OutputRoot(req),
			CreatedAt:  now,
			StartedAt:  now,
		},
		cancel: cancel,
		events: make([]contract.Event, 0, 64),
		subs:   map[chan contract.Event]struct{}{},
	}
	m.jobs[jobID] = state
	m.current = state
	m.latest = jobID
	m.waitGroup.Add(1)
	go m.run(ctx, state, req)
	return jobID, nil
}

// Cancel 取消指定任务。
//
// Args:
//
//	jobID: 任务 ID。
//
// Returns:
//
//	ErrNotFound、ErrNotRunning 或 nil。
func (m *Manager) Cancel(jobID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.jobs[jobID]
	if !ok {
		return ErrNotFound
	}
	if state.finished {
		return ErrNotRunning
	}
	state.cancel()
	return nil
}

// Get 返回任务快照。
//
// Args:
//
//	jobID: 任务 ID。
//
// Returns:
//
//	(Job, 是否存在)。
func (m *Manager) Get(jobID string) (Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.jobs[jobID]
	if !ok {
		return Job{}, false
	}
	return state.job, true
}

// Latest 返回最近创建的任务快照。
//
// Returns:
//
//	(Job, 是否存在)。
func (m *Manager) Latest() (Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.jobs[m.latest]
	if !ok {
		return Job{}, false
	}
	return state.job, true
}

// Events 返回任务已缓冲的事件快照。
//
// Args:
//
//	jobID: 任务 ID。
//
// Returns:
//
//	(事件列表, 是否存在)。
func (m *Manager) Events(jobID string) ([]contract.Event, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.jobs[jobID]
	if !ok {
		return nil, false
	}
	return append([]contract.Event(nil), state.events...), true
}

// Subscribe 订阅任务事件并返回回放快照。
//
// Args:
//
//	jobID: 任务 ID。
//	from: 回放起始序号（含）；小于 0 表示只接收新事件。
//
// Returns:
//
//	(回放事件, 事件通道, 取消订阅函数, 是否存在)。
func (m *Manager) Subscribe(jobID string, from int) ([]contract.Event, <-chan contract.Event, func(), bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.jobs[jobID]
	if !ok {
		return nil, nil, func() {}, false
	}
	var replay []contract.Event
	if from >= 0 {
		for _, event := range state.events {
			if event.Sequence >= from {
				replay = append(replay, event)
			}
		}
	}
	channel := make(chan contract.Event, 256)
	if state.finished {
		close(channel)
		return replay, channel, func() {}, true
	}
	state.subs[channel] = struct{}{}
	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if _, exists := state.subs[channel]; exists {
				delete(state.subs, channel)
				close(channel)
			}
		})
	}
	return replay, channel, unsubscribe, true
}

// Close 取消当前任务并等待其结束。
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	if m.current != nil && !m.current.finished {
		m.current.cancel()
	}
	m.cancel()
	m.mu.Unlock()
	m.waitGroup.Wait()
}

// run 执行任务并落定结果。
//
// Args:
//
//	ctx: 任务上下文。
//	state: 任务状态。
//	req: 抓取请求。
func (m *Manager) run(ctx context.Context, state *jobState, req contract.FetchRequest) {
	defer m.waitGroup.Done()
	result, err := m.runner.Fetch(ctx, req, func(event contract.Event) {
		m.appendEvent(state, event)
	})
	m.mu.Lock()
	state.finished = true
	state.job.FinishedAt = time.Now().UTC().Format(time.RFC3339Nano)
	resultCopy := result
	state.job.Result = &resultCopy
	if err != nil {
		state.job.Error = err.Error()
	}
	switch {
	case ctx.Err() != nil || result.Status == contract.RunCancelled:
		state.job.Status = StatusCancelled
		state.job.Cancelled = true
	case err != nil:
		state.job.Status = StatusFailed
	case result.Status != "":
		state.job.Status = result.Status
	default:
		state.job.Status = StatusFailed
	}
	if m.current == state {
		m.current = nil
	}
	for channel := range state.subs {
		close(channel)
	}
	state.subs = map[chan contract.Event]struct{}{}
	m.mu.Unlock()
}

// appendEvent 缓冲并广播事件。
//
// Args:
//
//	state: 任务状态。
//	event: 事件。
func (m *Manager) appendEvent(state *jobState, event contract.Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if state.job.ID != "" {
		event.JobID = state.job.ID
	}
	if len(state.events) >= maxBufferedEvents {
		copy(state.events, state.events[len(state.events)-maxBufferedEvents+1:])
		state.events = state.events[:maxBufferedEvents-1]
	}
	state.events = append(state.events, event)
	for channel := range state.subs {
		select {
		case channel <- event:
		default:
		}
	}
}

// newJobID 生成递增任务 ID。
//
// Returns:
//
//	任务 ID。
func (m *Manager) newJobID() string {
	sequence := atomic.AddUint64(&m.counter, 1)
	return fmt.Sprintf("job-%d-%d", time.Now().UnixNano(), sequence)
}
