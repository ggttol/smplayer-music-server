import { reactive } from 'vue'
import type { Me } from './api'

export const session = reactive<{ me: Me | null; ready: boolean; setupNeeded: boolean }>({ me: null, ready: false, setupNeeded: false })

export const toastState = reactive<{ text: string }>({ text: '' })
let toastTimer: number | undefined
export function toast(text: string, ms = 3200) {
  toastState.text = text
  clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => (toastState.text = ''), ms)
}
/** run something and show its error as a toast; true when it worked */
export async function attempt(fn: () => Promise<unknown>, done?: string): Promise<boolean> {
  try {
    await fn()
    if (done) toast(done)
    return true
  } catch (e) {
    toast((e as Error).message, 5000)
    return false
  }
}

export const num = (n?: number | null) => (n ?? 0).toLocaleString('zh-CN')

export function bytes(n: number): string {
  if (!n) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(u.length - 1, Math.floor(Math.log(n) / Math.log(1024)))
  return (n / 1024 ** i).toFixed(i ? 1 : 0) + ' ' + u[i]
}

/** "刚刚", "12 分钟前", "昨天", "5 天前", then the date */
export function ago(t?: string | null): string {
  if (!t) return '—'
  const d = new Date(t)
  if (isNaN(d.getTime())) return '—'
  const s = (Date.now() - d.getTime()) / 1000
  if (s < 90) return '刚刚'
  if (s < 3600) return `${Math.round(s / 60)} 分钟前`
  if (s < 86400) return `${Math.round(s / 3600)} 小时前`
  if (s < 2 * 86400) return '昨天'
  if (s < 30 * 86400) return `${Math.floor(s / 86400)} 天前`
  return day(t)
}

const pad = (n: number) => String(n).padStart(2, '0')
export function day(t?: string | null): string {
  if (!t) return '—'
  const d = new Date(t)
  if (isNaN(d.getTime())) return t
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}
export function stamp(t?: string | null): string {
  if (!t) return '—'
  const d = new Date(t)
  if (isNaN(d.getTime())) return t
  return `${day(t)} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

/** how an app names itself over the Subsonic API -> what people call it */
export function clientName(c: string): string {
  const k = c.toLowerCase()
  if (k === 'subsonicmusic' || k === 'smplayer') return 'SMPlayer（iPhone / iPad / Mac）'
  if (k === 'smplayer-android') return 'SMPlayer 安卓版'
  if (k === 'smplayer-tv') return 'SMPlayer（Apple TV）'
  if (k === 'smplayer-watch') return 'SMPlayer（Apple Watch）'
  if (k === 'amplayer') return 'Amplayer'
  if (k === 'jtplayer') return 'JTplayer'
  return c
}
export function clientShort(c: string): string {
  const k = c.toLowerCase()
  if (k === 'subsonicmusic' || k === 'smplayer') return 'SMPlayer'
  if (k === 'smplayer-android') return '安卓版'
  return clientName(c)
}

export function copy(text: string, done = '已复制') {
  navigator.clipboard?.writeText(text).then(
    () => toast(done),
    () => toast('复制失败，请手动选中复制'),
  )
}
