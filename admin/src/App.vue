<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Icon from './Icon.vue'
import { api } from './api'
import { attempt, session, toastState } from './ui'

const route = useRoute()
const router = useRouter()
const sourceUrl = ref('https://github.com/ggttol/smplayer-music-server')
onMounted(() => {
  api.authMode().then((m) => {
    if (m.source_url) sourceUrl.value = m.source_url
  }).catch(() => {})
})
const nav = [
  { to: '/', name: 'overview', label: '概览', icon: 'home', size: 18 },
  { to: '/users', name: 'users', label: '用户', icon: 'users', size: 18 },
  { to: '/jobs', name: 'jobs', label: '任务', icon: 'jobs', size: 18 },
  { to: '/lyrics', name: 'lyrics', label: '歌词', icon: 'lyrics', size: 18 },
  { to: '/system', name: 'system', label: '系统', icon: 'system', size: 18 },
]
const bare = computed(() => route.meta.public || !session.me)

async function signOut() {
  if (!await attempt(api.logout)) return
  session.me = null
  router.replace({ name: 'login' })
}
</script>

<template>
  <RouterView v-if="bare" />
  <div v-else class="shell">
    <aside class="side">
      <RouterLink to="/" class="brand">
        <img src="/icon-192.png" alt="" />
        <span class="name">SMPlayer</span>
        <span class="sub">管理后台</span>
      </RouterLink>
      <nav class="links" aria-label="管理后台导航">
        <RouterLink v-for="n in nav" :key="n.name" :to="n.to" class="link" :class="{ on: route.name === n.name }" :aria-current="route.name === n.name ? 'page' : undefined">
          <Icon :name="n.icon" :size="n.size" />
          <span>{{ n.label }}</span>
        </RouterLink>
      </nav>
      <div class="foot">
        <a href="/" class="link">
          <Icon name="out" :size="18" />
          <span>打开播放器</span>
        </a>
        <div class="who">
          <span class="clip">{{ session.me?.username }} · 管理员</span>
          <button @click="signOut">退出</button>
        </div>
        <a :href="sourceUrl" target="_blank" rel="noopener noreferrer" class="src-link">源代码 (AGPL-3.0)</a>
      </div>
    </aside>
    <main class="main"><RouterView /></main>
  </div>
  <div v-if="toastState.text" class="toast" role="status">{{ toastState.text }}</div>
</template>

<style scoped>
.shell {
  position: relative;
  display: flex;
  min-height: 100vh;
}
/* the player's sidebar */
.side {
  flex: 0 0 236px;
  position: sticky;
  top: 0;
  height: 100vh;
  padding: 18px 12px 16px;
  display: flex;
  flex-direction: column;
  background: var(--side);
  border-right: 1px solid var(--line);
}
.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 0 10px 18px;
}
.brand img {
  width: 32px;
  height: 32px;
}
.name {
  font-size: 20px;
  font-weight: 800;
  letter-spacing: 0.3px;
  background: var(--grad);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}
.sub {
  margin-left: auto;
  font-size: 11px;
  font-weight: 700;
  line-height: 18px;
  padding: 0 6px;
  border-radius: 5px;
  color: var(--ink-2);
  background: var(--active);
  white-space: nowrap;
}
.links {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.link {
  display: flex;
  align-items: center;
  gap: 12px;
  height: 40px;
  padding: 0 12px;
  border-radius: 10px;
  color: var(--ink-2);
  transition: background 0.15s, color 0.15s;
}
.link:hover {
  background: var(--hover);
  color: var(--ink);
}
.link.on {
  background: var(--accent-soft);
  color: var(--accent);
  font-weight: 600;
}
.foot {
  margin-top: auto;
  padding-top: 12px;
  border-top: 1px solid var(--line);
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.who {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 0 12px;
  font-size: 12px;
  color: var(--ink-3);
}
.who button {
  min-height: 32px;
  padding: 0 4px;
  color: var(--accent);
}
.who button:hover {
  text-decoration: underline;
  text-underline-offset: 3px;
}
.src-link {
  padding: 2px 12px 0;
  font-size: 11px;
  color: var(--ink-3);
}
.src-link:hover {
  color: var(--ink-2);
  text-decoration: underline;
  text-underline-offset: 3px;
}
.main {
  flex: 1 1 auto;
  min-width: 0;
}
/* a phone: the brand on top, the apps' floating glass tab bar below */
@media (max-width: 860px) {
  .shell {
    flex-direction: column;
  }
  .side {
    display: contents;
  }
  .brand {
    order: 0;
    padding: 12px 16px 0;
  }
  .brand img {
    width: 28px;
    height: 28px;
  }
  .name {
    font-size: 18px;
  }
  .sub {
    margin-left: 0;
  }
  .main {
    order: 1;
    padding-bottom: calc(78px + env(safe-area-inset-bottom));
  }
  .foot {
    position: absolute;
    top: 8px;
    right: 8px;
    flex-direction: row;
    align-items: center;
    gap: 0;
    margin: 0;
    padding: 0;
    border: 0;
  }
  .foot .link {
    height: 36px;
    gap: 6px;
    padding: 0 10px;
    font-size: 13px;
  }
  .who {
    padding: 0 8px 0 0;
    font-size: 13px;
  }
  .who .clip {
    display: none;
  }
  .src-link {
    display: none;
  }
  .links .link :deep(svg) {
    width: 22px;
    height: 22px;
  }
  .links {
    position: fixed;
    left: 14px;
    right: 14px;
    bottom: calc(8px + env(safe-area-inset-bottom));
    z-index: 45;
    display: grid;
    grid-template-columns: repeat(5, 1fr);
    gap: 0;
    height: 58px;
    padding: 4px;
    border-radius: 29px;
    background: var(--glass);
    -webkit-backdrop-filter: blur(24px) saturate(1.6);
    backdrop-filter: blur(24px) saturate(1.6);
    border: 1px solid var(--line);
    box-shadow: 0 8px 28px rgba(0, 0, 0, 0.14);
  }
  .links .link {
    flex-direction: column;
    justify-content: center;
    gap: 1px;
    height: auto;
    padding: 0;
    border-radius: 25px;
    font-size: 10px;
    font-weight: 600;
    color: var(--ink);
  }
  .links .link.on {
    color: var(--accent);
    background: var(--active);
  }
}
</style>
