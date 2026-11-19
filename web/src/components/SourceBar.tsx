import type { SourceInfo } from '../types'

interface SourceBarProps {
  sources: SourceInfo[]
  current: SourceInfo | null
  onChange: (name: string) => void
}

export function SourceBar({ sources, current, onChange }: SourceBarProps) {
  return (
    <section className="source-bar">
      <label className="field-inline">
        数据源
        <select className="input source-select" value={current?.name ?? ''} onChange={(event) => onChange(event.target.value)}>
          {sources.map((source) => (
            <option key={source.name} value={source.name}>
              {source.display_name}
            </option>
          ))}
        </select>
      </label>
      {current && (
        <>
          <span className="badge">版权：{current.attribution}</span>
          <span className="badge">并发上限：{current.max_concurrency}</span>
          {current.experimental && <span className="badge badge-warning">实验性数据源，接口可能失效</span>}
          <span className="badge">zoom {current.min_zoom}..{current.max_zoom}</span>
          {current.usage_note && (
            <span className={`source-note ${current.name === 'osm' || current.name === 'google' ? 'source-note-warn' : ''}`}>
              注意：{current.usage_note}
            </span>
          )}
        </>
      )}
    </section>
  )
}
