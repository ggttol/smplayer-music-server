import { reactive } from 'vue'
import { api, ApiError, type Me, type Settings } from '../lib/api'

export const session = reactive({
  me: null as Me | null,
  ready: false,
  message: '',
  server: {
    library_mode: 'local' as 'local' | 'cd2',
    online_metadata: false,
    source_url: 'https://github.com/ggttol/smplayer-music-server',
  },
})

export async function loadServerInfo() {
  try {
    const m = await api.authMode()
    if (m.library_mode) session.server.library_mode = m.library_mode
    if (typeof m.online_metadata === 'boolean') session.server.online_metadata = m.online_metadata
    if (m.source_url) session.server.source_url = m.source_url
  } catch {
    /* ignore */
  }
}

export async function loadSession() {
  loadServerInfo()
  try {
    session.me = await api.me()
  } catch (e) {
    session.me = null
    if (e instanceof ApiError && e.message !== '请先登录') session.message = e.message
  }
  session.ready = true
  applyTheme()
}

export async function saveSettings(patch: Partial<Settings>) {
  if (!session.me) return
  session.me.settings = { ...session.me.settings, ...patch }
  applyTheme()
  await api.saveSettings(session.me.settings)
}

export function applyTheme() {
  const pref = session.me?.settings.theme ?? (localStorage.getItem('smplayer.theme') as Settings['theme']) ?? 'auto'
  localStorage.setItem('smplayer.theme', pref)
  const dark = pref === 'auto' ? matchMedia('(prefers-color-scheme: dark)').matches : pref !== 'light'
  document.documentElement.dataset.theme = dark ? 'dark' : 'light'
  document.querySelector('meta[name=theme-color]')?.setAttribute('content', dark ? '#121214' : '#ffffff')
}
