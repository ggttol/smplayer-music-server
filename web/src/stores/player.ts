// Player state: one <audio> element driven by a reactive queue.
//
// Direct streams support native seeking. Transcoded streams (APE, DSD, CUE
// segments, lower bitrates) are only seekable once the server cache is
// complete; before that a seek reloads the stream with ?t=<seconds> and
// `offset` keeps the displayed position consistent.
import { computed, reactive, watch } from 'vue'
import { api, trackCover, type PlayMode, type PlayerSnapshot, type Quality, type Track } from '../lib/api'
import { session } from './session'
import { toast } from './ui'

const audio = new Audio()
audio.preload = 'auto'
/** 均衡器要把 <audio> 接到 Web Audio 上 */
export const audioElement = audio
const savedVolume = Number(localStorage.getItem('smplayer.volume') ?? '0.9')

export const player = reactive({
  queue: [] as Track[],
  index: -1,
  playing: false,
  loading: false,
  time: 0, // seconds within the track
  duration: 0,
  buffered: 0,
  volume: Number.isFinite(savedVolume) ? Math.max(0, Math.min(1, savedVolume)) : 0.9,
  muted: false,
  mode: (localStorage.getItem('smplayer.mode') as PlayMode) || 'loop',
  offset: 0, // start of the current stream within the track (live seek)
  error: '',
  radio: false, // 随心听: auto-extend the queue
  showNowPlaying: false,
  showQueue: false,
})

export const current = computed<Track | null>(() => player.queue[player.index] ?? null)

// 音量均衡：按测好的响度把偏响的歌调小（以 -14 LUFS 为准，只降不升，
// 不经 Web Audio，免得影响 iPhone 后台播放；iPhone 浏览器不支持调音量）
function levelFactor(t: Track | null): number {
  if (!t || t.gain_db == null || session.me?.settings.normalize === false) return 1
  return Math.min(1, Math.pow(10, (t.gain_db + 4) / 20))
}

function applyVolume() {
  audio.volume = Math.max(0, Math.min(1, player.volume * levelFactor(current.value)))
}

applyVolume()
watch(() => [current.value?.gain_db, session.me?.settings.normalize], applyVolume)

function quality(): Quality {
  return session.me?.settings.quality ?? 'lossless'
}

function streamURL(t: Track, at = 0): string {
  if (t.src) return t.src
  let u = `/api/stream/${t.id}?q=${quality()}`
  if (at > 0.5) u += `&t=${at.toFixed(1)}`
  return u
}

let reported = false
let playedMs = 0
let lastTick = 0
let shuffleBag: number[] = []
let sourceVersion = 0

function load(at = 0, autoplay = true) {
  const t = current.value
  if (!t) return
  sourceVersion++
  lastTick = 0
  player.buffered = 0
  player.offset = t.src ? 0 : at
  player.time = at
  player.duration = t.duration_ms / 1000
  player.error = ''
  player.loading = true
  audio.src = streamURL(t, at)
  if (t.src && !t.live && at > 0) audio.currentTime = at
  applyVolume()
  if (!t.duration_ms && !t.src) fillDuration(t.id)
  if (autoplay) {
    audio.play().catch((e) => {
      if (e?.name === 'NotAllowedError') player.playing = false
    })
  }
  updateMediaSession()
}

// The server probes unknown durations when a track starts; pick the result up.
function fillDuration(id: number, tries = 3) {
  setTimeout(async () => {
    const t = current.value
    if (!t || t.id !== id || t.duration_ms) return
    try {
      const [fresh] = await api.tracks([id])
      if (fresh?.duration_ms) {
        t.duration_ms = fresh.duration_ms
        t.sample_rate = fresh.sample_rate
        t.bits = fresh.bits
        if (current.value?.id === id) player.duration = fresh.duration_ms / 1000
        return
      }
    } catch {
      /* ignore */
    }
    if (tries > 1) fillDuration(id, tries - 1)
  }, 4000)
}

