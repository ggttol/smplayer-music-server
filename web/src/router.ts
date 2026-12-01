import { createRouter, createWebHistory } from 'vue-router'
import { loadSession, session } from './stores/session'

export const router = createRouter({
  history: createWebHistory(),
  scrollBehavior: (_to, _from, saved) => saved ?? { top: 0 },
  routes: [
    { path: '/login', name: 'login', component: () => import('./views/Login.vue'), meta: { public: true } },
    { path: '/register', name: 'register', component: () => import('./views/Login.vue'), meta: { public: true, register: true } },
    { path: '/', name: 'home', component: () => import('./views/Home.vue') },
    { path: '/daily', name: 'daily', component: () => import('./views/Daily.vue') },
    { path: '/artists', name: 'artists', component: () => import('./views/Artists.vue') },
    { path: '/artist/:id', name: 'artist', component: () => import('./views/Artist.vue') },
    { path: '/albums', name: 'albums', component: () => import('./views/Albums.vue') },
    { path: '/album/:id', name: 'album', component: () => import('./views/Album.vue') },
    { path: '/search', name: 'search', component: () => import('./views/Search.vue') },
    { path: '/likes', name: 'likes', component: () => import('./views/Likes.vue') },
    { path: '/history', name: 'history', component: () => import('./views/History.vue') },
    { path: '/playlists', name: 'playlists', component: () => import('./views/Playlists.vue') },
    { path: '/playlist/:id', name: 'playlist', component: () => import('./views/Playlist.vue') },
    { path: '/mix/:id', name: 'mix', component: () => import('./views/Mix.vue') },
    { path: '/videos', name: 'videos', component: () => import('./views/Videos.vue') },
    { path: '/stats', name: 'stats', component: () => import('./views/Stats.vue') },
    { path: '/me', name: 'me', component: () => import('./views/Me.vue') },
    { path: '/smart', name: 'smart', component: () => import('./views/Smart.vue') },
    { path: '/smart/:id', name: 'smartPlaylist', component: () => import('./views/SmartPlaylist.vue') },
    { path: '/radios', name: 'radios', component: () => import('./views/Radios.vue') },
    { path: '/podcasts', name: 'podcasts', component: () => import('./views/Podcasts.vue') },
    { path: '/podcast/:id', name: 'podcast', component: () => import('./views/Podcast.vue') },
    { path: '/review', name: 'review', component: () => import('./views/Review.vue') },
    { path: '/equalizer', name: 'equalizer', component: () => import('./views/Equalizer.vue') },
    { path: '/settings', name: 'settings', component: () => import('./views/Settings.vue') },
    { path: '/:rest(.*)', redirect: '/' },
  ],
})

router.beforeEach(async (to) => {
  if (!session.ready) await loadSession()
  if (!to.meta.public && !session.me) return { name: 'login', query: to.fullPath !== '/' ? { next: to.fullPath } : {} }
  if (to.meta.public && session.me) return { name: 'home' }
})
