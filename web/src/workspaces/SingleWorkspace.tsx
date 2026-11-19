import { useState } from 'react'
import { MapPicker } from '../components/MapPicker'
import type { FetchRequest, SingleSettings, SourceInfo } from '../types'
import { clamp, dateRangeError, newRequestId, subdirError } from '../utils'

interface SingleWorkspaceProps {
  source: SourceInfo | null
  settings: SingleSettings
  outputRoot: string
  busy: boolean
  onChange: (patch: Partial<SingleSettings>) => void
  onStart: (request: FetchRequest, totalPoints: number) => void
  onCancel: () => void
}

interface CoordinateState {
  valid: boolean
  text: string
  tone: 'muted' | 'success' | 'danger'
}

function coordinateState(latText: string, lonText: string): CoordinateState {
  const latValue = latText.trim()
  const lonValue = lonText.trim()
  if (!latValue && !lonValue) {
    return { valid: false, text: '请填入纬度和经度', tone: 'muted' }
  }
  const lat = Number(latValue)
  const lon = Number(lonValue)
  const reasons: string[] = []
  if (!latValue) {
    reasons.push('lat 为空')
  } else if (!Number.isFinite(lat) || lat < -90 || lat > 90) {
    reasons.push('lat 越界或非数字')
  }
  if (!lonValue) {
    reasons.push('lon 为空')
  } else if (!Number.isFinite(lon) || lon < -180 || lon > 180) {
    reasons.push('lon 越界或非数字')
  }
  if (reasons.length > 0) {
    return { valid: false, text: `坐标不合法：${reasons.join(' / ')}`, tone: 'danger' }
  }
  return { valid: true, text: '坐标合法', tone: 'success' }
}

