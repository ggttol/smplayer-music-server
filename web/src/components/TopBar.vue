<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ChevronLeft, ChevronRight, Search, X, LogOut, Settings } from 'lucide-vue-next'
import { api, coverURL, type SearchResult } from '../lib/api'
import { session } from '../stores/session'
import { signOut, playTrack } from '../stores/player'
import Cover from './Cover.vue'

const router = useRouter()
const route = useRoute()
const q = ref(typeof route.query.q === 'string' ? route.query.q : '')
const open = ref(false)
const sug = ref<SearchResult | null>(null)
const menu = ref(false)
let timer: number | undefined
let seq = 0

watch(q, (v) => {
  clearTimeout(timer)
  const my = ++seq
  sug.value = null
  if (!v.trim()) {
    sug.value = null
    return
  }
  timer = window.setTimeout(async () => {
    try {
      const r = await api.search(v.trim(), true)
      if (my === seq) sug.value = r
    } catch {
      /* ignore */
    }
  }, 180)
})
watch(
  () => route.query.q,
  (v) => {
    if (route.name === 'search' && typeof v === 'string') q.value = v
  },
)

function submit() {
  if (!q.value.trim()) return
  open.value = false
  router.push({ name: 'search', query: { q: q.value.trim() } })
}

function blur() {
  setTimeout(() => (open.value = false), 150)
}

// nothing to go back to on the first page of a visit (e.g. opened from the home screen)
const canBack = computed(() => {
  void route.fullPath
  return !!window.history.state?.back
})

const userBox = ref<HTMLElement | null>(null)
function outside(e: Event) {
  if (menu.value && userBox.value && !userBox.value.contains(e.target as Node)) menu.value = false
}
onMounted(() => document.addEventListener('pointerdown', outside))
onBeforeUnmount(() => {
  clearTimeout(timer)
  seq++
  document.removeEventListener('pointerdown', outside)
})
watch(() => route.fullPath, () => (menu.value = false))

const initial = computed(() => (session.me?.display_name || session.me?.username || '?').slice(0, 1).toUpperCase())

</script>

<template>
  <header class="top">
    <div class="nav">
      <button class="icon-btn back" :class="{ gone: !canBack }" title="后退" @click="router.back()"><ChevronLeft :size="20" /></button>
      <button class="icon-btn hide-m" title="前进" @click="router.forward()"><ChevronRight :size="20" /></button>
    </div>
    <div class="search" :class="{ open: open && sug }">
      <Search :size="16" class="s-icon" />
      <input
        v-model="q"
        placeholder="搜索歌曲、歌手、专辑，支持拼音"
        enterkeyhint="search"
        @focus="open = true"
        @blur="blur"
        @keydown.enter="submit"
        @keydown.esc="open = false"
      />
      <button v-if="q" class="clear" @mousedown.prevent="q = ''"><X :size="14" /></button>
      <div v-if="open && sug && (sug.artists.length || sug.albums.length || sug.tracks.length)" class="sug">
        <div v-if="sug.artists.length" class="sg">
          <div class="sg-h">歌手</div>
          <RouterLink v-for="a in sug.artists" :key="a.id" :to="`/artist/${a.id}`" class="sg-i" @mousedown.prevent="router.push(`/artist/${a.id}`)">
            <Cover :src="coverURL('artist', a.has_image || a.cover_album_id ? a.id : undefined, 120, a.image_v)" :seed="a.name" round class="sg-c" />
            <span class="ellipsis">{{ a.name }}</span>
          </RouterLink>
        </div>
        <div v-if="sug.albums.length" class="sg">
          <div class="sg-h">专辑</div>
          <RouterLink v-for="a in sug.albums" :key="a.id" :to="`/album/${a.id}`" class="sg-i" @mousedown.prevent="router.push(`/album/${a.id}`)">
            <Cover :src="coverURL('album', a.has_cover ? a.id : undefined, 120)" :seed="a.title" class="sg-c" />
            <span class="ellipsis">{{ a.title }}</span><span class="faint ellipsis">&nbsp;- {{ a.artist }}</span>
          </RouterLink>
        </div>
        <div v-if="sug.tracks.length" class="sg">
          <div class="sg-h">单曲</div>
          <button v-for="t in sug.tracks" :key="t.id" class="sg-i" @mousedown.prevent="playTrack(t)">
            <Cover :src="coverURL('track', t.id, 120)" :seed="t.album || t.title" class="sg-c" />
            <span class="ellipsis">{{ t.title }}</span><span class="faint ellipsis">&nbsp;- {{ t.artist }}</span>
          </button>
        </div>
        <button class="sg-all" @mousedown.prevent="submit">查看“{{ q }}”的全部结果</button>
      </div>
    </div>
    <div ref="userBox" class="user">
      <button class="avatar" @click="menu = !menu">{{ initial }}</button>
      <div v-if="menu" class="umenu">
        <div class="uname">{{ session.me?.display_name }}</div>
        <RouterLink to="/settings" class="ui" @click="menu = false"><Settings :size="16" />设置</RouterLink>
        <button class="ui" @click="signOut"><LogOut :size="16" />退出登录</button>
      </div>
    </div>
  </header>
