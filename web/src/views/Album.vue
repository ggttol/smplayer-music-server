<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { Play, Heart, ListPlus, Shuffle, Download } from 'lucide-vue-next'
import { api, coverURL, downloadTrack, type Album, type Track } from '../lib/api'
import { longDur } from '../lib/format'
import { playList, player } from '../stores/player'
import { toggleStar } from '../stores/stars'
import { ui } from '../stores/ui'
import Cover from '../components/Cover.vue'
import TrackList from '../components/TrackList.vue'
import Stars from '../components/Stars.vue'

const route = useRoute()
const album = ref<Album | null>(null)
const tracks = ref<Track[]>([])
const error = ref('')
async function load() {
  error.value = ''
  try {
    const r = await api.album(Number(route.params.id))
    album.value = r.album
    tracks.value = r.tracks
  } catch (e) {
    error.value = (e as Error).message
  }
}
onMounted(load)
const cover = computed(() => (album.value?.has_cover ? coverURL('album', album.value.id, 600) : ''))
const cueNote = computed(() => tracks.value.length === 1 && /\[(WAV|FLAC|APE)\]/i.test(tracks.value[0].title))
// 一首一首下：浏览器第一次会问“允许下载多个文件”
async function downloadAll() {
  if (!confirm(`下载这张专辑的 ${tracks.value.length} 首歌（原始文件）？`)) return
  for (const t of tracks.value) {
    downloadTrack(t)
    await new Promise((r) => setTimeout(r, 900))
  }
}
function shuffle() {
  player.mode = 'shuffle'
  playList(tracks.value, -1)
}
</script>

<template>
  <div v-if="error" class="empty">{{ error }} <button class="btn" @click="load">重试</button></div>
  <div v-else-if="!album" class="spinner" />
  <div v-else class="page">
    <div class="top">
      <button class="rb" :class="{ starred: album.starred }" :title="album.starred ? '取消收藏' : '收藏'" @click="toggleStar('album', album)">
        <Heart :size="20" :fill="album.starred ? 'currentColor' : 'none'" />
      </button>
      <button class="rb" title="加入歌单" @click="ui.addToPlaylist = tracks"><ListPlus :size="20" /></button>
      <button class="rb" title="下载" :disabled="!tracks.length" @click="downloadAll"><Download :size="20" /></button>
    </div>
    <div class="head">
      <Cover :src="cover" :seed="album.title" class="cv" />
      <h1>{{ album.title }}</h1>
      <RouterLink v-if="album.artist_id" :to="`/artist/${album.artist_id}`" class="artist">{{ album.artist }}</RouterLink>
      <span v-else class="artist">{{ album.artist }}</span>
      <div class="meta">
        <span v-if="album.year">{{ album.year }}</span>
        <span v-if="album.hires" class="tag">Hi-Res</span>
        <span v-else-if="album.lossless" class="tag">无损</span>
        <span v-if="album.edition" class="tag">{{ album.edition }}</span>
        <span v-if="album.format" class="tag">{{ album.format }}</span>
        <span>{{ album.n_tracks }} 首<template v-if="album.duration_ms"> · {{ longDur(album.duration_ms) }}</template></span>
      </div>
      <Stars kind="album" :id="album.id" :size="18" />
      <div class="acts">
        <button class="big play" @click="playList(tracks, 0)"><Play :size="18" fill="currentColor" />播放</button>
        <button class="big shuf" @click="shuffle"><Shuffle :size="18" />随机播放</button>
      </div>
    </div>
    <p v-if="cueNote" class="note faint">这张专辑是整轨文件，正在后台按 CUE 分轨，完成后会显示每一首歌。</p>
    <TrackList :tracks="tracks" :show-album="false" :show-artist="album.kind === 'compilation' || tracks.some((t) => t.artist !== album!.artist)" discs />
  </div>
</template>

<style scoped>
.top {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
.rb {
  width: 40px;
  height: 40px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--bg-elev2);
  color: var(--accent);
}
.rb:hover {
  background: var(--bg-active);
}
.rb:disabled {
  opacity: 0.4;
}
.head {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 8px;
  margin: 0 0 22px;
}
.cv {
  width: min(300px, 56vw);
  border-radius: 14px;
  box-shadow: 0 12px 34px rgba(0, 0, 0, 0.22);
  margin-bottom: 10px;
}
h1 {
  font-size: 22px;
  margin: 0;
  line-height: 1.3;
}
.artist {
  font-size: 19px;
  color: var(--accent);
}
.meta {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  justify-content: center;
  align-items: center;
  color: var(--text-2);
  font-size: 13px;
}
.acts {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
  width: 100%;
  margin-top: 10px;
}
.big {
  height: 48px;
  border-radius: 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  font-size: 16px;
  font-weight: 600;
}
.big.play {
  background: var(--grad);
  color: #fff;
}
.big.shuf {
  background: var(--accent-soft);
  color: var(--accent);
}
.big:active {
  transform: scale(0.98);
}
.note {
  font-size: 13px;
  margin: -12px 0 14px;
}
</style>
