// 10 段均衡器（和 App 同样的频点和预设）。开了以后 <audio> 经过 Web Audio 处理；
// 没开过就不接，免得影响 iPhone 锁屏后台播放。设置只存在这台设备上。
import { reactive, watch } from 'vue'
import { audioElement } from './player'

export const FREQS = [31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000]
export const LABELS = ['31', '62', '125', '250', '500', '1K', '2K', '4K', '8K', '16K']

export const PRESETS: { name: string; preamp?: number; bands: number[] }[] = [
  { name: '平直', bands: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0] },
  { name: '古典', bands: [0, 0, 0, 0, 0, 0, -4.5, -4.5, -4.5, -6] },
  { name: '俱乐部', bands: [0, 0, 5, 3.5, 3.5, 3.5, 2, 0, 0, 0] },
  { name: '舞曲', bands: [6, 4.5, 1.5, 0, 0, -3.5, -4.5, -4.5, 0, 0] },
  { name: '重低音', preamp: -3, bands: [6, 6, 6, 3.5, 1, -2.5, -5, -6, -6.5, -6.5] },
  { name: '高音', preamp: -3, bands: [-6, -6, -6, -2.5, 1.5, 6.5, 9, 9, 9, 9.5] },
  { name: '低音和高音', preamp: -2, bands: [4.5, 3.5, 0, -4.5, -3, 1, 5, 6.5, 7, 7] },
  { name: '耳机', bands: [3, 6.5, 3, -2, -1.5, 1, 3, 6, 7.5, 8.5] },
  { name: '大厅', bands: [6.5, 6.5, 3.5, 3.5, 0, -3, -3, -3, 0, 0] },
  { name: '现场', bands: [-3, 0, 2.5, 3, 3.5, 3.5, 2.5, 1.5, 1.5, 1] },
  { name: '派对', bands: [4.5, 4.5, 0, 0, 0, 0, 0, 0, 4.5, 4.5] },
  { name: '流行', bands: [-1, 3, 4.5, 5, 3.5, 0, -1.5, -1.5, -1, -1] },
  { name: '雷鬼', bands: [0, 0, 0, -3.5, 0, 4, 4, 0, 0, 0] },
  { name: '摇滚', bands: [5, 3, -3.5, -5, -2, 2.5, 5.5, 7, 7, 7] },
  { name: '斯卡', bands: [-1.5, -3, -2.5, 0, 2.5, 3.5, 5.5, 6, 7, 6] },
  { name: '柔和', bands: [3, 1, 0, -1.5, 0, 2.5, 5, 6, 7, 7.5] },
  { name: '软摇滚', bands: [2.5, 2.5, 1.5, 0, -2.5, -3.5, -2, 0, 1.5, 5.5] },
  { name: '电子', bands: [5, 3.5, 0, -3.5, -3, 0, 5, 6, 6, 5.5] },
  { name: '人声', bands: [-2, -3, -3, 1.5, 4, 4, 3, 1.5, 0, -2] },
]

const KEY = 'smplayer.eq'
type Saved = { enabled: boolean; preamp: number; bands: number[]; preset: string }
function load(): Saved {
  try {
    const s = JSON.parse(localStorage.getItem(KEY) ?? 'null')
    if (s && Array.isArray(s.bands) && s.bands.length === 10) return s
  } catch {
    /* ignore */
  }
  return { enabled: false, preamp: 0, bands: Array(10).fill(0), preset: '平直' }
}

export const eq = reactive(load())

let ctx: AudioContext | null = null
let filters: BiquadFilterNode[] = []
let pre: GainNode | null = null

function build() {
  if (ctx) return
  const AC = window.AudioContext ?? (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext
  if (!AC) return
  ctx = new AC()
  const src = ctx.createMediaElementSource(audioElement)
  pre = ctx.createGain()
  filters = FREQS.map((f, i) => {
    const b = ctx!.createBiquadFilter()
    b.type = i === 0 ? 'lowshelf' : i === FREQS.length - 1 ? 'highshelf' : 'peaking'
    b.frequency.value = f
    b.Q.value = 1.4
    return b
  })
  let node: AudioNode = src
  for (const n of [pre, ...filters]) {
    node.connect(n)
    node = n
  }
  node.connect(ctx.destination)
  // 浏览器要求用户操作后才能出声：每次开始播放时把 context 唤醒
  audioElement.addEventListener('play', () => ctx?.state === 'suspended' && ctx.resume())
}

function apply() {
  if (!eq.enabled && !ctx) return
  build()
  if (!ctx || !pre) return
  const on = eq.enabled
  pre.gain.value = on ? Math.pow(10, eq.preamp / 20) : 1
  filters.forEach((f, i) => (f.gain.value = on ? eq.bands[i] : 0))
  if (ctx.state === 'suspended') ctx.resume().catch(() => {})
}

export function usePreset(p: (typeof PRESETS)[number]) {
  eq.bands = p.bands.slice()
  eq.preamp = p.preamp ?? 0
  eq.preset = p.name
  eq.enabled = true
}

watch(
  eq,
  () => {
    localStorage.setItem(KEY, JSON.stringify(eq))
    apply()
  },
  { deep: true },
)

/** 页面打开时：上次开着就在第一次播放时接上 */
if (eq.enabled) audioElement.addEventListener('play', apply, { once: true })
