import type {
  BannerState,
  FailedCoordinate,
  ItemResult,
  ResultRow,
  RunSummary,
  Sample,
  SourceInfo,
} from './types'

const FAILURE_LABELS: Record<string, string> = {
  no_releases: '无可用版本',
  out_of_range: '范围越界',
  network: '网络错误',
  timeout: '请求超时',
  tls: 'TLS 证书错误',
  http_error: 'HTTP 错误',
  forbidden: '访问被拒绝 (403)',
  rate_limited: '请求过多 (429)',
  server: '服务端错误 (5xx)',
  blocked: '服务商拦截',
  invalid_content: '响应内容无效',
  incomplete_tiles: '瓦片不完整',
  interface_changed: '外部接口已变更',
  internal: '内部错误',
  cancelled: '已取消',
}

const STATUS_LABELS: Record<string, string> = {
  success: '成功',
  existing: '已存在',
  duplicate: '重复',
  failed: '失败',
  running: '运行中',
  partial: '部分失败',
  cancelled: '已取消',
}

export function clamp(value: number, min: number, max: number): number {
  if (value < min) {
    return min
  }
  if (value > max) {
    return max
  }
  return value
}

export function formatSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return '0 B'
  }
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let value = bytes
  let index = 0
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024
    index += 1
  }
  const digits = value >= 100 || index === 0 ? 0 : 1
  return `${value.toFixed(digits)} ${units[index]}`
}

export function formatMTime(mtime: number): string {
  if (!Number.isFinite(mtime) || mtime <= 0) {
    return '—'
  }
  return new Date(mtime * 1000).toLocaleString('zh-CN', { hour12: false })
}

export function normalizePath(value: string): string {
  return value.replace(/\\/g, '/').replace(/\/+/g, '/')
}

export function relativePath(root: string, target: string): string {
  const rootNormalized = normalizePath(root).replace(/\/+$/, '')
  const targetNormalized = normalizePath(target)
  if (!rootNormalized) {
    return targetNormalized
  }
  if (targetNormalized.toLowerCase() === rootNormalized.toLowerCase()) {
    return ''
  }
  if (targetNormalized.toLowerCase().startsWith(`${rootNormalized.toLowerCase()}/`)) {
    return targetNormalized.slice(rootNormalized.length + 1)
  }
  return targetNormalized
}

export function assetUrl(jobId: string, root: string, target: string): string {
  const relative = relativePath(root, target)
  const encoded = relative.split('/').map((segment) => encodeURIComponent(segment)).join('/')
  return `/api/v1/jobs/${encodeURIComponent(jobId)}/files/${encoded}`
}

export function failureLabel(kind: string | null | undefined): string {
  if (!kind) {
    return ''
  }
  return FAILURE_LABELS[kind] ?? kind
}

export function statusLabel(status: string | null | undefined): string {
  if (!status) {
    return '—'
  }
  return STATUS_LABELS[status] ?? status
}

export function defaultSubdir(source: string, batch: boolean): string {
  if (source === 'wayback') {
    return batch ? 'batch' : 'historical'
  }
  return source
}

export function isDefaultSubdir(value: string): boolean {
  return ['historical', 'batch', 'wayback', 'esri', 'google', 'bing', 'osm'].includes(value)
}

export function dateRangeError(start: string, end: string, supportsHistory: boolean): string | null {
  if (!supportsHistory) {
    return null
  }
  const startValue = start.trim()
  const endValue = end.trim()
  if (!startValue && !endValue) {
    return null
  }
  if (!startValue || !endValue) {
    return '起始和截止日期必须同时填写或同时留空'
  }
  const pattern = /^\d{4}-\d{2}-\d{2}$/
  if (!pattern.test(startValue) || !pattern.test(endValue)) {
    return '日期格式必须为 YYYY-MM-DD'
  }
  if (startValue > endValue) {
    return '起始日期不能晚于截止日期'
  }
  return null
}

export function subdirError(value: string): string | null {
  const normalized = value.trim().replace(/\\/g, '/')
  if (!normalized) {
    return null
  }
  if (normalized.startsWith('/')) {
    return '输出子目录必须是相对路径'
  }
  if (/^[A-Za-z]:/.test(normalized)) {
    return '输出子目录必须是相对路径'
  }
  const segments = normalized.split('/')
  if (segments.some((segment) => segment === '..')) {
    return '输出子目录不能包含 ..'
  }
  if (normalized === '.' || normalized === './') {
    return '输出子目录不能为输出根本身'
  }
  return null
}

export function zoomLabel(source: SourceInfo): string {
  return `zoom ${source.min_zoom}..${source.max_zoom}，超出将截断为 ${source.max_zoom}`
}

export function newRequestId(): string {
  return crypto.randomUUID()
}

export function exitBanner(code: number): BannerState {
  switch (code) {
    case 0:
      return { tone: 'success', text: '运行完成：全部成功', details: false }
    case 2:
      return { tone: 'warning', text: '参数或输入错误，请检查配置', details: false }
    case 3:
      return { tone: 'warning', text: '部分日期失败，请查看失败详情', details: true }
    case 4:
      return { tone: 'danger', text: '全部日期失败，请查看失败详情', details: true }
    case 5:
      return { tone: 'danger', text: '外部接口可能已变更，请更新程序或改用其他数据源', details: true }
    case 6:
      return { tone: 'info', text: '任务已取消', details: false }
    default:
      return { tone: 'info', text: `运行结束（退出码 ${code}）`, details: false }
  }
}