</template>

<style scoped>
.top {
  height: calc(var(--top) + env(safe-area-inset-top));
  padding-top: env(safe-area-inset-top) !important;
  flex: none;
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 0 24px;
  border-bottom: 1px solid var(--line);
  background: var(--bg);
  position: relative;
  z-index: 20;
}
.nav {
  display: flex;
  gap: 4px;
}
.search {
  position: relative;
  flex: 0 1 420px;
  height: 38px;
  display: flex;
  align-items: center;
  background: var(--bg-elev2);
  border-radius: 999px;
  padding: 0 12px 0 36px;
  border: 1px solid transparent;
}
.search:focus-within {
  border-color: var(--line);
  background: var(--bg-elev);
}
.s-icon {
  position: absolute;
  left: 13px;
  color: var(--text-3);
}
.search input {
  flex: 1;
  border: 0;
  outline: none;
  background: transparent;
  min-width: 0;
}
.clear {
  color: var(--text-3);
  display: grid;
}
.sug {
  position: absolute;
  top: 44px;
  left: 0;
  right: 0;
  background: var(--bg-elev);
  border: 1px solid var(--line);
  border-radius: 14px;
  box-shadow: var(--shadow);
  padding: 8px;
  max-height: 70vh;
  overflow-y: auto;
}
.sg-h {
  font-size: 12px;
  color: var(--text-3);
  padding: 6px 10px 4px;
}
.sg-i {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 6px 10px;
  border-radius: 8px;
  text-align: left;
  min-width: 0;
}
.sg-i:hover {
  background: var(--bg-hover);
}
.sg-c {
  width: 32px;
  height: 32px;
  flex: none;
  border-radius: 6px;
}
.sg-c.round {
  border-radius: 50%;
}
.sg-c :deep(svg) {
  width: 14px;
  height: 14px;
}
.back.gone {
  opacity: 0.3;
  pointer-events: none;
}
.sg-all {
  width: 100%;
  text-align: left;
  padding: 10px;
  color: var(--accent);
  border-top: 1px solid var(--line);
  margin-top: 6px;
}
.user {
  margin-left: auto;
  position: relative;
}
.avatar {
  width: 34px;
  height: 34px;
  border-radius: 50%;
  background: var(--grad);
  color: #fff;
  font-weight: 700;
}
.umenu {
  position: absolute;
  right: 0;
  top: 42px;
  width: 180px;
  background: var(--bg-elev);
  border: 1px solid var(--line);
  border-radius: 12px;
  box-shadow: var(--shadow);
  padding: 6px;
}
.uname {
  padding: 8px 10px;
  font-weight: 600;
  border-bottom: 1px solid var(--line);
  margin-bottom: 4px;
}
.ui {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 8px 10px;
  border-radius: 8px;
  color: var(--text-2);
}
.ui:hover {
  background: var(--bg-hover);
  color: var(--text);
}
@media (max-width: 860px) {
  .top {
    padding: 0 10px;
    gap: 8px;
  }
  .hide-m {
    display: none;
  }
  .search {
    flex: 1;
  }
  .back.gone {
    display: none;
  }
  .top {
    padding-left: 14px;
  }
}
</style>
