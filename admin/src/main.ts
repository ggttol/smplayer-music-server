import { createApp } from 'vue'
import App from './App.vue'
import { router } from './router'
import './styles.css'

// the same choice as the player (it keeps it in localStorage on this origin)
const dark = matchMedia('(prefers-color-scheme: dark)')
function applyTheme() {
  let pref: string | null = null
  try {
    pref = localStorage.getItem('smplayer.theme')
  } catch {
    /* private window */
  }
  const on = pref === 'dark' || (pref !== 'light' && dark.matches)
  document.documentElement.dataset.theme = on ? 'dark' : 'light'
  document.querySelector('meta[name=theme-color]')?.setAttribute('content', on ? '#121214' : '#ffffff')
}
applyTheme()
dark.addEventListener('change', applyTheme)

createApp(App).use(router).mount('#app')
