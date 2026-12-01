<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { Play, ListEnd, ListPlus, FolderHeart, Heart, Mic2, Disc3, Radio, Trash2, Download } from 'lucide-vue-next'
import { api, downloadTrack } from '../lib/api'
import { ui, toast } from '../stores/ui'
import { playList, playNext, enqueue, startRadio } from '../stores/player'
import { toggleStar } from '../stores/stars'
import Stars from './Stars.vue'

const router = useRouter()
const m = ui.menu!
const one = m.tracks.length === 1 && !m.tracks[0].src ? m.tracks[0] : null
function close() {
  ui.menu = null
}
function act(fn: () => void) {
  fn()
  close()
}
async function removeFromPlaylist() {
  const pid = m.context?.playlistId
  if (pid === undefined || m.context?.index === undefined) return
  const r = await api.playlist(pid)
  const ids = r.tracks.map((t) => t.id)
  if (ids[m.context.index] !== m.tracks[0].id) {
    ui.playlistsVersion++
    return toast('歌单已更新，请重新选择歌曲')
  }
  ids.splice(m.context.index, 1)
  await api.setPlaylistTracks(pid, ids)
  ui.playlistsVersion++
  toast('已从歌单移除')
}
const onKey = (e: KeyboardEvent) => e.key === 'Escape' && close()
onMounted(() => {
  setTimeout(() => window.addEventListener('click', close), 0)
  window.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  window.removeEventListener('click', close)
  window.removeEventListener('keydown', onKey)
})
</script>

<template>
  <div class="sheet-mask" @click="close" />
  <div class="menu" :style="{ left: m.x + 'px', top: m.y + 'px' }" @click.stop>
    <div v-if="one" class="sheet-title ellipsis">{{ one.title }}<span class="faint"> · {{ one.artist }}</span></div>
    <div v-else class="sheet-title">{{ m.tracks.length }} 首歌曲</div>
    <button @click="act(() => playList(m.tracks, 0))"><Play :size="16" />播放</button>
    <button @click="act(() => playNext(m.tracks))"><ListEnd :size="16" />下一首播放</button>
    <button @click="act(() => enqueue(m.tracks))"><ListPlus :size="16" />添加到播放列表</button>
    <button v-if="m.tracks.some(t => !t.src)" @click="act(() => (ui.addToPlaylist = m.tracks))"><FolderHeart :size="16" />收藏到歌单</button>
    <template v-if="one">
      <div class="rate"><Stars kind="track" :id="one.id" /></div>
      <button @click="act(() => toggleStar('track', one!))"><Heart :size="16" />{{ one.starred ? '取消喜欢' : '喜欢' }}</button>
      <button @click="act(() => startRadio({ track: one!.id }))"><Radio :size="16" />相似推荐</button>
      <button v-if="one.artist_id" @click="act(() => router.push(`/artist/${one!.artist_id}`))"><Mic2 :size="16" />歌手：{{ one.artist }}</button>
      <button v-if="one.album_id" @click="act(() => router.push(`/album/${one!.album_id}`))"><Disc3 :size="16" />专辑：{{ one.album }}</button>
      <button @click="act(() => downloadTrack(one!))"><Download :size="16" />下载</button>
    </template>
    <button v-if="m.context?.playlistId" class="danger" @click="act(removeFromPlaylist)"><Trash2 :size="16" />从歌单删除</button>
  </div>
</template>

<style scoped>
.menu {
  position: fixed;
  z-index: 200;
  width: 210px;
  background: var(--bg-elev);
  border: 1px solid var(--line);
  border-radius: 12px;
  box-shadow: var(--shadow);
  padding: 6px;
}
button {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 8px 10px;
  border-radius: 8px;
  color: var(--text-2);
  text-align: left;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
button:hover {
  background: var(--bg-hover);
  color: var(--text);
}
.danger:hover {
  color: var(--accent);
}
.rate {
  padding: 4px 6px 6px;
}
.rate :deep(button) {
  width: auto;
  padding: 4px;
}
.sheet-mask,
.sheet-title {
  display: none;
}
@media (max-width: 860px) {
  .sheet-mask {
    display: block;
    position: fixed;
    inset: 0;
    z-index: 199;
    background: rgba(0, 0, 0, 0.45);
  }
  .menu {
    left: 0 !important;
    right: 0;
    top: auto !important;
    bottom: 0;
    width: auto;
    border-radius: 18px 18px 0 0;
    padding: 6px 10px calc(14px + env(safe-area-inset-bottom));
    max-height: 75vh;
    overflow-y: auto;
  }
  .sheet-title {
    display: block;
    padding: 12px 10px 10px;
    font-weight: 600;
    border-bottom: 1px solid var(--line);
    margin-bottom: 4px;
  }
  button {
    padding: 13px 10px;
    font-size: 15px;
  }
}
</style>
