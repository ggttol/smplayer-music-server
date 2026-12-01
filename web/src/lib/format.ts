/** track length; blank while the scan has not measured it yet */
export function dur(ms: number | undefined): string {
  if (!ms || ms < 0) return ''
  const s = Math.round(ms / 1000)
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const ss = String(s % 60).padStart(2, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`
}

/** playback clock: always a time, 0:00 before anything is known */
export function secs(t: number): string {
  return t > 0 && isFinite(t) ? dur(t * 1000) : '0:00'
}

export function bytes(n: number): string {
  if (!n) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(u.length - 1, Math.floor(Math.log(n) / Math.log(1024)))
  return (n / 1024 ** i).toFixed(i ? 1 : 0) + ' ' + u[i]
}

export function longDur(ms: number): string {
  const m = Math.round(ms / 60000)
  if (m < 60) return `${m} 分钟`
  return `${Math.floor(m / 60)} 小时 ${m % 60} 分钟`
}

/** quality badge for a track or album */
export function badge(t: { ext?: string; lossless?: boolean; hires?: boolean; sample_rate?: number; bits?: number }): string {
  if (t.hires || (t.bits && t.bits > 16) || (t.sample_rate && t.sample_rate > 48000) || t.ext === 'dsf' || t.ext === 'dff') return 'Hi-Res'
  if (t.lossless) return '无损'
  return ''
}

/** deterministic gradient for covers that have no artwork */
export function gradient(seed: string): string {
  let h = 0
  for (const c of seed) h = (h * 31 + c.charCodeAt(0)) >>> 0
  const a = h % 360
  const b = (a + 40 + ((h >> 8) % 80)) % 360
  return `linear-gradient(135deg, hsl(${a} 55% 42%), hsl(${b} 60% 28%))`
}
