<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { Compass, Mic2, Heart, ListMusic, CircleUserRound } from 'lucide-vue-next'

const route = useRoute()
// pages reached from the 我的 tab keep it highlighted
const mine = computed(() => ['me', 'settings', 'history', 'stats', 'videos', 'albums', 'daily', 'smart', 'smartPlaylist', 'radios', 'podcasts', 'podcast', 'review', 'equalizer'].includes(String(route.name)))
</script>

<template>
  <nav class="tabs" aria-label="主导航">
    <RouterLink to="/" exact-active-class="on"><Compass :size="22" /><span>发现</span></RouterLink>
    <RouterLink to="/artists" active-class="on"><Mic2 :size="22" /><span>歌手</span></RouterLink>
    <RouterLink to="/likes" active-class="on"><Heart :size="22" fill="currentColor" /><span>喜欢</span></RouterLink>
    <RouterLink to="/playlists" active-class="on"><ListMusic :size="22" /><span>歌单</span></RouterLink>
    <RouterLink to="/me" :class="{ on: mine }"><CircleUserRound :size="22" /><span>我的</span></RouterLink>
  </nav>
</template>

<style scoped>
.tabs {
  display: none;
}
/* the apps' floating tab bar: a glass pill, the current tab in a soft capsule */
@media (max-width: 860px) {
  .tabs {
    position: fixed;
    left: 14px;
    right: 14px;
    bottom: calc(8px + env(safe-area-inset-bottom));
    z-index: 45;
    display: grid;
    grid-template-columns: repeat(5, 1fr);
    height: 58px;
    padding: 4px;
    border-radius: 29px;
    background: var(--glass);
    -webkit-backdrop-filter: blur(24px) saturate(1.6);
    backdrop-filter: blur(24px) saturate(1.6);
    border: 1px solid var(--line);
    box-shadow: 0 8px 28px rgba(0, 0, 0, 0.14);
  }
  a {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 1px;
    border-radius: 25px;
    font-size: 10px;
    font-weight: 600;
    color: var(--text);
  }
  a.on {
    color: var(--accent);
    background: var(--bg-active);
  }
}
</style>
