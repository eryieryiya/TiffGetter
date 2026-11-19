import type { BannerState } from '../types'

interface RunBannerProps {
  banner: BannerState | null
  onShowDetails: () => void
}

export function RunBanner({ banner, onShowDetails }: RunBannerProps) {
  if (!banner) {
    return null
  }
  return (
    <section className={`run-banner run-banner-${banner.tone}`}>
      <span>{banner.text}</span>
      <span className="spacer" />
      {banner.details && (
        <button type="button" className="btn btn-ghost" onClick={onShowDetails}>
          查看失败详情
        </button>
      )}
    </section>
  )
}