function start(index: number, autoplay = true) {
  if (index < 0 || index >= player.queue.length) return
  flushPlay()
  player.index = index
  reported = false
  playedMs = 0
  load(0, autoplay)
  persistSoon()
}

/** Replace the queue and start at `index`. */
export function playList(tracks: Track[], index = 0, opts: { radio?: boolean } = {}) {
  if (!tracks.length) return
  flushPlay()
  reported = true
  player.queue = tracks.slice()
  player.radio = !!opts.radio
  shuffleBag = []
  start(player.mode === 'shuffle' && index < 0 ? Math.floor(Math.random() * tracks.length) : Math.max(0, index))
}

/** Jump to a queue position. */
export function jump(i: number) {
  start(i)
}

export function playTrack(t: Track) {
  const i = player.queue.findIndex((x) => x.id === t.id)
  if (i >= 0) {
    start(i)
    return
  }
  shuffleBag = []
  player.queue.splice(player.index + 1, 0, t)
  start(player.index + 1)
}

export function playNext(tracks: Track[]) {
  if (!player.queue.length) return playList(tracks)
  const ids = new Set(tracks.map((t) => t.id))
  const cur = current.value
  const keep = (t: Track) => !ids.has(t.id) || t.id === cur?.id
  const at = player.queue.slice(0, player.index).filter(keep).length
  const rest = player.queue.filter(keep)
  rest.splice(at + 1, 0, ...tracks.filter((t) => t.id !== cur?.id))
  player.queue = rest
  shuffleBag = []
  player.index = at
  toast(`已添加到下一首播放`)
  persistSoon()
}

export function enqueue(tracks: Track[]) {
  if (!player.queue.length) return playList(tracks)
  const have = new Set(player.queue.map((t) => t.id))
  const added = tracks.filter((t) => {
    if (have.has(t.id)) return false
    have.add(t.id)
    return true
  })
  player.queue.push(...added)
  shuffleBag = []
  toast(`已添加 ${added.length} 首到播放列表`)
  persistSoon()
}

export function removeAt(i: number) {
  shuffleBag = []
  if (i === player.index) {
    flushPlay()
    reported = true
    player.queue.splice(i, 1)
    if (!player.queue.length) {
      clearQueue()
      return
    }
    start(Math.min(i, player.queue.length - 1), player.playing)
    return
  }
  player.queue.splice(i, 1)
  if (i < player.index) player.index--
  persistSoon()
}

export function clearQueue() {
  sourceVersion++
  flushPlay()
  audio.pause()
  audio.removeAttribute('src')
  audio.load()
  player.queue = []
  player.index = -1
  player.playing = false
  player.time = 0
  player.duration = 0
  player.buffered = 0
  player.loading = player.showNowPlaying = player.radio = false
  if ('mediaSession' in navigator) navigator.mediaSession.metadata = null
  persistSoon()
}

export function toggle() {
  if (!current.value) return
  if (audio.paused) {
    if (!audio.src) load(player.time)
    else audio.play().catch(() => {})
  } else audio.pause()
}

function fillShuffle() {
  if (shuffleBag.length) return
  shuffleBag = player.queue.map((_, i) => i).filter((i) => i !== player.index)
  for (let i = shuffleBag.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1))
    ;[shuffleBag[i], shuffleBag[j]] = [shuffleBag[j], shuffleBag[i]]
  }
}

function pickShuffle(): number {
  fillShuffle()
  return shuffleBag.pop() ?? 0
}

export async function next(auto = false) {
  if (!player.queue.length) return
  if (auto && player.mode === 'one') {
    start(player.index)
    return
  }
  if (player.mode === 'shuffle' && player.queue.length > 1) {
    start(pickShuffle())
    return
  }
  if (player.index + 1 < player.queue.length) {
    start(player.index + 1)
    return
  }
  if (player.radio) {
    const version = sourceVersion
    await extendRadio()
    if (sourceVersion !== version) return
    if (player.index + 1 < player.queue.length) start(player.index + 1)
    return
  }
  if (player.mode === 'loop' || !auto) start(0)
  else {
    player.playing = false
    flushPlay()
  }
}

