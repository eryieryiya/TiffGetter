import { useState } from 'react'
import { runCleanup, scanCleanup } from '../api'
import { Modal } from '../components/Modal'
import type { CleanupResult, Residual } from '../types'
import { formatMTime, formatSize, relativePath } from '../utils'

interface CleanupWorkspaceProps {
  tempOnly: boolean
  onTempOnlyChange: (value: boolean) => void
}

function kindLabel(kind: string): string {
  if (kind === 'temp_tiles') {
    return '临时瓦片目录'
  }
  if (kind === 'historical_date') {
    return '历史日期目录'
  }
  return kind
}

export function CleanupWorkspace({ tempOnly, onTempOnlyChange }: CleanupWorkspaceProps) {
  const [items, setItems] = useState<Residual[]>([])
  const [root, setRoot] = useState('')
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [loading, setLoading] = useState(false)
  const [message, setMessage] = useState('')
  const [result, setResult] = useState<CleanupResult | null>(null)
  const [confirmOpen, setConfirmOpen] = useState(false)

  const eligible = (item: Residual) => !item.active && (!tempOnly || item.kind === 'temp_tiles')

  const refresh = async (keepResult: boolean) => {
    setLoading(true)
    setMessage('')
    try {
      const data = await scanCleanup()
      setItems(data.items)
      setRoot(data.root)
      if (!keepResult) {
        setResult(null)
      }
      setSelected((previous) => {
        const next = new Set<string>()
        data.items.forEach((item) => {
          if (eligible(item) && previous.has(item.path)) {
            next.add(item.path)
          }
        })
        return next
      })
      if (data.items.length === 0) {
        setMessage('没有可清理条目')
      }
    } catch (requestError) {
      setMessage(requestError instanceof Error ? requestError.message : '扫描失败')
    } finally {
      setLoading(false)
    }
  }

  const scan = () => {
    void refresh(false)
  }

  const toggle = (item: Residual) => {
    if (!eligible(item)) {
      return
    }
    setSelected((previous) => {
      const next = new Set(previous)
      if (next.has(item.path)) {
        next.delete(item.path)
      } else {
        next.add(item.path)
      }
      return next
    })
  }

  const selectAll = () => {
    setSelected(new Set(items.filter(eligible).map((item) => item.path)))
  }

  const invert = () => {
    setSelected((previous) => {
      const next = new Set<string>()
      items.forEach((item) => {
        if (eligible(item) && !previous.has(item.path)) {
          next.add(item.path)
        }
      })
      return next
    })
  }

  const requestExecution = () => {
    const paths = items.filter((item) => eligible(item) && selected.has(item.path)).map((item) => item.path)
    if (paths.length === 0) {
      setMessage('未勾选任何可清理条目')
      return
    }
    setMessage('')
    setConfirmOpen(true)
  }

  const execute = async () => {
    const paths = items.filter((item) => eligible(item) && selected.has(item.path)).map((item) => item.path)
    setConfirmOpen(false)
    if (paths.length === 0) {
      setMessage('未勾选任何可清理条目')
      return
    }
    setLoading(true)
    try {
      const data = await runCleanup(paths, tempOnly)
      setResult(data)
      setSelected(new Set())
      await refresh(true)
      setMessage(`清理完成：成功 ${data.deleted.length}，跳过 ${data.skipped.length}，失败 ${data.failed.length}`)
    } catch (requestError) {
      setMessage(requestError instanceof Error ? requestError.message : '清理失败')
    } finally {
      setLoading(false)
    }
  }

  const selectedItems = items.filter((item) => eligible(item) && selected.has(item.path))
  const totalSize = items.reduce((total, item) => total + item.size_bytes, 0)

  return (
    <section className="workspace">
      <div className="card">
        <div className="panel-header">
          <h2>清理与维护</h2>
          <span className="spacer" />
          <button type="button" className="btn btn-secondary" onClick={scan} disabled={loading}>
            扫描残留
          </button>
          <button type="button" className="btn btn-ghost" onClick={selectAll} disabled={items.length === 0}>
            全选
          </button>
          <button type="button" className="btn btn-ghost" onClick={invert} disabled={items.length === 0}>
            反选
          </button>
          <button type="button" className="btn btn-danger" onClick={requestExecution} disabled={loading || items.length === 0}>
            执行清理（按勾选）
          </button>
        </div>
        <div className="cleanup-toolbar">
          <label className="checkbox">
            <input type="checkbox" checked={tempOnly} onChange={(event) => onTempOnlyChange(event.target.checked)} />
            仅清临时瓦片
          </label>
          <span className="badge">输出根：{root || '扫描后显示'}</span>
          <span className="badge">共 {items.length} 项 / {formatSize(totalSize)}</span>
          <span className="badge">已勾选 {selectedItems.length} 项</span>
        </div>
        <div className="hint hint-muted">
          扫描临时瓦片目录 (temp_tiles_*) 与历史日期目录。使用中的临时目录不可勾选，执行前会再次确认。
        </div>
        {message && <div className="hint hint-muted">{message}</div>}

        {items.length > 0 && (
          <div className="table-wrap cleanup-wrap">
            <table className="result-table">
              <thead>
                <tr>
                  <th>勾选</th>
                  <th>类型</th>
                  <th>状态</th>
                  <th>大小</th>
                  <th>修改时间</th>
                  <th>路径</th>
                </tr>
              </thead>
              <tbody>
                {items.map((item) => (
                  <tr key={item.path} className={item.active ? 'row-active' : ''}>
                    <td>
                      <input
                        type="checkbox"
                        checked={selected.has(item.path)}
                        disabled={!eligible(item)}
                        onChange={() => toggle(item)}
                      />
                    </td>
                    <td>{kindLabel(item.kind)}</td>
                    <td>
                      <span className={`status ${item.active ? 'status-running' : 'status-success'}`}>
                        {item.active ? '使用中' : '可清理'}
                      </span>
                    </td>
                    <td>{formatSize(item.size_bytes)}</td>
                    <td>{formatMTime(item.mtime)}</td>
                    <td>
                      <span className="path-text" title={item.path}>{relativePath(root, item.path)}</span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {result && (
        <div className="card">
          <h2>清理结果</h2>
          <div className="cleanup-result-grid">
            <div>
              <div className="result-label">已删除</div>
              <div className="result-value">{result.deleted.length}</div>
              <ul className="result-paths">
                {result.deleted.map((path) => (
                  <li key={path}>{relativePath(root, path)}</li>
                ))}
              </ul>
            </div>
            <div>
              <div className="result-label">已跳过</div>
              <div className="result-value">{result.skipped.length}</div>
              <ul className="result-paths">
                {result.skipped.map((path) => (
                  <li key={path}>{relativePath(root, path)}</li>
                ))}
              </ul>
            </div>
            <div>
              <div className="result-label">失败</div>
              <div className="result-value">{result.failed.length}</div>
              <ul className="result-paths">
                {result.failed.map((failure) => (
                  <li key={failure.path}>
                    {relativePath(root, failure.path)}：{failure.error}
                  </li>
                ))}
              </ul>
            </div>
          </div>
        </div>
      )}

      {confirmOpen && (
        <Modal
          title="确认清理"
          onClose={() => setConfirmOpen(false)}
          footer={
            <>
              <span className="spacer" />
              <button type="button" className="btn btn-ghost" onClick={() => setConfirmOpen(false)}>
                取消
              </button>
              <button type="button" className="btn btn-danger" onClick={() => void execute()}>
                确认删除
              </button>
            </>
          }
        >
          <p>将永久删除 {selectedItems.length} 个目录：</p>
          {tempOnly && <p className="muted">当前启用“仅清临时瓦片”，非临时任务目录会被跳过。</p>}
          <ul className="result-paths">
            {selectedItems.slice(0, 20).map((item) => (
              <li key={item.path}>{relativePath(root, item.path)}</li>
            ))}
          </ul>
          {selectedItems.length > 20 && <p className="muted">还有 {selectedItems.length - 20} 项…</p>}
        </Modal>
      )}
    </section>
  )
}
