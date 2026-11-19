package executor

import (
	"sync"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/tiles"
)

// hashState 保存单个坐标点的去重索引。
type hashState struct {
	byteHashes map[string]struct{}
	dhashes    map[tiles.DHash]struct{}
	probe      map[string]tiles.DHash
}

// newHashState 创建空去重索引。
//
// Returns:
//
//	*hashState。
func newHashState() *hashState {
	return &hashState{
		byteHashes: map[string]struct{}{},
		dhashes:    map[tiles.DHash]struct{}{},
		probe:      map[string]tiles.DHash{},
	}
}

// isDuplicate 判定 MD5 或 dHash 是否命中历史记录。
//
// Args:
//
//	md5: 整图 MD5。
//	dhash: 整图 dHash。
//	threshold: dHash 汉明距阈值。
//
// Returns:
//
//	True 表示重复。
func (s *hashState) isDuplicate(md5 string, dhash tiles.DHash, threshold int) bool {
	if md5 != "" {
		if _, ok := s.byteHashes[md5]; ok {
			return true
		}
	}
	for known := range s.dhashes {
		if tiles.Hamming(dhash, known) <= threshold {
			return true
		}
	}
	return false
}

// add 把哈希登记到去重索引。
//
// Args:
//
//	md5: 整图 MD5；空字符串表示跳过。
//	dhash: 整图 dHash；nil 表示跳过。
func (s *hashState) add(md5 string, dhash *tiles.DHash) {
	if md5 != "" {
		s.byteHashes[md5] = struct{}{}
	}
	if dhash != nil {
		s.dhashes[*dhash] = struct{}{}
	}
}

// emitter 生成带 job_id/sequence/timestamp 的契约事件。
type emitter struct {
	jobID    string
	sink     func(contract.Event)
	now      func() time.Time
	mu       sync.Mutex
	sinkMu   sync.Mutex
	sequence int
}

// newEmitter 创建事件发送器。
//
// Args:
//
//	jobID: 任务 ID。
//	sink: 事件接收函数，可为 nil。
//	now: 时间函数。
//
// Returns:
//
//	*emitter。
func newEmitter(jobID string, sink func(contract.Event), now func() time.Time) *emitter {
	return &emitter{jobID: jobID, sink: sink, now: now}
}

// emit 构造并发送一个事件。
//
// Args:
//
//	eventType: 事件类型。
//	item: 事件负载。
func (e *emitter) emit(eventType string, item map[string]any) {
	if e == nil || e.sink == nil {
		return
	}
	e.mu.Lock()
	e.sequence++
	sequence := e.sequence
	e.mu.Unlock()
	event := contract.Event{
		Type:          eventType,
		SchemaVersion: contract.SchemaVersion,
		JobID:         e.jobID,
		Sequence:      sequence,
		Timestamp:     e.now().UTC().Format(time.RFC3339Nano),
		Item:          item,
	}
	e.sinkMu.Lock()
	e.sink(event)
	e.sinkMu.Unlock()
}

// logEvent 发送一条日志事件。
//
// Args:
//
//	level: 日志级别。
//	message: 日志内容。
func (e *emitter) logEvent(level string, message string) {
	e.emit("log", map[string]any{
		"level":   level,
		"message": message,
		"logger":  "tiffgetter.executor",
	})
}
