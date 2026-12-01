<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import Sidebar from './components/Sidebar.vue'
import TopBar from './components/TopBar.vue'
import PlayerBar from './components/PlayerBar.vue'
import NowPlaying from './components/NowPlaying.vue'
import QueueDrawer from './components/QueueDrawer.vue'
import TrackMenu from './components/TrackMenu.vue'
import AddToPlaylist from './components/AddToPlaylist.vue'
import VideoPlayer from './components/VideoPlayer.vue'
import MobileTabs from './components/MobileTabs.vue'
import { session } from './stores/session'
import { player, restore } from './stores/player'
import './stores/eq'
import { ui } from './stores/ui'

const route = useRoute()
const shell = computed(() => !route.meta.public && !!session.me)
// 到期前 7 天提醒一次（每次打开网页可以点掉）
const dismissed = ref(false)
const expiring = computed(() => !dismissed.value && session.me?.days_left != null && session.me.days_left <= 7)

let restored = false
watch(
  () => session.me,
  (me) => {
    if (me && !restored) {
      restored = true
      restore().catch(() => {})
    }
  },
)
onMounted(() => {
  if (session.me && !restored) {
    restored = true
    restore().catch(() => {})
  }
})
</script>

<template>
  <div v-if="shell" class="shell" :class="{ 'has-player': player.queue.length > 0 }">
    <Sidebar class="shell-side" />
    <div class="shell-main">
      <TopBar />
      <main class="shell-view">
        <div v-if="expiring" class="expiring" role="status">
          账号还有 {{ session.me?.days_left }} 天到期（{{ session.me?.expires }}），到期后不能登录和播放，请联系管理员续期。
          <button aria-label="知道了" @click="dismissed = true">知道了</button>
        </div>
        <RouterView v-slot="{ Component }">
          <KeepAlive :include="['Home', 'Artists', 'Albums']" :max="6">
            <component :is="Component" :key="route.params.id ? route.path : undefined" />
          </KeepAlive>
        </RouterView>
      </main>
    </div>
    <PlayerBar />
    <MobileTabs />
    <Transition name="np"><NowPlaying v-if="player.showNowPlaying" /></Transition>
    <Transition name="drawer"><QueueDrawer v-if="player.showQueue" /></Transition>
    <TrackMenu v-if="ui.menu" :key="ui.menuVersion" />
    <AddToPlaylist v-if="ui.addToPlaylist" />
    <VideoPlayer v-if="ui.video" />
  </div>
  <RouterView v-else />
  <div class="toasts">
    <TransitionGroup name="toast">
      <div v-for="t in ui.toasts" :key="t.id" class="toast">{{ t.text }}</div>
    </TransitionGroup>
  </div>
</template>

<style>
.shell {
  display: grid;
  grid-template-columns: var(--sidebar) 1fr;
  height: 100vh;
  height: 100dvh;
}
.shell-side {
  grid-row: 1;
}
.shell-main {
  display: flex;
  flex-direction: column;
  min-width: 0;
  overflow: hidden;
}
.shell-view {
  flex: 1;
  overflow-y: auto;
  overflow-x: hidden;
}
.shell.has-player .shell-view {
  padding-bottom: var(--bar);
}
.expiring {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 16px;
  margin: 16px 32px 0;
  padding: 10px 14px;
  border-radius: 12px;
  background: var(--accent-soft);
  color: var(--text);
  font-size: 13px;
}
.expiring button {
  min-height: 32px;
  padding: 0 12px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--bg-elev);
  font-weight: 600;
}
.toasts {
  position: fixed;
  left: 50%;
  top: 72px;
  transform: translateX(-50%);
  z-index: 1000;
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: center;
  pointer-events: none;
}
.toast {
  background: rgba(30, 30, 34, 0.94);
  color: #fff;
  padding: 9px 18px;
  border-radius: 999px;
  font-size: 13px;
  box-shadow: var(--shadow);
  backdrop-filter: blur(10px);
}
.toast-enter-from,
.toast-leave-to {
  opacity: 0;
  transform: translateY(-8px);
}
.toast-enter-active,
.toast-leave-active {
  transition: all 0.2s;
}
.np-enter-from,
.np-leave-to {
  transform: translateY(100%);
}
.np-enter-active,
.np-leave-active {
  transition: transform 0.32s cubic-bezier(0.2, 0.8, 0.2, 1);
}
.drawer-enter-from,
.drawer-leave-to {
  transform: translateX(100%);
}
.drawer-enter-active,
.drawer-leave-active {
  transition: transform 0.25s ease;
}
@media (max-width: 860px) {
  .shell {
    grid-template-columns: 1fr;
  }
  .shell-side {
    display: none;
  }
  .expiring {
    margin: 12px 16px 0;
  }
  .shell-view {
    padding-bottom: calc(76px + env(safe-area-inset-bottom));
  }
  .shell.has-player .shell-view {
    padding-bottom: calc(var(--bar) + 84px + env(safe-area-inset-bottom));
  }
}
</style>