export function prev() {
  if (player.time > 4) {
    seek(0)
    return
  }
  start(player.index > 0 ? player.index - 1 : player.queue.length - 1)
}

export function seek(t: number) {
  const cur = current.value
  if (!cur || cur.live) return
  t = Math.max(0, Math.min(t, player.duration || t))
  const local = t - player.offset
  const s = audio.seekable
  for (let i = 0; i < s.length; i++) {
    if (local >= s.start(i) && local <= s.end(i) && local >= 0) {
      audio.currentTime = local
      player.time = t
      return
    }
  }
  load(t, !audio.paused || player.playing)
}

export function setVolume(v: number) {
  player.volume = Math.max(0, Math.min(1, v))
  applyVolume()
  player.muted = false
  audio.muted = false
  localStorage.setItem('smplayer.volume', String(player.volume))
}

export function toggleMute() {
  player.muted = !player.muted
  audio.muted = player.muted
}

const MODES: PlayMode[] = ['loop', 'order', 'one', 'shuffle']
export const modeName: Record<PlayMode, string> = { loop: '列表循环', order: '顺序播放', one: '单曲循环', shuffle: '随机播放' }
export function cycleMode() {
  player.mode = MODES[(MODES.indexOf(player.mode) + 1) % MODES.length]
  shuffleBag = []
  localStorage.setItem('smplayer.mode', player.mode)
  toast(modeName[player.mode])
  persistSoon()
}

/** 随心听: endless radio seeded from a track or artist */
export async function startRadio(seed: { artist?: number; track?: number } = {}) {
  const ts = await api.radio(seed)
  if (!ts.length) {
    toast('暂时没有可推荐的歌曲')
    return
  }
  playList(ts, 0, { radio: true })
  toast('随心听：根据你的口味持续推荐')
}

async function extendRadio() {
  const cur = current.value
  const version = sourceVersion
  try {
    const ts = await api.radio({ track: cur?.id })
    if (version !== sourceVersion) return
    const have = new Set(player.queue.map((t) => t.id))
    player.queue.push(...ts.filter((t) => !have.has(t.id)))
  } catch {
    /* ignore */
  }
}

// --- play reporting ---

function flushPlay() {
  const t = current.value
  if (t && !t.src && !reported && playedMs > 30000) {
    reported = true
    api.recordPlay(t.id, Math.round(playedMs)).catch(() => {})
  }
}

function tick() {
  const now = performance.now()
  if (player.playing && !player.loading && lastTick) playedMs += now - lastTick
  lastTick = now
  const t = current.value
  if (t && !t.src && !reported && (playedMs > 30000 || (player.duration > 0 && playedMs > player.duration * 500))) {
    reported = true
    api.recordPlay(t.id, Math.round(playedMs)).catch(() => {})
  }
}

// --- prefetch the next track: transcodes get cached, direct files get their
// first MB stored on the server, so the next song starts at once ---

let prefetched = -1
function upcoming(): Track | undefined {
  const q = player.queue
  if (player.mode === 'one' || q.length < 2) return undefined
  if (player.mode === 'shuffle') {
    fillShuffle()
    return q[shuffleBag[shuffleBag.length - 1]]
  }
  if (player.index + 1 < q.length) return q[player.index + 1]
  return player.mode === 'loop' ? q[0] : undefined
}
function maybePrefetch() {
  const n = upcoming()
  if (!n || n.src || prefetched === n.id) return
  if (player.time < Math.min(player.duration * 0.5 || 10, 10)) return
  prefetched = n.id
  fetch(`/api/stream/${n.id}?q=${quality()}&prefetch=1`, { headers: { Range: 'bytes=0-1' } }).then((r) => r.body?.cancel()).catch(() => {})
}

// --- audio events ---

