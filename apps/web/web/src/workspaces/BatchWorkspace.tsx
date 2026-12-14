import { useState } from 'react'
import { coordinateTemplateUrl, previewCoordinates } from '../api'
import { Modal } from '../components/Modal'
import type { BatchSettings, CoordinatePreview, FetchRequest, ResultRow, SourceInfo } from '../types'
import { clamp, dateRangeError, groupFailedCoordinates, newRequestId, subdirError } from '../utils'

interface BatchWorkspaceProps {
  source: SourceInfo | null
  settings: BatchSettings
  outputRoot: string
  busy: boolean
  rows: ResultRow[]
  onChange: (patch: Partial<BatchSettings>) => void
  onStart: (request: FetchRequest, totalPoints: number) => void
  onCancel: () => void
}

export function BatchWorkspace({ source, settings, outputRoot, busy, rows, onChange, onStart, onCancel }: BatchWorkspaceProps) {
  const [file, setFile] = useState<File | null>(null)
  const [preview, setPreview] = useState<CoordinatePreview | null>(null)
  const [previewing, setPreviewing] = useState(false)
  const [previewError, setPreviewError] = useState('')
  const [error, setError] = useState('')
  const [osmOpen, setOsmOpen] = useState(false)

  const failedCoordinates = groupFailedCoordinates(rows)

  const chooseFile = async (files: FileList | null) => {
    const selected = files?.[0]
    if (!selected) {
      return
    }
    const extension = selected.name.toLowerCase().split('.').pop() ?? ''
    if (extension !== 'csv' && extension !== 'zip') {
      setFile(null)
      setPreview(null)
      setPreviewError('仅支持 CSV 或 ZIP（Shapefile 请打包为 ZIP，包含 .shp/.shx/.dbf，可选 .prj）')
      return
    }
    setFile(selected)
    setPreview(null)
    setPreviewError('')
    setError('')
    setPreviewing(true)
    try {
      const data = await previewCoordinates(selected)
      setPreview(data)
    } catch (requestError) {
      setPreviewError(requestError instanceof Error ? requestError.message : '坐标文件解析失败')
    } finally {
      setPreviewing(false)
    }
  }

  const buildRequest = (): FetchRequest | null => {
    if (!source) {
      setError('数据源尚未加载')
      return null
    }
    if (!preview || preview.points.length === 0) {
      setError('请先上传并解析坐标文件')
      return null
    }
    const zoom = Math.round(Number(settings.zoom))
    if (!Number.isFinite(zoom) || zoom < 1 || zoom > 20) {
      setError('缩放级别必须在 1..20 之间')
      return null
    }
    const buffer = Math.round(Number(settings.buffer))
    if (!Number.isFinite(buffer) || buffer < 50 || buffer > 5000) {
      setError('缓冲区必须在 50..5000 米之间')
      return null
    }
    const concurrency = Math.round(Number(settings.concurrency))
    if (!Number.isFinite(concurrency) || concurrency < 1 || concurrency > 16) {
      setError('并发数必须在 1..16 之间')
      return null
    }
    const dateError = dateRangeError(settings.dateStart, settings.dateEnd, source.supports_history)
    if (dateError) {
      setError(dateError)
      return null
    }
    const outputError = subdirError(settings.subdir)
    if (outputError) {
      setError(outputError)
      return null
    }
    const subdir = settings.subdir.trim()
    const effectiveZoom = clamp(zoom, source.min_zoom, source.max_zoom)
    const points = preview.points.map((point, index) => ({
      id: point.id || point.name || `point_${index + 1}`,
      name: point.name || point.id || `point_${index + 1}`,
      lat: point.lat,
      lon: point.lon,
    }))
    return {
      schema_version: '1.0',
      request_id: newRequestId(),
      source: source.name,
      points,
      options: {
        zoom: effectiveZoom,
        buffer_radius_m: buffer,
        date_start: source.supports_history && settings.dateStart ? settings.dateStart : null,
        date_end: source.supports_history && settings.dateEnd ? settings.dateEnd : null,
        dedup: settings.dedup,
        coord_concurrency: concurrency,
      },
      output: {
        root: subdir || null,
        layout: subdir ? 'explicit' : 'auto',
      },
    }
  }

  const submit = () => {
    const request = buildRequest()
    if (!request) {
      return
    }
    if (source?.name === 'osm') {
      setOsmOpen(true)
      return
    }
    setError('')
    onStart(request, request.points.length)
  }

  const confirmOSM = () => {
    const request = buildRequest()
    if (!request) {
      setOsmOpen(false)
      return
    }
    setOsmOpen(false)
    setError('')
    onStart(request, request.points.length)
  }

  const findPoint = (pointId: string, name: string) => {
    if (!preview) {
      return null
    }
    return preview.points.find((point) => (pointId && point.id === pointId) || point.name === name) ?? null
  }

  return (
    <section className="workspace">
      <div className="card">
        <h2>坐标文件</h2>
        <div className="file-row">
          <input
            className="input file-input"
            type="file"
            accept=".csv,.zip"
            onChange={(event) => void chooseFile(event.target.files)}
          />
          <a className="btn btn-secondary" href={coordinateTemplateUrl()} download>
            下载 CSV 模板
          </a>
        </div>
        <div className="hint hint-muted">
          CSV 需包含 lat/lon 列，可选 name/id；Shapefile 必须打包为 ZIP（.shp/.shx/.dbf，可选 .prj）。
        </div>
        {file && (
          <div className="badge">
            已选择：{file.name}（{file.size} 字节）
          </div>
        )}
        {previewing && <div className="hint hint-muted">正在解析坐标文件…</div>}
        {previewError && <div className="form-error">{previewError}</div>}
        {preview && (
          <div className="hint hint-success">
            解析完成：共 {preview.total} 个坐标点，格式 {preview.format}
          </div>
        )}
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
          <label className="field">
            并发数
            <input
              className="input"
              type="number"
              min={1}
              max={16}
              value={settings.concurrency}
              onChange={(event) => onChange({ concurrency: Number(event.target.value) })}
            />
            <span className="field-note">1..16，同时处理的坐标点数量</span>
          </label>
          <label className="field">
            输出子目录
            <input
              className="input"
              value={settings.subdir}
              onChange={(event) => onChange({ subdir: event.target.value })}
              placeholder="batch"
            />
            <span className="field-note">输出根：{outputRoot}；留空写入输出根本身</span>
          </label>
        </div>
        <label className="checkbox">
          <input type="checkbox" checked={settings.dedup} onChange={(event) => onChange({ dedup: event.target.checked })} />
          去重（相同影像仅保留最早日期）
        </label>
      </div>

      {preview && (
        <div className="card">
          <h2>坐标点预览（前 100 行，共 {preview.total} 个）</h2>
          <div className="table-wrap preview-wrap">
            <table className="result-table">
              <thead>
                <tr>
                  <th>名称 / ID</th>
                  <th>纬度</th>
                  <th>经度</th>
                </tr>
              </thead>
              <tbody>
                {preview.points.slice(0, 100).map((point, index) => (
                  <tr key={`${point.id}-${point.name}-${index}`}>
                    <td>{point.name || point.id || `point_${index + 1}`}</td>
                    <td>{point.lat.toFixed(6)}</td>
                    <td>{point.lon.toFixed(6)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {preview.total > 100 && <div className="hint hint-muted">共 {preview.total} 个，仅显示前 100 行；提交时使用全部坐标。</div>}
        </div>
      )}

      {failedCoordinates.length > 0 && (
        <div className="card">
          <h2>失败坐标</h2>
          <ul className="failure-list">
            {failedCoordinates.map((group) => {
              const point = findPoint(group.pointId, group.name)
              return (
                <li key={group.key}>
                  <span className="failure-name">{group.name}</span>
                  {point && <span className="muted">（{point.lat.toFixed(6)}, {point.lon.toFixed(6)}）</span>}
                  <span className="badge badge-danger">
                    失败 {group.failed}/{group.total}
                  </span>
                  <span className="muted">{group.reasons.join('；')}</span>
                </li>
              )
            })}
          </ul>
        </div>
      )}

      {error && <div className="form-error">{error}</div>}

      <div className="actions">
        <button type="button" className="btn btn-primary" onClick={submit} disabled={busy || !source || !preview}>
          开始批量下载
        </button>
        <button type="button" className="btn btn-danger" onClick={onCancel} disabled={!busy}>
          取消任务
        </button>
      </div>

      {osmOpen && (
        <Modal
          title="OSM 批量下载确认"
          onClose={() => setOsmOpen(false)}
          footer={
            <>
              <span className="spacer" />
              <button type="button" className="btn btn-ghost" onClick={() => setOsmOpen(false)}>
                取消
              </button>
              <button type="button" className="btn btn-danger" onClick={confirmOSM}>
                仍要继续
              </button>
            </>
          }
        >
          <p>当前数据源为 OpenStreetMap（OSM 公共瓦片）。</p>
          <p>OSM 公共瓦片仅适合轻量、单点使用，批量下载可能被限流或封禁。批量任务建议改用 ESRI 或 Bing。</p>
          <p>确定继续使用 OSM 执行本次批量下载吗？</p>
        </Modal>
      )}
    </section>
  )
}
