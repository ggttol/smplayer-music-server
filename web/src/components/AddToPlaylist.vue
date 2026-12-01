<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Plus, X, ListMusic } from 'lucide-vue-next'
import { api, type Playlist } from '../lib/api'
import { session } from '../stores/session'
import { ui, toast } from '../stores/ui'

const lists = ref<Playlist[]>([])
const name = ref('')
// 电台、播客单集（负数 ID）不能进歌单
const tracks = (ui.addToPlaylist ?? []).filter((t) => t.id > 0 && !t.src)
onMounted(async () => {
  lists.value = (await api.playlists()).filter((p) => p.owner_id === session.me?.id)
})
async function add(p: Playlist) {
  await api.addToPlaylist(p.id, tracks.map((t) => t.id))
  ui.playlistsVersion++
  toast(`已收藏到「${p.name}」`)
  ui.addToPlaylist = null
}
async function create() {
  if (!name.value.trim()) return
  const p = await api.createPlaylist(name.value.trim(), tracks.map((t) => t.id))
  ui.playlistsVersion++
  toast(`已创建「${p.name}」`)
  ui.addToPlaylist = null
}
</script>

<template>
  <div class="overlay" @click.self="ui.addToPlaylist = null">
    <div class="dlg">
      <header>
        <h3>收藏到歌单</h3>
        <span class="faint">{{ tracks.length }} 首</span>
        <button class="icon-btn" @click="ui.addToPlaylist = null"><X :size="18" /></button>
      </header>
      <form class="new" @submit.prevent="create">
        <input v-model="name" class="field" placeholder="新建歌单名称" />
        <button class="btn primary" :disabled="!name.trim()"><Plus :size="16" />新建</button>
      </form>
      <div class="lists">
        <button v-for="p in lists" :key="p.id" class="pl" @click="add(p)">
          <ListMusic :size="18" />
          <span class="ellipsis">{{ p.name }}</span>
          <span class="faint">{{ p.n_tracks }} 首</span>
        </button>
        <div v-if="!lists.length" class="faint empty-s">还没有歌单，在上方新建一个</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.overlay {
  position: fixed;
  inset: 0;
  z-index: 150;
  background: rgba(0, 0, 0, 0.45);
  display: grid;
  place-items: center;
  padding: 16px;
}
.dlg {
  width: min(420px, 100%);
  max-height: 80vh;
  display: flex;
  flex-direction: column;
  background: var(--bg-elev);
  border-radius: 16px;
  border: 1px solid var(--line);
  box-shadow: var(--shadow);
  color: var(--text);
}
header {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 16px 14px 8px 20px;
}
h3 {
  margin: 0;
  flex: 1;
}
.new {
  display: flex;
  gap: 8px;
  padding: 8px 20px 12px;
}
.lists {
  overflow-y: auto;
  padding: 0 10px 12px;
}
.pl {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  padding: 10px;
  border-radius: 10px;
  text-align: left;
}
.pl span:first-of-type {
  flex: 1;
}
.pl:hover {
  background: var(--bg-hover);
}
.empty-s {
  padding: 20px;
  text-align: center;
}
</style>
