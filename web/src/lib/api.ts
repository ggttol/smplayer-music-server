// Typed client for the Music JSON API.
import { session } from '../stores/session'

export interface Artist {
  id: number
  name: string
  initial: string
  region: string
  kind?: string
  n_albums: number
  n_tracks: number
  n_videos: number
  cover_album_id?: number
  has_image?: boolean
  image_v?: string
  starred: boolean
}

export interface Album {
  id: number
  title: string
  artist_id?: number
  artist: string
  year?: number
  edition?: string
  format?: string
  kind: string
  n_tracks: number
  duration_ms: number
  lossless: boolean
  hires: boolean
  has_cover: boolean
  added_at: string
  starred: boolean
}

export interface Track {
  id: number
  title: string
  artist: string
  artists: string[]
  artist_id?: number
  album_id?: number
  album?: string
  year?: number
  disc?: number
  track_no?: number
  duration_ms: number
  ext: string
  size: number
  lossless: boolean
  cue?: boolean
  role: string
  starred: boolean
  sample_rate?: number
  bits?: number
  gain_db?: number // ReplayGain 2.0（-18 LUFS），听过的歌才有
  peak?: number
  played_at?: string
  count?: number
  why?: string // 每日推荐里为什么推这首（“常听 张学友”“好久没听”）
  // 不是曲库里的歌（网络电台、播客单集）：直接放 src，封面用 cover
  src?: string
  cover?: string
  live?: boolean
}

export interface Video {
  fid: string
  title: string
  artist_id?: number
  artist: string
  ext: string
  size: number
}

export interface Playlist {
  id: number
  name: string
  comment: string
  public: boolean
  owner: string
  owner_id: number
  n_tracks: number
  duration_ms: number
  cover_track?: number
  created_at: string
  updated_at: string
}

/** 精选歌单：服务器每周从网易云公开歌单汇总，只收曲库里有的歌 */
export interface Mix {
  id: string
  name: string
  category: string
  running: boolean
  n_tracks: number
  playlists: number
  updated: string
  cover_track?: number
}

export interface MixSource {
  id: number
  name: string
  plays: number
}

export interface Me {
  id: number
  username: string
  display_name: string
  is_admin: boolean
  settings: Settings
  /** 账号到期日（当天还能用），没有就是永久 */
  expires?: string | null
  days_left?: number | null
}

export interface Settings {
  quality?: Quality
  theme?: 'dark' | 'light' | 'auto'
  online_lyrics?: boolean
  normalize?: boolean
}

export type Quality = 'orig' | 'lossless' | 'high' | 'low'

export interface SearchResult {
  artists: Artist[]
  albums: Album[]
  tracks: Track[]
  album_tracks?: Track[]
}

export interface Home {
  daily?: Track[]
  recent_albums?: Album[]
  random_albums?: Album[]
  hires_albums?: Album[]
  new_albums?: Album[]
  artists?: Artist[]
  regions: { name: string; artists: number; tracks: number }[]
  counts: Record<string, number>
}

export interface RadioStation {
  id: number
  name: string
  stream_url: string
  home_url: string
}

export interface PodcastEpisode {
  id: number
  channel_id: number
  channel?: string
  title: string
  description: string
  published: string
  duration: number
  mime: string
  size: number
}

export interface PodcastChannel {
  id: number
  url: string
  title: string
  description: string
  image_url?: string
  status: 'new' | 'completed' | 'error'
  error?: string
  refreshed_at?: string
  n_episodes: number
  episodes?: PodcastEpisode[]
}

/** 智能歌单规则：和 App 的 SmartPlaylist 同一份 JSON，存在账号里 */
export interface SmartRule {
  id: string
  name: string
  icon?: string
  source: 'library' | 'starred' | 'newestAlbums' | 'frequentAlbums' | 'recentAlbums' | 'highestAlbums'
  genre?: string
  fromYear?: number
  toYear?: number
  minRating: number
  skipPlayedDays: number
  losslessOnly: boolean
  hiResOnly: boolean
  order: 'random' | 'newest' | 'oldest' | 'mostPlayed' | 'leastPlayed' | 'title'
  limit: number
}

export interface Stats {
  plays: number
  ms_played: number
  tracks: number
  artists: number
  top_tracks: Track[]
  top_artists: { id: number; name: string; count: number }[]
  top_albums: { id: number; name: string; artist?: string; count: number }[]
  hours: number[]
  months: number[]
  busiest_day?: string
  busiest_day_plays?: number
  first_track?: Track
  first_at?: string
}

export class ApiError extends Error {
  constructor(public status: number, message: string) {
    super(message)
  }
}

let onUnauthorized: (() => void) | null = null
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn
}

