import type {
  CleanupResult,
  CleanupScanResponse,
  CoordinatePreview,
  FetchRequest,
  JobSnapshot,
  Preflight,
  SourceInfo,
} from './types'

export class ApiError extends Error {
  status: number
  code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

async function parseResponse<T>(response: Response): Promise<T> {
  const text = await response.text()
  const data = text ? JSON.parse(text) : null
  if (!response.ok) {
    const message = data?.error?.message ?? response.statusText ?? '请求失败'
    const code = data?.error?.code ?? 'http_error'
    throw new ApiError(response.status, code, message)
  }
  return data as T
}

export async function getSources(): Promise<SourceInfo[]> {
  const response = await fetch('/api/v1/sources')
  return parseResponse<SourceInfo[]>(response)
}

export async function getPreflight(): Promise<Preflight> {
  const response = await fetch('/api/v1/preflight')
  return parseResponse<Preflight>(response)
}

export async function createJob(request: FetchRequest): Promise<{ job_id: string; status: string }> {
  const response = await fetch('/api/v1/jobs', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(request),
  })
  return parseResponse<{ job_id: string; status: string }>(response)
}

export async function getJob(jobId: string): Promise<JobSnapshot> {
  const response = await fetch(`/api/v1/jobs/${encodeURIComponent(jobId)}`)
  return parseResponse<JobSnapshot>(response)
}

export async function cancelJob(jobId: string): Promise<{ job_id: string; status: string }> {
  const response = await fetch(`/api/v1/jobs/${encodeURIComponent(jobId)}/cancel`, { method: 'POST' })
  return parseResponse<{ job_id: string; status: string }>(response)
}

export async function previewCoordinates(file: File): Promise<CoordinatePreview> {
  const form = new FormData()
  form.append('file', file)
  const response = await fetch('/api/v1/coordinates/preview', {
    method: 'POST',
    body: form,
  })
  return parseResponse<CoordinatePreview>(response)
}

export function coordinateTemplateUrl(): string {
  return '/api/v1/coordinates/template'
}

export async function scanCleanup(): Promise<CleanupScanResponse> {
  const response = await fetch('/api/v1/cleanup/scan')
  return parseResponse<CleanupScanResponse>(response)
}

export async function runCleanup(paths: string[], tempOnly: boolean): Promise<CleanupResult> {
  const response = await fetch('/api/v1/cleanup', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ paths, temp_only: tempOnly }),
  })
  return parseResponse<CleanupResult>(response)
}
