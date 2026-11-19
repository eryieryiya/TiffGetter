export interface SourceInfo {
  name: string
  display_name: string
  supports_history: boolean
  min_zoom: number
  max_zoom: number
  max_concurrency: number
  attribution: string
  experimental: boolean
  usage_note: string
  verify_tls: boolean
}

export interface Point {
  id: string
  name: string
  lat: number
  lon: number
}

export interface FetchOptions {
  zoom: number
  buffer_radius_m: number
  date_start: string | null
  date_end: string | null
  dedup: boolean
  coord_concurrency: number
}

export interface OutputOptions {
  root: string | null
  layout: 'auto' | 'explicit'
}

export interface FetchRequest {
  schema_version: string
  request_id: string
  source: string
  points: Point[]
  options: FetchOptions
  output: OutputOptions
}

export interface Bounds {
  min_lon: number
  min_lat: number
  max_lon: number
  max_lat: number
}

export interface Sample {
  kind: string
  http_status: number | null
  url: string
  detail: string
}

export interface Diagnostics {
  by_kind: Record<string, number>
  failed_tiles: number
  samples: Sample[]
}

export interface Assets {
  png: string | null
  tif: string | null
  metadata: string | null
}

export interface ItemResult {
  point_id: string
  point_name: string
  date: string
  release_id: string | null
  status: string
  failure_kind: string | null
  detail: string | null
  effective_zoom: number
  assets: Assets
  bounds: Bounds | null
  diagnostics: Diagnostics
  metadata_source: string | null
  metadata_fetched_at: string | null
}

export interface FetchResult {
  schema_version: string
  request_id: string
  status: string
  exit_code: number
  started_at: string
  finished_at: string
  items: ItemResult[]
  diagnostics: Diagnostics
}

export interface JobSnapshot {
  id: string
  status: string
  request: FetchRequest
  result: FetchResult | null
  error: string
  output_root: string
  created_at: string
  started_at: string
  finished_at: string
  cancelled: boolean
}

export interface EventPayload {
  type: string
  schema_version: string
  job_id: string
  sequence: number
  timestamp: string
  item: Record<string, unknown>
}

export interface CoordinatePreview {
  schema_version: string
  path: string
  format: string
  total: number
  points: Point[]
}

export interface Residual {
  path: string
  kind: string
  size_bytes: number
  mtime: number
  is_dir: boolean
  active: boolean
}

export interface CleanupScanResponse {
  schema_version: string
  root: string
  items: Residual[]
}

export interface CleanupFailure {
  path: string
  error: string
}

export interface CleanupResult {
  schema_version: string
  temp_only: boolean
  requested: string[]
  deleted: string[]
  skipped: string[]
  failed: CleanupFailure[]
}

export interface Preflight {
  schema_version: string
  output_root: string
  output_writable: boolean
  python: {
    path: string
    available: boolean
    rasterio: boolean
  }
  contract: {
    path: string
    available: boolean
  }
  proxy: {
    detected: boolean
    variables: string[]
  }
  hints: string[]
}

export interface RunSummary {
  mode: string
  success: number
  failed: number
  total: number
  total_dates?: number
  total_points?: number
  exit_code: number
  status: string
  cancelled: boolean
  failure_counts?: Record<string, number>
  error?: string
}

export interface ResultRow {
  key: string
  pointId: string
  pointName: string
  date: string
  status: string
  kind: string | null
  detail: string | null
  path: string | null
  png: string | null
  tif: string | null
  metadata: string | null
  failedTiles: number
  byKind: Record<string, number>
  samples: Sample[]
  effectiveZoom: number | null
}

export type ThemePairKey =
  | 'tokyo-night'
  | 'everforest'
  | 'dracula'
  | 'catppuccin'
  | 'nord'
  | 'gruvbox'
  | 'vapor'
  | 'minty'

export type ThemeMode = 'dark' | 'light'

export interface SingleSettings {
  lat: string
  lon: string
  zoom: number
  buffer: number
  dateStart: string
  dateEnd: string
  dedup: boolean
  subdir: string
}

export interface BatchSettings {
  zoom: number
  buffer: number
  dateStart: string
  dateEnd: string
  dedup: boolean
  subdir: string
  concurrency: number
}

export interface AppSettings {
  themePair: ThemePairKey
  themeMode: ThemeMode
  source: string
  single: SingleSettings
  batch: BatchSettings
  cleanup: {
    tempOnly: boolean
  }
}

export interface LogEntry {
  sequence: number
  timestamp: string
  level: string
  message: string
}

export interface ProgressState {
  current: number
  total: number
  coordIndex: number
  coordsTotal: number
}

export interface BannerState {
  tone: 'success' | 'warning' | 'danger' | 'info'
  text: string
  details: boolean
}

export interface FailedCoordinate {
  key: string
  pointId: string
  name: string
  failed: number
  total: number
  reasons: string[]
}
