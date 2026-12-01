<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { Compass, Mic2, Disc3, Heart, History, ListMusic, Plus, Radio, Film, BarChart3, Settings, CalendarDays, Wand2, RadioTower, Podcast, Sparkles, LibraryBig, Search } from 'lucide-vue-next'
import { api, type Playlist } from '../lib/api'
import { session } from '../stores/session'
import { startRadio } from '../stores/player'
import { ui, toast } from '../stores/ui'
import { useRouter } from 'vue-router'

const router = useRouter()
const playlists = ref<Playlist[]>([])
async function load() {
  try {
    playlists.value = (await api.playlists()).filter((p) => p.owner_id === session.me?.id)
  } catch {
    /* ignore */
  }
}
onMounted(load)
watch(() => ui.playlistsVersion, load)

async function create() {
  const name = prompt('新建歌单名称')
  if (!name?.trim()) return
  const p = await api.createPlaylist(name.trim())
  ui.playlistsVersion++
  toast('歌单已创建')
  router.push(`/playlist/${p.id}`)
}
</script>

<template>
  <aside class="side">
    <RouterLink to="/" class="logo">
      <img src="/icon-192.png" alt="" />
      <span>SMPlayer</span>
    </RouterLink>
    <nav>
      <RouterLink to="/search" class="item" active-class="on"><Search :size="18" />搜索</RouterLink>
      <RouterLink to="/" class="item" exact-active-class="on"><Compass :size="18" />发现音乐</RouterLink>
      <RouterLink to="/daily" class="item" active-class="on"><CalendarDays :size="18" />每日推荐</RouterLink>
      <button class="item" @click="startRadio()"><Radio :size="18" />随心听</button>
      <RouterLink to="/playlists" class="item" :class="{ on: $route.name === 'mix' }" active-class="on"><LibraryBig :size="18" />精选歌单</RouterLink>
      <RouterLink to="/artists" class="item" active-class="on"><Mic2 :size="18" />歌手</RouterLink>
      <RouterLink to="/albums" class="item" active-class="on"><Disc3 :size="18" />专辑</RouterLink>
      <RouterLink to="/videos" class="item" active-class="on"><Film :size="18" />MV</RouterLink>
    </nav>
    <div class="group">我的音乐</div>
    <nav>
      <RouterLink to="/likes" class="item" active-class="on"><Heart :size="18" />我喜欢</RouterLink>
      <RouterLink to="/history" class="item" active-class="on"><History :size="18" />最近播放</RouterLink>
      <RouterLink to="/stats" class="item" active-class="on"><BarChart3 :size="18" />听歌统计</RouterLink>
    </nav>
    <div class="group">
      <RouterLink to="/playlists">创建的歌单</RouterLink>
      <button class="add" title="新建歌单" @click="create"><Plus :size="16" /></button>
    </div>
    <nav class="pls">
      <RouterLink v-for="p in playlists" :key="p.id" :to="`/playlist/${p.id}`" class="item" active-class="on">
        <ListMusic :size="18" /><span class="ellipsis">{{ p.name }}</span>
      </RouterLink>
      <div v-if="!playlists.length" class="hint">还没有歌单</div>
    </nav>
    <div class="group">更多</div>
    <nav>
      <RouterLink to="/smart" class="item" active-class="on"><Wand2 :size="18" />智能歌单</RouterLink>
      <RouterLink to="/radios" class="item" active-class="on"><RadioTower :size="18" />网络电台</RouterLink>
      <RouterLink to="/podcasts" class="item" :class="{ on: $route.name === 'podcast' }" active-class="on"><Podcast :size="18" />播客</RouterLink>
      <RouterLink to="/review" class="item" active-class="on"><Sparkles :size="18" />年度回顾</RouterLink>
    </nav>
    <div class="foot">
      <RouterLink to="/me" class="item" :class="{ on: $route.name === 'settings' }" active-class="on"><Settings :size="18" />我的</RouterLink>
    </div>
  </aside>
</template>

<style scoped>
.side {
  display: flex;
  flex-direction: column;
  background: var(--bg-side);
  border-right: 1px solid var(--line);
  padding: 18px 12px 92px;
  overflow-y: auto;
}
.logo {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 20px;
  font-weight: 800;
  padding: 0 10px 18px;
  letter-spacing: 0.3px;
}
.logo img {
  width: 32px;
  height: 32px;
}
.logo span {
  background: var(--grad);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}
nav {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.item {
  display: flex;
  align-items: center;
  gap: 12px;
  height: 40px;
  padding: 0 12px;
  border-radius: 10px;
  color: var(--text-2);
  font-size: 14px;
  text-align: left;
  transition: background 0.15s, color 0.15s;
}
.item:hover {
  background: var(--bg-hover);
  color: var(--text);
}
.item.on {
  background: var(--accent-soft);
  color: var(--accent);
  font-weight: 600;
}
.group {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin: 20px 12px 6px;
  font-size: 12px;
  color: var(--text-3);
}
.group a:hover {
  color: var(--text);
}
.add {
  color: var(--text-3);
}
.add:hover {
  color: var(--text);
}
.hint {
  padding: 4px 12px;
  color: var(--text-3);
  font-size: 12px;
}
.foot {
  margin-top: auto;
  padding-top: 12px;
  border-top: 1px solid var(--line);
}
@media (max-width: 860px) {
  .side {
    display: none;
  }
}
</style>
