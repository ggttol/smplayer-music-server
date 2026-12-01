import { createApp } from 'vue'
import App from './App.vue'
import { router } from './router'
import './styles.css'
import { setUnauthorizedHandler } from './lib/api'
import { session } from './stores/session'
import { forgetPlayer } from './stores/player'

// settings saved before the renames (gtm.*, music.*) move to smplayer.*
try {
  for (let i = localStorage.length - 1; i >= 0; i--) {
    const k = localStorage.key(i)
    const old = k?.startsWith('gtm.') ? 'gtm.' : k?.startsWith('music.') ? 'music.' : null
    if (k && old) {
      const nk = 'smplayer.' + k.slice(old.length)
      if (localStorage.getItem(nk) === null) localStorage.setItem(nk, localStorage.getItem(k) ?? '')
      localStorage.removeItem(k)
    }
  }
} catch {}

setUnauthorizedHandler(() => {
  if (!session.me) return
  session.me = null
  forgetPlayer()
  location.replace('/login?next=' + encodeURIComponent(router.currentRoute.value.fullPath))
})

createApp(App).use(router).mount('#app')

if ('serviceWorker' in navigator && import.meta.env.PROD) {
  navigator.serviceWorker.register('/sw.js').catch(() => {})
}
