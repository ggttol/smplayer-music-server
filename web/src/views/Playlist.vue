<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Play, Pencil, Trash2, Globe, Lock } from 'lucide-vue-next'
import { api, coverURL, type Playlist, type Track } from '../lib/api'
import { longDur } from '../lib/format'
import { playList } from '../stores/player'
import { session } from '../stores/session'
import { ui, toast } from '../stores/ui'
import Cover from '../components/Cover.vue'
import TrackList from '../components/TrackList.vue'

const route = useRoute()
const router = useRouter()
const pl = ref<Playlist | null>(null)
const tracks = ref<Track[]>([])
const error = ref('')
async function load() {
  error.value = ''
  try {
    const r = await api.playlist(Number(route.params.id))
    pl.value = r.playlist
    tracks.value = r.tracks
  } catch (e) {
    error.value = (e as Error).message
  }
}
onMounted(load)
watch(() => ui.playlistsVersion, load)
const mine = computed(() => pl.value?.owner_id === session.me?.id)

async function rename() {
  if (!pl.value) return
  const name = prompt('歌单名称', pl.value.name)
  if (!name?.trim()) return
  await api.updatePlaylist(pl.value.id, { name: name.trim() })
  ui.playlistsVersion++
}
async function togglePublic() {
  if (!pl.value) return
  await api.updatePlaylist(pl.value.id, { public: !pl.value.public })
  pl.value.public = !pl.value.public
  toast(pl.value.public ? '已公开给其他用户' : '已设为私密')
}
async function remove() {
  if (!pl.value || !confirm(`删除歌单「${pl.value.name}」？`)) return
  await api.deletePlaylist(pl.value.id)
  ui.playlistsVersion++
  router.replace('/playlists')
}
</script>

<template>
  <div v-if="error" class="empty">{{ error }} <button class="btn" @click="load">重试</button></div>
  <div v-else-if="!pl" class="spinner" />
  <div v-else class="page">
    <div class="head">
      <Cover :src="coverURL('track', pl.cover_track, 600)" :seed="pl.name" class="cv" />
      <div>
        <div class="kind">歌单 · {{ pl.owner }}</div>
        <h1>{{ pl.name }}</h1>
        <div class="muted">{{ pl.n_tracks }} 首 · {{ longDur(pl.duration_ms) }}</div>
        <div class="acts">
          <button class="btn primary" :disabled="!tracks.length" @click="playList(tracks, 0)"><Play :size="16" fill="currentColor" />播放全部</button>
          <template v-if="mine">
            <button class="btn" @click="rename"><Pencil :size="15" />重命名</button>
            <button class="btn" @click="togglePublic"><component :is="pl.public ? Globe : Lock" :size="15" />{{ pl.public ? '公开' : '私密' }}</button>
            <button class="btn" @click="remove"><Trash2 :size="15" />删除</button>
          </template>
        </div>
      </div>
    </div>
    <TrackList :tracks="tracks" :playlist-id="mine ? pl.id : undefined" empty="歌单还是空的：在歌曲的「…」菜单里选「收藏到歌单」" />
  </div>
</template>

<style scoped>
.head {
  display: flex;
  gap: 28px;
  align-items: flex-end;
  margin: 10px 0 26px;
}
.cv {
  width: 200px;
  border-radius: 14px;
}
.kind {
  font-size: 13px;
  color: var(--text-2);
}
h1 {
  font-size: 32px;
  margin: 4px 0 8px;
}
.acts {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 16px;
}
@media (max-width: 860px) {
  .head {
    flex-direction: column;
    align-items: center;
    text-align: center;
  }
  .acts {
    justify-content: center;
  }
}
</style>
