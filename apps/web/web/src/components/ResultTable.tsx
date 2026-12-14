import type { ResultRow } from '../types'
import { assetUrl, failureLabel, relativePath, statusLabel } from '../utils'

interface ResultTableProps {
  rows: ResultRow[]
  jobId: string | null
  outputRoot: string
  onShowFailure: (rows: ResultRow[]) => void
}

export function ResultTable({ rows, jobId, outputRoot, onShowFailure }: ResultTableProps) {
  if (rows.length === 0) {
    return <div className="empty">暂无结果。开始任务后，日期、状态、失败原因与下载入口会显示在这里。</div>
  }
  return (
    <div className="table-wrap">
      <table className="result-table">
        <thead>
          <tr>
            <th>日期 / 名称</th>
            <th>状态</th>
            <th>失败原因</th>
            <th>路径 / 下载</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => {
            const reason = failureLabel(row.kind) || row.detail || ''
            return (
              <tr key={row.key} className={`row-${row.status}`}>
                <td>
                  <div className="cell-main">{row.date || '—'}</div>
                  {row.pointName && <div className="cell-sub">{row.pointName}</div>}
                </td>
                <td>
                  <span className={`status status-${row.status}`}>{statusLabel(row.status)}</span>
                </td>
                <td>
                  <div className="reason">
                    <span className="reason-text">{reason || '—'}</span>
                    {row.status === 'failed' && (
                      <button type="button" className="btn btn-link" onClick={() => onShowFailure([row])}>
                        详情
                      </button>
                    )}
                  </div>
                </td>
                <td>
                  <div className="path">
                    {row.path ? <span className="path-text" title={row.path}>{relativePath(outputRoot, row.path)}</span> : <span className="muted">—</span>}
                    <span className="downloads">
                      {row.png && jobId && (
                        <a className="btn btn-link" href={assetUrl(jobId, outputRoot, row.png)} download>
                          PNG
                        </a>
                      )}
                      {row.tif && jobId && (
                        <a className="btn btn-link" href={assetUrl(jobId, outputRoot, row.tif)} download>
                          GeoTIFF
                        </a>
                      )}
                      {row.metadata && jobId && (
                        <a className="btn btn-link" href={assetUrl(jobId, outputRoot, row.metadata)} download>
                          metadata
                        </a>
                      )}
                    </span>
                  </div>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