async function req<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const init: RequestInit = { method, signal, headers: { 'X-SMPlayer': '1' }, credentials: 'same-origin' }
  if (session.me) (init.headers as Record<string, string>)['X-SMPlayer-User'] = String(session.me.id)
  if (body !== undefined) {
    ;(init.headers as Record<string, string>)['Content-Type'] = 'application/json'
    init.body = JSON.stringify(body)
  }
  const r = await fetch(path, init)
  if (!r.ok) {
    let msg = r.statusText
    try {
      msg = (await r.json()).error ?? msg
    } catch {
      /* not json */
    }
    if (r.status === 401 && onUnauthorized && !path.startsWith('/api/auth/') && path !== '/api/setup') onUnauthorized()
    throw new ApiError(r.status, msg)
  }
  return r.json() as Promise<T>
}

const get = <T>(p: string) => req<T>('GET', p)
const qs = (o: Record<string, string | number | undefined>) => {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== '') p.set(k, String(v))
  const s = p.toString()
  return s ? '?' + s : ''
}

export interface AuthMode {
  open_signup: boolean
  library_mode?: 'local' | 'cd2'
  online_metadata?: boolean
  source_url?: string
  setup_needed?: boolean
}

export const api = {
  login: (username: string, password: string) => req<Me>('POST', '/api/auth/login', { username, password }),
  authMode: () => get<AuthMode>('/api/auth/mode'),
  setup: (code: string, username: string, password: string) => req<Me>('POST', '/api/setup', { code, username, password }),
  register: (code: string, username: string, password: string) => req<Me>('POST', '/api/auth/register', { code, username, password }),
  logout: () => req('POST', '/api/auth/logout'),
  me: () => get<Me>('/api/me'),
  saveSettings: (s: Settings) => req('PUT', '/api/me/settings', s),
  changePassword: (old: string, nw: string) => req('POST', '/api/me/password', { old, new: nw }),
  changeUsername: (username: string, password: string) => req('POST', '/api/me/username', { username, password }),

  home: () => get<Home>('/api/home'),
  artists: (o: { initial?: string; region?: string; kind?: string; sort?: string; offset?: number; limit?: number }) => get<Artist[]>('/api/artists' + qs(o)),
  artist: (id: number) => get<{ artist: Artist; albums: Album[]; top: Track[]; videos: Video[]; n_singles: number }>(`/api/artists/${id}`),
  artistTracks: (id: number, scope: string, offset = 0, limit = 200) => get<Track[]>(`/api/artists/${id}/tracks` + qs({ scope, offset, limit })),
  albums: (o: { type?: string; region?: string; offset?: number; limit?: number }) => get<Album[]>('/api/albums' + qs(o)),
  album: (id: number) => get<{ album: Album; tracks: Track[] }>(`/api/albums/${id}`),
  tracks: (ids: number[]) => req<Track[]>('POST', '/api/tracks/batch', { ids }),
  search: (q: string, suggest = false, n = 40, split = false, offset = 0, signal?: AbortSignal) =>
    req<SearchResult>('GET', '/api/search' + qs({ q, suggest: suggest ? 1 : undefined, n, split: split ? 1 : undefined, offset }), undefined, signal),
  random: (n = 50, region?: string, artist?: number) => get<Track[]>('/api/random' + qs({ n, region, artist })),
  radio: (seed: { artist?: number; track?: number }) => get<Track[]>('/api/radio' + qs(seed)),
  daily: () => get<Track[]>('/api/daily'),
  videos: (artist?: number, offset = 0, limit = 100) => get<Video[]>('/api/videos' + qs({ artist, offset, limit })),
  lyrics: (id: number, refresh = false) => get<{ source: string; lrc: string; synced: boolean }>(`/api/lyrics/${id}` + qs({ refresh: refresh ? 1 : undefined })),

  favorites: <T>(kind: 'track' | 'album' | 'artist') => get<T[]>(`/api/favorites/${kind}`),
  star: (kind: 'track' | 'album' | 'artist', id: number, on: boolean) => req<{ starred: boolean }>(on ? 'PUT' : 'DELETE', `/api/favorites/${kind}/${id}`),

  playlists: () => get<Playlist[]>('/api/playlists'),
  playlist: (id: number) => get<{ playlist: Playlist; tracks: Track[] }>(`/api/playlists/${id}`),
  createPlaylist: (name: string, track_ids: number[] = []) => req<Playlist>('POST', '/api/playlists', { name, track_ids }),
  updatePlaylist: (id: number, p: { name?: string; comment?: string; public?: boolean }) => req('PATCH', `/api/playlists/${id}`, p),
  deletePlaylist: (id: number) => req('DELETE', `/api/playlists/${id}`),
  addToPlaylist: (id: number, track_ids: number[]) => req('POST', `/api/playlists/${id}/tracks`, { track_ids }),
  setPlaylistTracks: (id: number, track_ids: number[]) => req('PUT', `/api/playlists/${id}/tracks`, { track_ids }),

  mixes: () => get<Mix[]>('/api/mixes'),
  mix: (id: string, shuffle = false) => get<{ mix: Mix; tracks: Track[] }>(`/api/mixes/${id}` + qs({ shuffle: shuffle ? 1 : undefined })),
  mixSources: (id: string) => get<MixSource[]>(`/api/mixes/${id}/sources`),

  recordPlay: (track_id: number, ms_played: number) => req('POST', '/api/plays', { track_id, ms_played }),
  history: (offset = 0, limit = 200) => get<Track[]>('/api/history' + qs({ offset, limit })),
  stats: (days = 365, year?: number) => get<Stats>('/api/stats' + qs({ days, year })),

  ratings: () => get<Record<'track' | 'album' | 'artist', Record<string, number>>>('/api/ratings'),
  setRating: (kind: 'track' | 'album' | 'artist', id: number, rating: number) => req('PUT', `/api/ratings/${kind}/${id}`, { rating }),
  smartRules: () => get<{ updated_at: string; value: SmartRule[] | null }>('/api/me/data/smart'),
  saveSmartRules: (rules: SmartRule[]) => req('PUT', '/api/me/data/smart', rules),
  smartTracks: (rule: SmartRule) => req<Track[]>('POST', '/api/smart/generate', rule),

  radios: () => get<RadioStation[]>('/api/radios'),
  saveRadio: (st: Partial<RadioStation>) => (st.id ? req('PUT', `/api/radios/${st.id}`, st) : req<{ id: number }>('POST', '/api/radios', st)),
  deleteRadio: (id: number) => req('DELETE', `/api/radios/${id}`),

  podcasts: () => get<PodcastChannel[]>('/api/podcasts'),
  podcast: (id: number) => get<PodcastChannel>(`/api/podcasts/${id}`),
  addPodcast: (url: string) => req<{ id: number }>('POST', '/api/podcasts', { url }),
  deletePodcast: (id: number) => req('DELETE', `/api/podcasts/${id}`),
  refreshPodcast: (id?: number) => req('POST', id ? `/api/podcasts/${id}/refresh` : '/api/podcasts/refresh'),
  newestEpisodes: (n = 20) => get<PodcastEpisode[]>('/api/podcasts/newest' + qs({ n })),
  getPlayer: () => get<{ updated_at?: string; state: PlayerSnapshot | null }>('/api/player'),
  putPlayer: (s: PlayerSnapshot) => req('PUT', '/api/player', s),

}