audio.addEventListener('playing', () => {
  player.playing = true
  player.loading = false
  lastTick = performance.now()
})
audio.addEventListener('pause', () => {
  tick()
  player.playing = false
  if (current.value && audio.hasAttribute('src')) persistSoon()
})
audio.addEventListener('waiting', () => (player.loading = true))
audio.addEventListener('canplay', () => (player.loading = false))
audio.addEventListener('timeupdate', () => {
  if (!current.value || !audio.hasAttribute('src')) return
  player.time = player.offset + audio.currentTime
  if (!player.duration && isFinite(audio.duration) && !current.value?.live) player.duration = audio.duration + player.offset
  tick()
  maybePrefetch()
  persistSoon(15000)
})
audio.addEventListener('progress', () => {
  if (audio.buffered.length) player.buffered = player.offset + audio.buffered.end(audio.buffered.length - 1)
})
audio.addEventListener('ended', () => {
  tick()
  flushPlay()
  next(true)
})
let errorStreak = 0
let retried = ''
audio.addEventListener('error', () => {
  if (!audio.src || !current.value) return
  const version = sourceVersion
  api.me().catch(() => {})
  // a refused or dropped connection: reload once from where playback stopped
  const key = `${current.value.id}`
  if (retried !== key) {
    retried = key
    const at = player.time
    setTimeout(() => version === sourceVersion && load(at > 1 ? at : 0, true), 1200)
    return
  }
  player.loading = false
  player.playing = false
  errorStreak++
  player.error = '播放失败'
  toast(`《${current.value.title}》播放失败${errorStreak < 3 ? '，跳到下一首' : ''}`)
  if (errorStreak < 3) setTimeout(() => version === sourceVersion && next(true), 1500)
})
audio.addEventListener('playing', () => {
  errorStreak = 0
  retried = ''
})

// --- Media Session (lock screen, headphones) ---

function updateMediaSession() {
  const t = current.value
  if (!t || !('mediaSession' in navigator) || typeof MediaMetadata === 'undefined') return
  navigator.mediaSession.metadata = new MediaMetadata({
    title: t.title,
    artist: t.artist,
    album: t.album ?? '',
    artwork: t.src
      ? t.cover
        ? [{ src: t.cover, sizes: '600x600', type: 'image/jpeg' }]
        : []
      : [96, 300, 600].map((s) => ({ src: trackCover(t, s), sizes: `${s}x${s}`, type: 'image/jpeg' })),
  })
}

if ('mediaSession' in navigator) {
  const ms = navigator.mediaSession
  const actions: Partial<Record<MediaSessionAction, MediaSessionActionHandler>> = {
    play: () => { if (audio.paused) toggle() },
    pause: () => audio.pause(),
    previoustrack: prev,
    nexttrack: () => next(),
    seekto: (d) => d.seekTime !== undefined && seek(d.seekTime),
  }
  for (const action of Object.keys(actions) as MediaSessionAction[]) {
    try { ms.setActionHandler(action, actions[action]!) } catch { /* unsupported */ }
  }
  watch(
    () => [player.time, player.duration] as const,
    ([t, d]) => {
      if (d > 0 && t <= d) {
        try {
          ms.setPositionState({ duration: d, position: Math.min(t, d), playbackRate: 1 })
        } catch {
          /* ignore */
        }
      }
    },
  )
}

// --- persistence: localStorage now, server (cross-device) debounced ---

let persistTimer: number | undefined
let lastServerSave = 0
let changed = false
function snapshot(): PlayerSnapshot {
  // 电台、播客单集不进跨设备的播放队列（App 那边也认不出）
  const own = player.queue.filter((t) => !t.src)
  const cur = current.value
  const index = cur && !cur.src ? player.queue.slice(0, player.index).filter((t) => !t.src).length : -1
  const first = Math.max(0, Math.min(index - 999, own.length - 2000))
  return { ids: own.slice(first, first + 2000).map((t) => t.id), index: Math.max(0, index - first), position: index >= 0 ? Math.floor(player.time) : 0, mode: player.mode, at: Date.now(), user: session.me?.id }
}

/** Signing out: forget this account's queue on this browser and stop pending saves. */
export function forgetPlayer() {
  sourceVersion++
  changed = false
  clearTimeout(persistTimer)
  persistTimer = undefined
  localStorage.removeItem('smplayer.player')
  audio.pause()
  audio.removeAttribute('src')
  audio.load()
  player.queue = []
  player.index = -1
  player.playing = false
  if ('mediaSession' in navigator) navigator.mediaSession.metadata = null
}