export function SingleWorkspace({ source, settings, outputRoot, busy, onChange, onStart, onCancel }: SingleWorkspaceProps) {
  const [error, setError] = useState('')
  const [mapOpen, setMapOpen] = useState(false)
  const hint = coordinateState(settings.lat, settings.lon)

  const pasteCoordinate = async () => {
    try {
      const text = await navigator.clipboard.readText()
      const match = text.trim().match(/^(-?\d+(?:\.\d+)?)[,\s]+(-?\d+(?:\.\d+)?)$/)
      if (!match) {
        setError('剪贴板内容不是“纬度,经度”格式')
        return
      }
      const lat = Number(match[1])
      const lon = Number(match[2])
      if (!Number.isFinite(lat) || !Number.isFinite(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180) {
        setError('剪贴板坐标越界')
        return
      }
      onChange({ lat: lat.toFixed(6), lon: lon.toFixed(6) })
      setError('')
    } catch {
      setError('无法读取剪贴板')
    }
  }

  const start = () => {
    if (!source) {
      setError('数据源尚未加载')
      return
    }
    if (!hint.valid) {
      setError(hint.text)
      return
    }
    const lat = Number(settings.lat)
    const lon = Number(settings.lon)
    const zoom = Math.round(Number(settings.zoom))
    if (!Number.isFinite(zoom) || zoom < 1 || zoom > 20) {
      setError('缩放级别必须在 1..20 之间')
      return
    }
    const buffer = Math.round(Number(settings.buffer))
    if (!Number.isFinite(buffer) || buffer < 50 || buffer > 5000) {
      setError('缓冲区必须在 50..5000 米之间')
      return
    }
    const dateError = dateRangeError(settings.dateStart, settings.dateEnd, source.supports_history)
    if (dateError) {
      setError(dateError)
      return
    }
    const outputError = subdirError(settings.subdir)
    if (outputError) {
      setError(outputError)
      return
    }
    const effectiveZoom = clamp(zoom, source.min_zoom, source.max_zoom)
    const subdir = settings.subdir.trim()
    const request: FetchRequest = {
      schema_version: '1.0',
      request_id: newRequestId(),
      source: source.name,
      points: [
        {
          id: 'single',
          name: `${lat.toFixed(6)}, ${lon.toFixed(6)}`,
          lat,
          lon,
        },
      ],
      options: {
        zoom: effectiveZoom,
        buffer_radius_m: buffer,
        date_start: source.supports_history && settings.dateStart ? settings.dateStart : null,
        date_end: source.supports_history && settings.dateEnd ? settings.dateEnd : null,
        dedup: settings.dedup,
        coord_concurrency: 1,
      },
      output: {
        root: subdir || null,
        layout: subdir ? 'explicit' : 'auto',
      },
    }
    setError('')
    onStart(request, 1)
  }

  const initialLat = Number(settings.lat)
  const initialLon = Number(settings.lon)

  return (
    <section className="workspace">
      <div className="grid-2">
        <div className="card">
          <h2>坐标</h2>
          <div className="form-grid">
            <label className="field">
              纬度
              <input
                className="input"
                value={settings.lat}
                onChange={(event) => onChange({ lat: event.target.value })}
                placeholder="35.6586"
                inputMode="decimal"
              />
            </label>
            <label className="field">
              经度
              <input
                className="input"
                value={settings.lon}
                onChange={(event) => onChange({ lon: event.target.value })}
                placeholder="139.7454"
                inputMode="decimal"
              />
            </label>
          </div>
          <div className={`hint hint-${hint.tone}`}>{hint.text}</div>
          <div className="button-row">
            <button type="button" className="btn btn-secondary" onClick={() => setMapOpen(true)}>
              在地图上选点
            </button>
            <button type="button" className="btn btn-ghost" onClick={() => void pasteCoordinate()}>
              粘贴坐标
            </button>
          </div>
        </div>

        <div className="card">
          <h2>参数</h2>
          <div className="form-grid">
            <label className="field">
              缩放级别
              <input
                className="input"
                type="number"
                min={source?.min_zoom ?? 1}
                max={source?.max_zoom ?? 20}
                value={settings.zoom}
                onChange={(event) => onChange({ zoom: Number(event.target.value) })}
              />
              {source && <span className="field-note">源范围 {source.min_zoom}..{source.max_zoom}，超出将截断</span>}
            </label>
            <label className="field">
              缓冲区（米）
              <input
                className="input"
                type="number"
                min={50}
                max={5000}
                step={50}
                value={settings.buffer}
                onChange={(event) => onChange({ buffer: Number(event.target.value) })}
              />
              <span className="field-note">中心到边缘半径 50..5000</span>
            </label>
            <label className="field">
              起始日期
              <input
                className="input"
                type="date"
                value={settings.dateStart}
                disabled={!source?.supports_history}
                onChange={(event) => onChange({ dateStart: event.target.value })}
              />
            </label>
            <label className="field">
              截止日期
              <input
                className="input"
                type="date"
                value={settings.dateEnd}
                disabled={!source?.supports_history}
                onChange={(event) => onChange({ dateEnd: event.target.value })}
              />
              {source && !source.supports_history && <span className="field-note">该数据源不支持历史日期</span>}
            </label>
          </div>
          <label className="checkbox">
            <input type="checkbox" checked={settings.dedup} onChange={(event) => onChange({ dedup: event.target.checked })} />
            去重（相同影像仅保留最早日期）
          </label>
        </div>
      </div>

      <div className="card">
        <h2>输出</h2>
        <div className="form-grid">
          <label className="field">
            输出子目录
            <input
              className="input"
              value={settings.subdir}
              onChange={(event) => onChange({ subdir: event.target.value })}
              placeholder="historical"
            />
            <span className="field-note">服务器输出根：{outputRoot}；留空写入输出根本身</span>
          </label>
          <label className="field">
            预览路径
            <div className="path-preview">{outputRoot}/{settings.subdir || ''}</div>
          </label>
        </div>
      </div>

      {error && <div className="form-error">{error}</div>}

      <div className="actions">
        <button type="button" className="btn btn-primary" onClick={start} disabled={busy || !source}>
          开始获取
        </button>
        <button type="button" className="btn btn-danger" onClick={onCancel} disabled={!busy}>
          取消任务
        </button>
      </div>

      {mapOpen && (
        <MapPicker
          initialLat={Number.isFinite(initialLat) && initialLat >= -90 && initialLat <= 90 ? initialLat : 35.6586}
          initialLon={Number.isFinite(initialLon) && initialLon >= -180 && initialLon <= 180 ? initialLon : 139.7454}
          onClose={() => setMapOpen(false)}
          onConfirm={(lat, lon) => {
            onChange({ lat: lat.toFixed(6), lon: lon.toFixed(6) })
            setMapOpen(false)
          }}
        />
      )}
    </section>
  )
}