export interface PlayerSnapshot {
  ids: number[]
  index: number
  position: number
  mode: PlayMode
  at: number
  /** who saved it (local copy only): another account's queue is never restored */
  user?: number
}

export type PlayMode = 'order' | 'loop' | 'one' | 'shuffle'

export interface JobStatus {
  name: string
  title: string
  running: boolean
  paused: boolean
  done: number
  failed: number
  pending: number
  last_error?: string
  last_item?: string
  updated: string
}

export const videoCoverURL = (fid: string, size = 600) => `/api/cover/video/${fid}?s=${size}`

export const coverURL = (kind: 'album' | 'artist' | 'track', id: number | undefined, size = 300, v?: string) =>
  id ? `/api/cover/${kind}/${id}?s=${size}` + (v ? `&v=${encodeURIComponent(v)}` : '') : ''

export const podcastCoverURL = (id: number, size = 300) => `/api/podcasts/${id}/cover?s=${size}`

/** 封面：电台、播客单集用自己的，曲库歌曲用曲目封面 */
export const trackCover = (t: Track, size = 300) => (t.src ? t.cover ?? '' : coverURL('track', t.id, size))

/** 播客单集 → 播放器里的一项（id 取负数，和曲库歌曲分开） */
export const episodeTrack = (e: PodcastEpisode, channel?: string): Track => ({
  id: -e.id,
  title: e.title,
  artist: channel ?? e.channel ?? '播客',
  artists: [],
  album: channel ?? e.channel,
  duration_ms: e.duration * 1000,
  ext: 'mp3',
  size: e.size,
  lossless: false,
  role: 'podcast',
  starred: false,
  src: `/api/episodes/${e.id}/stream`,
  cover: podcastCoverURL(e.channel_id, 600),
})

/** 网络电台 → 播放器里的一项（服务器转发，https 页面也能放 http 电台） */
export const radioTrack = (st: RadioStation): Track => ({
  id: -1_000_000_000 - st.id,
  title: st.name,
  artist: '网络电台',
  artists: [],
  duration_ms: 0,
  ext: 'mp3',
  size: 0,
  lossless: false,
  role: 'radio',
  starred: false,
  src: `/api/radios/${st.id}/stream`,
  live: true,
})

/** 下载曲库里的一首歌（原始文件；CUE 分轨和 APE 等当场切好转成 FLAC，带歌名、歌手、专辑和封面） */
export function downloadTrack(t: Track) {
  const direct = ['mp3', 'flac', 'm4a', 'ogg', 'wav', 'aac', 'opus'].includes(t.ext) && !t.cue
  const name = `${t.artist} - ${t.title}.${direct ? t.ext : 'flac'}`.replace(/[\\/:*?"<>|]/g, '_')
  const a = document.createElement('a')
  a.href = `/api/download/${t.id}`
  a.download = name
  document.body.appendChild(a)
  a.click()
  a.remove()
}