export async function signOut() {
  try {
    await api.logout()
    session.me = null
    forgetPlayer()
    location.replace('/login')
  } catch (e) {
    toast(`退出失败：${(e as Error).message}`)
  }
}

function persistSoon(minGap = 0) {
  if (!session.me) return
  changed = true
  if (minGap && (persistTimer !== undefined || Date.now() - lastServerSave < minGap)) return
  const s = snapshot()
  localStorage.setItem('smplayer.player', JSON.stringify(s))
  clearTimeout(persistTimer)
  persistTimer = window.setTimeout(() => {
    persistTimer = undefined
    lastServerSave = Date.now()
    changed = false
    if (session.me) api.putPlayer(snapshot()).catch(() => { changed = true })
  }, 3000)
}

window.addEventListener('pagehide', () => {
  flushPlay()
  if (session.me && changed) {
    const body = JSON.stringify(snapshot())
    localStorage.setItem('smplayer.player', body)
    fetch('/api/player', { method: 'PUT', headers: { 'X-SMPlayer': '1', 'X-SMPlayer-User': String(session.me.id), 'Content-Type': 'application/json' }, body, keepalive: true }).catch(() => {})
  }
})

/** Restore the last queue (newest of this device and the server). */
export async function restore() {
  const version = sourceVersion
  let snap: PlayerSnapshot | null = null
  try {
    snap = JSON.parse(localStorage.getItem('smplayer.player') ?? 'null')
  } catch {
    snap = null
  }
  // a queue saved on this browser by another account (or before accounts were recorded)
  if (snap && snap.user !== session.me?.id) snap = null
  try {
    const remote = await api.getPlayer()
    if (remote.state && (!snap || (remote.state.at ?? 0) > (snap.at ?? 0))) snap = remote.state
  } catch {
    /* offline */
  }
  if (!snap || !snap.ids?.length) return
  // the user already started something while we were asking the server: keep it
  if (player.queue.length || version !== sourceVersion) return
  const first = Math.max(0, Math.min(snap.index - 999, snap.ids.length - 2000))
  const ids = snap.ids.slice(first, first + 2000)
  const tracks = await api.tracks(ids)
  if (!tracks.length || player.queue.length || version !== sourceVersion) return
  player.queue = tracks
  player.mode = snap.mode || player.mode
  const curID = snap.ids[snap.index]
  const occurrence = ids.slice(0, snap.index - first).filter((id) => id === curID).length
  let seen = 0
  const i = tracks.findIndex((t) => t.id === curID && seen++ === occurrence)
  player.index = i >= 0 ? i : 0
  player.time = i >= 0 ? snap.position : 0
  player.duration = (current.value?.duration_ms ?? 0) / 1000
  player.offset = 0
  updateMediaSession()
  // do not autoplay; toggle() loads from player.time
  audio.removeAttribute('src')
}

// keyboard shortcuts
window.addEventListener('keydown', (e) => {
  const el = e.target as HTMLElement
  if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.isContentEditable)) return
  if (e.metaKey || e.ctrlKey || e.altKey) return
  switch (e.key) {
    case ' ':
      e.preventDefault()
      toggle()
      break
    case 'ArrowRight':
      if (e.shiftKey) next()
      else seek(player.time + 10)
      break
    case 'ArrowLeft':
      if (e.shiftKey) prev()
      else seek(player.time - 10)
      break
    case 'ArrowUp':
      e.preventDefault()
      setVolume(player.volume + 0.05)
      break
    case 'ArrowDown':
      e.preventDefault()
      setVolume(player.volume - 0.05)
      break
    case 'l':
    case 'L':
      player.showNowPlaying = !player.showNowPlaying
      break
  }
})

/** reload the current stream (e.g. after a quality change) */
export function reloadCurrent() {
  if (current.value && audio.src) load(player.time, !audio.paused)
}
