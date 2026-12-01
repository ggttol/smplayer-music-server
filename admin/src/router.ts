import { createRouter, createWebHistory } from 'vue-router'
import { api, onSignedOut } from './api'
import { session } from './ui'

export const router = createRouter({
  history: createWebHistory('/admin/'),
  scrollBehavior: () => ({ top: 0 }),
  routes: [
    { path: '/login', name: 'login', component: () => import('./views/Login.vue'), meta: { public: true } },
    { path: '/', name: 'overview', component: () => import('./views/Overview.vue') },
    { path: '/users', name: 'users', component: () => import('./views/Users.vue') },
    { path: '/jobs', name: 'jobs', component: () => import('./views/Jobs.vue') },
    { path: '/lyrics', name: 'lyrics', component: () => import('./views/Lyrics.vue') },
    { path: '/system', name: 'system', component: () => import('./views/System.vue') },
    { path: '/:rest(.*)', redirect: '/' },
  ],
})

router.beforeEach(async (to) => {
  if (!session.ready) {
    const mode = api
      .authMode()
      .then((m) => {
        session.setupNeeded = !!m.setup_needed
      })
      .catch(() => {})
    try {
      session.me = await api.me()
    } catch {
      session.me = null
    }
    await mode
    session.ready = true
  }
  const ok = !!session.me?.is_admin
  if (!to.meta.public && !ok) return { name: 'login' }
  if (to.meta.public && ok) return { name: 'overview' }
})

onSignedOut.fn = () => {
  session.me = null
  if (router.currentRoute.value.name !== 'login') router.replace({ name: 'login' })
}
