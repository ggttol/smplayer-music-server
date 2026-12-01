// Client for the SMPlayer admin API (/api/admin/*). Same origin as the
// server; the session cookie is the player's.
import { session } from './ui'

export interface Me {
  id: number
  username: string
  is_admin: boolean
}
export interface Job {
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
export interface AuthMode {
  open_signup: boolean
  library_mode: 'local' | 'cd2'
  online_metadata: boolean
  source_url: string
  setup_needed?: boolean
}
export interface Status {
  version: string
  library_mode: 'local' | 'cd2'
  storage_ready: boolean
  online_metadata: boolean
  source_url: string
  counts: Record<string, number>
  jobs: Job[]
  cache_bytes: number
  cache_files: number
  cache_max: number
  cd2_ready: boolean
  imported_at: string
  catalog_time: string
  scan_at: string
  scan_msg: string
  scanning: boolean
  can_scan: boolean
  can_import: boolean
  users: { total: number; admins: number; disabled: number; expired: number; expiring: number; unused: number }
  next_expiry: { date: string | null; count: number }
}
export interface Live {
  user_id: number
  username: string
  client: string
  track_id: number
  title: string
  artist: string
  at: string
  playing: boolean
}
export interface User {
  id: number
  username: string
  is_admin: boolean
  disabled: boolean
  created_at: string
  expires: string | null
  expired: boolean
  days_left: number | null
  plays: number
  last_played?: string | null
  last_active?: string | null
  devices: string[]
}
export interface UserDetail extends Omit<User, 'devices' | 'plays' | 'last_played' | 'last_active'> {
  invited: boolean
  sessions: { id: string; name: string; created_at: string; last_seen: string; ip: string }[]
  devices: { client: string; first_seen: string; last_seen: string; ip: string }[]
  recent: { title: string; artist: string; played_at: string }[]
}
export interface NewAccount {
  id: number
  username: string
  password: string
}
export interface Invite {
  code: string
  created_at: string
  expires_at: string
  used_at?: string | null
  used_by?: string | null
  expired: boolean
}
export interface Failure {
  at: string
  item: string
  error: string
}
export interface Lyric {
  id: number
  title: string
  artist: string
  album: string
  source: string
  source_name: string
  status: 'synced' | 'plain' | 'none' | 'rejected' | 'retry' | 'removed' | 'pending'
  note: string
  fetched_at: string
  yue: boolean
  lrc?: string
}
export interface Settings {
  scan_workers: number
  scan_yield: boolean
  cd2_interval: number
  cache_max_gb: number
  lyrics_proxy: string
  open_signup: boolean
  expiry_days: number
}
export interface SettingsReply {
  settings: Settings
  fixed: [string, string][]
  library_mode: 'local' | 'cd2'
  online_metadata: boolean
}
export interface Backups {
  items: { name: string; size: number; at: string }[]
  keep: number
}

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
    public needConfirm = false,
  ) {
    super(message)
  }
}

/** called when the server says the session is gone (401) */
export const onSignedOut: { fn: () => void } = { fn: () => {} }

async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch('/api' + path, {
      method,
      credentials: 'same-origin',
      headers: { 'X-SMPlayer': '1', ...(session.me ? { 'X-SMPlayer-User': String(session.me.id) } : {}), ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, '连不上服务器')
  }
  if (session.me && ((res.status === 401 && !path.startsWith('/auth/') && path !== '/setup') || (res.status === 403 && path.startsWith('/admin/')))) onSignedOut.fn()
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new ApiError(res.status, data?.error ?? `出错了（${res.status}）`, !!data?.need_confirm)
  return data as T
}

export const api = {
  me: () => req<Me>('GET', '/me'),
  authMode: () => req<AuthMode>('GET', '/auth/mode'),
  setup: (code: string, username: string, password: string) => req<Me>('POST', '/setup', { code, username, password }),
  login: (username: string, password: string) => req<Me>('POST', '/auth/login', { username, password }),
  logout: () => req<unknown>('POST', '/auth/logout'),

  status: () => req<Status>('GET', '/admin/status'),
  live: () => req<Live[]>('GET', '/admin/live'),
  job: (name: string, action: 'pause' | 'resume' | 'kick') => req<unknown>('POST', `/admin/jobs/${name}/${action}`),
  failures: (name: string) => req<Failure[]>('GET', `/admin/jobs/${name}/failures`),
  importCatalog: () => req<{ result: string }>('POST', '/admin/import'),
  scanLibrary: (allowRemovals = false) => req<{ result: string }>('POST', '/admin/scan', allowRemovals ? { allow_removals: true } : undefined),

  users: () => req<User[]>('GET', '/admin/users'),
  user: (id: number) => req<UserDetail>('GET', `/admin/users/${id}`),
  updateUser: (id: number, p: { disabled?: boolean; is_admin?: boolean; password?: string; username?: string; expires?: string; days?: number }) =>
    req<unknown>('PATCH', `/admin/users/${id}`, p),
  batch: (p: { ids: number[]; action: 'disable' | 'enable' | 'expires' | 'extend'; expires?: string; days?: number }) =>
    req<{ changed: number }>('POST', '/admin/users/batch', p),
  createUsers: (prefix: string, count: number) => req<NewAccount[]>('POST', '/admin/users', { prefix, count }),
  kick: (id: number, sid: string) => req<unknown>('DELETE', `/admin/users/${id}/sessions/${sid}`),
  invites: () => req<Invite[]>('GET', '/admin/invites'),
  createInvite: (days: number) => req<{ code: string }>('POST', '/admin/invites', { days }),

  lyrics: (q: string, filter: string) => req<{ items: Lyric[]; more: boolean }>('GET', `/admin/lyrics?q=${encodeURIComponent(q)}&filter=${filter}`),
  lyricsCounts: (fresh = false) => req<Record<string, number>>('GET', '/admin/lyrics/counts' + (fresh ? '?fresh=1' : '')),
  lyric: (id: number) => req<Lyric>('GET', `/admin/lyrics/${id}`),
  refetchLyric: (id: number, other: boolean) => req<Lyric>('POST', `/admin/lyrics/${id}/refetch`, { other }),
  removeLyric: (id: number) => req<Lyric>('DELETE', `/admin/lyrics/${id}`),

  settings: () => req<SettingsReply>('GET', '/admin/settings'),
  saveSettings: (s: Settings) => req<SettingsReply>('PUT', '/admin/settings', s),
  backups: () => req<Backups>('GET', '/admin/backups'),
  backupNow: () => req<Backups>('POST', '/admin/backups'),
  clearCache: () => req<{ freed: number; files: number }>('POST', '/admin/cache/clear'),
}
