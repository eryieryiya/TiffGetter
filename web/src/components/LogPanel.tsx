import { useEffect, useRef, useState } from 'react'
import type { LogEntry } from '../types'

interface LogPanelProps {
  entries: LogEntry[]
  onClear: () => void
}

export function LogPanel({ entries, onClear }: LogPanelProps) {
  const [autoScroll, setAutoScroll] = useState(true)
  const listRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    if (!autoScroll || !listRef.current) {
      return
    }
    listRef.current.scrollTop = listRef.current.scrollHeight
  }, [entries, autoScroll])

  const copyAll = () => {
    const text = entries
      .map((entry) => `[${entry.timestamp}] ${entry.level} ${entry.message}`)
      .join('\n')
    void navigator.clipboard.writeText(text)
  }

  return (
    <section className="log-panel">
      <div className="panel-header">
        <h3>日志</h3>
        <span className="spacer" />
        <label className="checkbox">
          <input type="checkbox" checked={autoScroll} onChange={(event) => setAutoScroll(event.target.checked)} />
          自动滚动
        </label>
        <button type="button" className="btn btn-ghost" onClick={copyAll}>
          复制日志
        </button>
        <button type="button" className="btn btn-ghost" onClick={onClear}>
          清空
        </button>
      </div>
      <div className="log-list" ref={listRef}>
        {entries.length === 0 && <div className="muted log-empty">等待任务日志…</div>}
        {entries.map((entry) => (
          <div key={`${entry.sequence}-${entry.timestamp}`} className={`log-line log-${entry.level.toLowerCase()}`}>
            <span className="log-time">{new Date(entry.timestamp).toLocaleTimeString('zh-CN', { hour12: false })}</span>
            <span className="log-level">{entry.level}</span>
            <span className="log-message">{entry.message}</span>
          </div>
        ))}
      </div>
    </section>
  )
}
