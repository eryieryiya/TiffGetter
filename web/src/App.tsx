import { useEffect, useRef, useState } from 'react'
import { ApiError, cancelJob, createJob, getJob, getPreflight, getSources } from './api'
import { FailureDetails } from './components/FailureDetails'
import { LogPanel } from './components/LogPanel'
import { PreflightPanel } from './components/PreflightPanel'
import { ResultTable } from './components/ResultTable'
import { RunBanner } from './components/RunBanner'
import { SourceBar } from './components/SourceBar'
import { THEME_KEYS, THEME_PAIRS, applyTheme } from './themes'
import type {
  AppSettings,
  BannerState,
  EventPayload,
  FetchRequest,
  JobSnapshot,
  LogEntry,
  Preflight,
  ProgressState,
  ResultRow,
  RunSummary,
  SourceInfo,
  ThemeMode,
  ThemePairKey,
} from './types'
import { buildFailureText, clamp, defaultSubdir, exitBanner, isDefaultSubdir, mergeRows, rowFromEvent, rowFromItem } from './utils'
import { BatchWorkspace } from './workspaces/BatchWorkspace'
import { CleanupWorkspace } from './workspaces/CleanupWorkspace'
import { SingleWorkspace } from './workspaces/SingleWorkspace'

const STORAGE_KEY = 'tiffgetter-web.settings.v1'

const DEFAULT_SETTINGS: AppSettings = {
  themePair: 'tokyo-night',
  themeMode: 'dark',
  source: 'wayback',
  single: {
    lat: '35.6586',
    lon: '139.7454',
    zoom: 18,
    buffer: 500,
    dateStart: '',
    dateEnd: '',
    dedup: true,
    subdir: 'historical',
  },
  batch: {
    zoom: 18,
    buffer: 500,
    dateStart: '',
    dateEnd: '',
    dedup: true,
    subdir: 'batch',
    concurrency: 1,
  },
  cleanup: {
    tempOnly: false,
  },
}

function loadSettings(): AppSettings {
  const raw = localStorage.getItem(STORAGE_KEY)
  if (!raw) {
    return DEFAULT_SETTINGS
  }
  try {
    const parsed = JSON.parse(raw) as Partial<AppSettings>
    return {
      ...DEFAULT_SETTINGS,
      ...parsed,
      single: { ...DEFAULT_SETTINGS.single, ...(parsed.single ?? {}) },
      batch: { ...DEFAULT_SETTINGS.batch, ...(parsed.batch ?? {}) },
      cleanup: { ...DEFAULT_SETTINGS.cleanup, ...(parsed.cleanup ?? {}) },
    }
  } catch {
    return DEFAULT_SETTINGS
  }
}

function summaryFromEvent(item: Record<string, unknown>): RunSummary {
  const numberValue = (value: unknown): number => (typeof value === 'number' && Number.isFinite(value) ? value : 0)
  const booleanValue = (value: unknown): boolean => value === true
  return {
    mode: typeof item.mode === 'string' ? item.mode : '',
    success: numberValue(item.success),
    failed: numberValue(item.failed),
    total: numberValue(item.total),
    total_dates: numberValue(item.total_dates),
    total_points: numberValue(item.total_points),
    exit_code: numberValue(item.exit_code),
    status: typeof item.status === 'string' ? item.status : '',
    cancelled: booleanValue(item.cancelled),
    failure_counts: typeof item.failure_counts === 'object' && item.failure_counts !== null ? (item.failure_counts as Record<string, number>) : {},
    error: typeof item.error === 'string' ? item.error : undefined,
  }
}