export function summaryBanner(summary: RunSummary): BannerState {
  return exitBanner(summary.exit_code)
}

function asRecord(value: unknown): Record<string, unknown> {
  if (typeof value === 'object' && value !== null) {
    return value as Record<string, unknown>
  }
  return {}
}

function asString(value: unknown): string {
  if (typeof value === 'string') {
    return value
  }
  if (typeof value === 'number') {
    return String(value)
  }
  return ''
}

function asNumber(value: unknown): number | null {
  if (typeof value === 'number' && Number.isFinite(value)) {
    return value
  }
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) {
      return parsed
    }
  }
  return null
}

function asNullableString(value: unknown): string | null {
  if (value === null || value === undefined) {
    return null
  }
  return asString(value)
}

function asByKind(value: unknown): Record<string, number> {
  const record = asRecord(value)
  const result: Record<string, number> = {}
  Object.keys(record).forEach((key) => {
    const number = asNumber(record[key])
    if (number !== null) {
      result[key] = number
    }
  })
  return result
}

function asSamples(value: unknown): Sample[] {
  if (!Array.isArray(value)) {
    return []
  }
  return value.map((entry) => {
    const record = asRecord(entry)
    return {
      kind: asString(record.kind),
      http_status: asNumber(record.http_status),
      url: asString(record.url),
      detail: asString(record.detail),
    }
  })
}

function rowKey(pointId: string, pointName: string, date: string, releaseId: string): string {
  return `${pointId}|${pointName}|${date}|${releaseId}`
}

export function rowFromEvent(item: Record<string, unknown>): ResultRow {
  const pointId = asString(item.point_id)
  const pointName = asString(item.point_name) || asString(item.name)
  const date = asString(item.date)
  const releaseId = asNullableString(item.release_id) ?? ''
  const kind = asNullableString(item.kind)
  return {
    key: rowKey(pointId, pointName, date, releaseId),
    pointId,
    pointName,
    date,
    status: asString(item.status),
    kind,
    detail: asNullableString(item.detail),
    path: asNullableString(item.path),
    png: null,
    tif: null,
    metadata: null,
    failedTiles: asNumber(item.failed_tiles) ?? 0,
    byKind: asByKind(item.tile_failure_counts),
    samples: asSamples(item.samples),
    effectiveZoom: null,
  }
}

export function rowFromItem(item: ItemResult): ResultRow {
  const pointId = item.point_id ?? ''
  const pointName = item.point_name ?? ''
  const date = item.date ?? ''
  const releaseId = item.release_id ?? ''
  const diagnostics = item.diagnostics ?? { by_kind: {}, failed_tiles: 0, samples: [] }
  return {
    key: rowKey(pointId, pointName, date, releaseId),
    pointId,
    pointName,
    date,
    status: item.status,
    kind: item.failure_kind,
    detail: item.detail,
    path: item.assets?.png ?? null,
    png: item.assets?.png ?? null,
    tif: item.assets?.tif ?? null,
    metadata: item.assets?.metadata ?? null,
    failedTiles: diagnostics.failed_tiles ?? 0,
    byKind: diagnostics.by_kind ?? {},
    samples: diagnostics.samples ?? [],
    effectiveZoom: item.effective_zoom,
  }
}

export function buildFailureText(rows: ResultRow[]): string {
  const failed = rows.filter((row) => row.status === 'failed')
  if (failed.length === 0) {
    return '本次运行没有可用的失败详情'
  }
  return failed
    .map((row) => {
      const label = row.pointName || row.date || '未命名'
      const reason = failureLabel(row.kind) || row.detail || '未知'
      const detail = row.detail || '无'
      const counts = Object.keys(row.byKind)
        .sort()
        .map((key) => `${key}=${row.byKind[key]}`)
        .join(', ')
      const samples = row.samples
        .map((sample) => `  [${sample.kind}] HTTP ${sample.http_status ?? '—'} ${sample.url}`)
        .join('\n')
      return [
        `== ${label}${row.date ? ` / ${row.date}` : ''} ==`,
        `原因: ${reason}`,
        `详情: ${detail}`,
        `失败瓦片: ${row.failedTiles} 张`,
        `分类: ${counts || '无'}`,
        '示例:',
        samples || '  无',
      ].join('\n')
    })
    .join('\n\n')
}

export function groupFailedCoordinates(rows: ResultRow[]): FailedCoordinate[] {
  const groups = new Map<string, FailedCoordinate>()
  rows.forEach((row) => {
    const key = row.pointId || row.pointName || row.date
    const current = groups.get(key) ?? {
      key,
      pointId: row.pointId,
      name: row.pointName || row.pointId || row.date || '未命名',
      failed: 0,
      total: 0,
      reasons: [],
    }
    current.total += 1
    if (row.status === 'failed') {
      current.failed += 1
      const reason = failureLabel(row.kind) || row.detail || '未知'
      if (!current.reasons.includes(reason)) {
        current.reasons.push(reason)
      }
    }
    groups.set(key, current)
  })
  return Array.from(groups.values()).filter((group) => group.failed > 0)
}

export function mergeRows(previous: ResultRow[], incoming: ResultRow): ResultRow[] {
  const index = previous.findIndex((row) => row.key === incoming.key)
  if (index < 0) {
    return [...previous, incoming]
  }
  const next = [...previous]
  next[index] = incoming
  return next
}
