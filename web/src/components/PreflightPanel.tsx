import type { Preflight } from '../types'

interface PreflightPanelProps {
  preflight: Preflight | null
}

export function PreflightPanel({ preflight }: PreflightPanelProps) {
  if (!preflight) {
    return (
      <section className="preflight">
        <span className="muted">预检中…</span>
      </section>
    )
  }
  return (
    <section className="preflight">
      <div className="preflight-row">
        <span className={`badge ${preflight.output_writable ? 'badge-success' : 'badge-danger'}`}>
          输出根{preflight.output_writable ? '可写' : '不可写'}
        </span>
        <span className="badge">输出根：{preflight.output_root}</span>
        <span className={`badge ${preflight.python.available ? 'badge-success' : 'badge-danger'}`}>
          Python {preflight.python.available ? '可用' : '缺失'}
        </span>
        <span className={`badge ${preflight.python.rasterio ? 'badge-success' : 'badge-warning'}`}>
          rasterio {preflight.python.rasterio ? '可用' : '缺失'}
        </span>
        <span className={`badge ${preflight.contract.available ? 'badge-success' : 'badge-warning'}`}>
          契约 {preflight.contract.available ? '可用' : '缺失'}
        </span>
        <span className={`badge ${preflight.proxy.detected ? 'badge-warning' : ''}`}>
          代理 {preflight.proxy.detected ? preflight.proxy.variables.join(' / ') : '未设置'}
        </span>
      </div>
      {preflight.hints.length > 0 && (
        <ul className="preflight-hints">
          {preflight.hints.map((hint) => (
            <li key={hint}>{hint}</li>
          ))}
        </ul>
      )}
    </section>
  )
}