export default function App() {
  const [settings, setSettings] = useState<AppSettings>(loadSettings)
  const [sources, setSources] = useState<SourceInfo[]>([])
  const [preflight, setPreflight] = useState<Preflight | null>(null)
  const [startupError, setStartupError] = useState('')
  const [tab, setTab] = useState<'single' | 'batch' | 'cleanup'>('single')
  const [busy, setBusy] = useState(false)
  const [jobId, setJobId] = useState<string | null>(null)
  const [jobStatus, setJobStatus] = useState('')
  const [jobOutputRoot, setJobOutputRoot] = useState('')
  const [rows, setRows] = useState<ResultRow[]>([])
  const [logs, setLogs] = useState<LogEntry[]>([])
  const [progress, setProgress] = useState<ProgressState>({ current: 0, total: 0, coordIndex: 0, coordsTotal: 1 })
  const [summary, setSummary] = useState<RunSummary | null>(null)
  const [banner, setBanner] = useState<BannerState | null>(null)
  const [failureOpen, setFailureOpen] = useState(false)
  const [failureText, setFailureText] = useState('')

  const streamRef = useRef<EventSource | null>(null)
  const jobRef = useRef<string | null>(null)
  const sequenceRef = useRef(0)
  const coordsTotalRef = useRef(1)

  const currentSource = sources.find((source) => source.name === settings.source) ?? null
  const baseOutputRoot = preflight?.output_root || ''
  const resultAssetRoot = jobOutputRoot || baseOutputRoot

  useEffect(() => {
    applyTheme(settings.themePair, settings.themeMode)
  }, [settings.themePair, settings.themeMode])

  useEffect(() => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(settings))
  }, [settings])

  useEffect(() => {
    let cancelled = false
    getSources()
      .then((data) => {
        if (!cancelled) {
          setSources(data)
        }
      })
      .catch((error) => {
        if (!cancelled) {
          setStartupError(error instanceof Error ? error.message : '数据源加载失败')
        }
      })
    getPreflight()
      .then((data) => {
        if (!cancelled) {
          setPreflight(data)
        }
      })
      .catch((error) => {
        if (!cancelled) {
          setStartupError(error instanceof Error ? error.message : '预检失败')
        }
      })
    return () => {
      cancelled = true
    }
  }, [])

  useEffect(() => {
    return () => {
      streamRef.current?.close()
    }
  }, [])

  useEffect(() => {
    if (sources.length === 0) {
      return
    }
    if (!sources.some((source) => source.name === settings.source)) {
      const fallback = sources[0]
      setSettings((previous) => ({
        ...previous,
        source: fallback.name,
        single: {
          ...previous.single,
          zoom: clamp(previous.single.zoom, fallback.min_zoom, fallback.max_zoom),
          dateStart: fallback.supports_history ? previous.single.dateStart : '',
          dateEnd: fallback.supports_history ? previous.single.dateEnd : '',
          subdir: isDefaultSubdir(previous.single.subdir) ? defaultSubdir(fallback.name, false) : previous.single.subdir,
        },
        batch: {
          ...previous.batch,
          zoom: clamp(previous.batch.zoom, fallback.min_zoom, fallback.max_zoom),
          dateStart: fallback.supports_history ? previous.batch.dateStart : '',
          dateEnd: fallback.supports_history ? previous.batch.dateEnd : '',
          subdir: isDefaultSubdir(previous.batch.subdir) ? defaultSubdir(fallback.name, true) : previous.batch.subdir,
        },
      }))
    }
  }, [sources, settings.source])

  const closeStream = () => {
    streamRef.current?.close()
    streamRef.current = null
  }

  const settleJob = async (id: string) => {
    if (jobRef.current !== id) {
      return
    }
    let job: JobSnapshot
    try {
      job = await getJob(id)
    } catch (error) {
      setBusy(false)
      setBanner({ tone: 'danger', text: error instanceof Error ? error.message : '读取任务状态失败', details: false })
      return
    }
    if (jobRef.current !== id) {
      return
    }
    if (job.status === 'running') {
      openStream(id, sequenceRef.current + 1)
      return
    }
    finishJob(job)
  }

  const finishJob = (job: JobSnapshot) => {
    setBusy(false)
    setJobStatus(job.status)
    setJobOutputRoot(job.output_root)
    const result = job.result
    if (result) {
      const finalRows = result.items.map(rowFromItem)
      const success = result.items.filter((item) => item.status !== 'failed').length
      const failed = result.items.filter((item) => item.status === 'failed').length
      setRows(finalRows)
      setSummary((previous) => previous ?? {
        mode: job.request.points.length > 1 ? 'batch' : 'single',
        success,
        failed,
        total: result.items.length,
        exit_code: result.exit_code,
        status: result.status,
        cancelled: result.status === 'cancelled',
      })
      setBanner(exitBanner(result.exit_code))
      return
    }
    if (job.error) {
      setBanner({ tone: 'danger', text: job.error, details: false })
      return
    }
    setBanner({ tone: 'info', text: `任务结束：${job.status}`, details: false })
  }

  const openStream = (id: string, from: number) => {
    closeStream()
    const source = new EventSource(`/api/v1/jobs/${encodeURIComponent(id)}/events?from=${from}`)
    streamRef.current = source
    let errored = false

    source.addEventListener('log', (message) => {
      const event = JSON.parse((message as MessageEvent).data) as EventPayload
      sequenceRef.current = Math.max(sequenceRef.current, event.sequence)
      const record = event.item
      const level = typeof record.level === 'string' ? record.level : 'INFO'
      const text = typeof record.message === 'string' ? record.message : ''
      setLogs((previous) => [...previous, { sequence: event.sequence, timestamp: event.timestamp, level, message: text }])
    })

    source.addEventListener('progress', (message) => {
      const event = JSON.parse((message as MessageEvent).data) as EventPayload
      sequenceRef.current = Math.max(sequenceRef.current, event.sequence)
      const record = event.item
      const current = typeof record.current === 'number' ? record.current : 0
      const total = typeof record.total === 'number' ? record.total : 0
      const coordIndex = typeof record.coord_index === 'number' ? record.coord_index : 0
      setProgress({ current, total, coordIndex, coordsTotal: coordsTotalRef.current })
    })

    source.addEventListener('date_result', (message) => {
      const event = JSON.parse((message as MessageEvent).data) as EventPayload
      sequenceRef.current = Math.max(sequenceRef.current, event.sequence)
      const row = rowFromEvent(event.item)
      setRows((previous) => mergeRows(previous, row))
    })

    source.addEventListener('run_summary', (message) => {
      const event = JSON.parse((message as MessageEvent).data) as EventPayload
      sequenceRef.current = Math.max(sequenceRef.current, event.sequence)
      setSummary(summaryFromEvent(event.item))
    })

    source.onerror = () => {
      if (errored) {
        return
      }
      errored = true
      source.close()
      if (streamRef.current === source) {
        streamRef.current = null
      }
      window.setTimeout(() => {
        void settleJob(id)
      }, 300)
    }
  }

  const startJob = async (request: FetchRequest, totalPoints: number) => {
    if (busy) {
      return
    }
    closeStream()
    jobRef.current = null
    sequenceRef.current = 0
    coordsTotalRef.current = Math.max(totalPoints, 1)
    setBusy(true)
    setRows([])
    setLogs([])
    setSummary(null)
    setBanner(null)
    setJobId(null)
    setJobOutputRoot('')
    setJobStatus('running')
    setProgress({ current: 0, total: 0, coordIndex: 0, coordsTotal: Math.max(totalPoints, 1) })
    try {
      const response = await createJob(request)
      jobRef.current = response.job_id
      setJobId(response.job_id)
      openStream(response.job_id, 0)
    } catch (error) {
      setBusy(false)
      setJobStatus('')
      if (error instanceof ApiError && error.status === 409) {
        setBanner({ tone: 'warning', text: '已有任务正在运行，请等待完成或取消后再试', details: false })
      } else {
        setBanner({ tone: 'danger', text: error instanceof Error ? error.message : '创建任务失败', details: false })
      }
    }
  }

  const cancelCurrent = async () => {
    if (!jobRef.current) {
      return
    }
    setJobStatus('cancelling')
    try {
      await cancelJob(jobRef.current)
    } catch (error) {
      setBanner({ tone: 'warning', text: error instanceof Error ? error.message : '取消任务失败', details: false })
    }
  }

  const changeSource = (name: string) => {
    const info = sources.find((source) => source.name === name)
    if (!info) {
      return
    }
    setSettings((previous) => ({
      ...previous,
      source: name,
      single: {
        ...previous.single,
        zoom: clamp(previous.single.zoom, info.min_zoom, info.max_zoom),
        dateStart: info.supports_history ? previous.single.dateStart : '',
        dateEnd: info.supports_history ? previous.single.dateEnd : '',
        subdir: isDefaultSubdir(previous.single.subdir) ? defaultSubdir(name, false) : previous.single.subdir,
      },
      batch: {
        ...previous.batch,
        zoom: clamp(previous.batch.zoom, info.min_zoom, info.max_zoom),
        dateStart: info.supports_history ? previous.batch.dateStart : '',
        dateEnd: info.supports_history ? previous.batch.dateEnd : '',
        subdir: isDefaultSubdir(previous.batch.subdir) ? defaultSubdir(name, true) : previous.batch.subdir,
      },
    }))
  }

  const showFailure = (list: ResultRow[]) => {
    setFailureText(buildFailureText(list))
    setFailureOpen(true)
  }

  const overallPercent = (() => {
    if (!progress.total || progress.total <= 0) {
      return 0
    }
    const totalCoords = Math.max(progress.coordsTotal, 1)
    const coordIndex = Math.max(progress.coordIndex, 1)
    const value = ((coordIndex - 1 + progress.current / progress.total) / totalCoords) * 100
    return Math.min(99.9, Math.max(0, value))
  })()

  const progressText =
    progress.total > 0
      ? `日期 ${progress.current}/${progress.total} · 坐标 ${Math.max(progress.coordIndex, 1)}/${Math.max(progress.coordsTotal, 1)} · 预计总数 ${progress.total}`
      : '等待进度事件'

  return (
    <div className="app">
      <header className="app-header">
        <div className="brand">
          <h1>TiffGetter Web</h1>
          <p>卫星影像获取 · 单点 / 批量 / 清理 · 全栈 Demo</p>
        </div>
        <div className="theme-controls">
          <label className="field-inline">
            主题
            <select
              className="input"
              value={settings.themePair}
              onChange={(event) => setSettings((previous) => ({ ...previous, themePair: event.target.value as ThemePairKey }))}
            >
              {THEME_KEYS.map((key) => (
                <option key={key} value={key}>
                  {THEME_PAIRS[key].label}
                </option>
              ))}
            </select>
          </label>
          <button
            type="button"
            className="btn btn-secondary"
            onClick={() =>
              setSettings((previous) => ({ ...previous, themeMode: (previous.themeMode === 'dark' ? 'light' : 'dark') as ThemeMode }))
            }
          >
            {settings.themeMode === 'dark' ? '切换亮色' : '切换暗色'}
          </button>
        </div>
      </header>

      <SourceBar sources={sources} current={currentSource} onChange={changeSource} />
      <PreflightPanel preflight={preflight} />
      {startupError && <div className="form-error">{startupError}</div>}

      <nav className="tabs">
        <button type="button" className={`tab ${tab === 'single' ? 'active' : ''}`} onClick={() => setTab('single')}>
          单点下载
        </button>
        <button type="button" className={`tab ${tab === 'batch' ? 'active' : ''}`} onClick={() => setTab('batch')}>
          批量下载
        </button>
        <button type="button" className={`tab ${tab === 'cleanup' ? 'active' : ''}`} onClick={() => setTab('cleanup')}>
          清理与维护
        </button>
      </nav>

      <main>
        {tab === 'single' && (
          <SingleWorkspace
            source={currentSource}
            settings={settings.single}
            outputRoot={baseOutputRoot}
            busy={busy}
            onChange={(patch) => setSettings((previous) => ({ ...previous, single: { ...previous.single, ...patch } }))}
            onStart={(request, totalPoints) => void startJob(request, totalPoints)}
            onCancel={() => void cancelCurrent()}
          />
        )}
        {tab === 'batch' && (
          <BatchWorkspace
            source={currentSource}
            settings={settings.batch}
            outputRoot={baseOutputRoot}
            busy={busy}
            rows={rows}
            onChange={(patch) => setSettings((previous) => ({ ...previous, batch: { ...previous.batch, ...patch } }))}
            onStart={(request, totalPoints) => void startJob(request, totalPoints)}
            onCancel={() => void cancelCurrent()}
          />
        )}
        {tab === 'cleanup' && (
          <CleanupWorkspace
            tempOnly={settings.cleanup.tempOnly}
            onTempOnlyChange={(value) => setSettings((previous) => ({ ...previous, cleanup: { tempOnly: value } }))}
          />
        )}
      </main>

      <section className="results-panel">
        <div className="panel-header">
          <h2>结果</h2>
          <span className="spacer" />
          {summary && (
            <span className="badge">
              成功 {summary.success} / 失败 {summary.failed} / 总计 {summary.total}
            </span>
          )}
          {jobId && <span className="badge">任务：{jobId}</span>}
        </div>
        <ResultTable rows={rows} jobId={jobId} outputRoot={resultAssetRoot} onShowFailure={showFailure} />
      </section>

      <RunBanner banner={banner} onShowDetails={() => showFailure(rows)} />

      <section className="progress-panel">
        <div className="progress-label">
          <span>进度</span>
          <span className="muted">{progressText}</span>
        </div>
        <div className="progress-track">
          <div className="progress-fill" style={{ width: `${overallPercent}%` }} />
        </div>
      </section>

      <LogPanel entries={logs} onClear={() => setLogs([])} />

      <footer className="status-bar">
        <span>{jobStatus || '就绪'}</span>
        <span>数据源：{currentSource?.display_name ?? '—'}</span>
        <span>主题：{THEME_PAIRS[settings.themePair].label} / {settings.themeMode === 'dark' ? '暗色' : '亮色'}</span>
        <span>输出根：{baseOutputRoot || '—'}</span>
      </footer>

      {failureOpen && <FailureDetails text={failureText} onClose={() => setFailureOpen(false)} />}
    </div>
  )
}
