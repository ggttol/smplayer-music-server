<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Play, Heart, Radio, Film } from 'lucide-vue-next'
import { api, coverURL, videoCoverURL, type Album, type Artist, type Track, type Video } from '../lib/api'
import { playList, startRadio } from '../stores/player'
import { toggleStar } from '../stores/stars'
import { ui } from '../stores/ui'
import Cover from '../components/Cover.vue'
import TrackList from '../components/TrackList.vue'
import AlbumCard from '../components/AlbumCard.vue'

const route = useRoute()
const artist = ref<Artist | null>(null)
const albums = ref<Album[]>([])
const top = ref<Track[]>([])
const videos = ref<Video[]>([])
const noThumb = reactive<Record<string, boolean>>({})
const nSingles = ref(0)
const tab = ref<'top' | 'albums' | 'singles' | 'mv'>('top')
const singles = ref<Track[] | null>(null)

const error = ref('')
async function load() {
  error.value = ''
  artist.value = null
  singles.value = null
  tab.value = 'top'
  try {
    const r = await api.artist(Number(route.params.id))
    artist.value = r.artist
    albums.value = r.albums
    top.value = r.top
    videos.value = r.videos
    nSingles.value = r.n_singles
  } catch (e) {
    error.value = (e as Error).message
  }
}
onMounted(load)
watch(tab, async (t) => {
  if (t === 'singles' && !singles.value && artist.value) singles.value = await api.artistTracks(artist.value.id, 'singles', 0, 5000)
})
const cover = computed(() => (artist.value && (artist.value.has_image || artist.value.cover_album_id) ? coverURL('artist', artist.value.id, 600, artist.value.image_v) : ''))
async function playAll() {
  if (!artist.value) return
  const all = await api.artistTracks(artist.value.id, '', 0, 5000)
  playList(all, 0)
}
</script>

<template>
  <div v-if="error" class="empty">{{ error }} <button class="btn" @click="load">重试</button></div>
  <div v-else-if="!artist" class="spinner" />
  <div v-else>
    <div class="banner">
      <div class="bbg" :style="{ backgroundImage: cover ? `url(${cover})` : undefined }" />
      <div class="binner page">
        <Cover :src="cover" :seed="artist.name" :label="artist.name" round class="av" />
        <div class="bi">
          <div class="kind">歌手 · {{ artist.region }}</div>
          <h1>{{ artist.name }}</h1>
          <div class="cnt">{{ artist.n_tracks }} 首歌曲 · {{ artist.n_albums }} 张专辑<template v-if="artist.n_videos"> · {{ artist.n_videos }} 个 MV</template></div>
          <div class="acts">
            <button class="btn primary" @click="playAll"><Play :size="16" fill="currentColor" />播放全部</button>
            <button class="btn" @click="startRadio({ artist: artist.id })"><Radio :size="16" />相似推荐</button>
            <button class="btn" :class="{ starred: artist.starred }" @click="toggleStar('artist', artist)">
              <Heart :size="16" :fill="artist.starred ? 'currentColor' : 'none'" />{{ artist.starred ? '已收藏' : '收藏' }}
            </button>
          </div>
        </div>
      </div>
    </div>
    <div class="page">
      <div class="tabs">
        <button :class="{ on: tab === 'top' }" @click="tab = 'top'">热门歌曲</button>
        <button v-if="albums.length" :class="{ on: tab === 'albums' }" @click="tab = 'albums'">专辑 {{ albums.length }}</button>
        <button v-if="nSingles" :class="{ on: tab === 'singles' }" @click="tab = 'singles'">单曲 {{ nSingles }}</button>
        <button v-if="videos.length" :class="{ on: tab === 'mv' }" @click="tab = 'mv'">MV {{ videos.length }}</button>
      </div>
      <TrackList v-if="tab === 'top'" :tracks="top" :show-artist="false" />
      <div v-else-if="tab === 'albums'" class="grid"><AlbumCard v-for="a in albums" :key="a.id" :album="a" sub="year" /></div>
      <template v-else-if="tab === 'singles'">
        <div v-if="!singles" class="spinner" />
        <template v-else>
          <TrackList :tracks="singles" :show-artist="false" />
        </template>
      </template>
      <div v-else class="mvs">
        <button v-for="v in videos" :key="v.fid" class="mv" @click="ui.video = { fid: v.fid, title: v.title, artist: v.artist }">
          <div class="mvc"><img v-if="!noThumb[v.fid]" class="thumb" :src="videoCoverURL(v.fid)" loading="lazy" alt="" @error="noThumb[v.fid] = true" /><Film v-else :size="28" /><span class="ext">{{ v.ext.toUpperCase() }}</span></div>
          <div class="ellipsis">{{ v.title }}</div>
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.banner {
  position: relative;
  overflow: hidden;
}
.bbg {
  position: absolute;
  inset: -40px;
  background: var(--bg-elev2) center / cover;
  filter: blur(50px) brightness(0.55) saturate(1.3);
}
.binner {
  position: relative;
  display: flex;
  align-items: flex-end;
  gap: 28px;
  padding-top: 40px;
  padding-bottom: 28px;
  color: #fff;
}
.av {
  width: 190px;
  box-shadow: 0 16px 40px rgba(0, 0, 0, 0.4);
}
.kind {
  font-size: 13px;
  opacity: 0.8;
}
h1 {
  font-size: 46px;
  margin: 4px 0 6px;
  line-height: 1.1;
}
.cnt {
  opacity: 0.8;
  font-size: 13px;
}
.acts {
  display: flex;
  gap: 10px;
  margin-top: 18px;
  flex-wrap: wrap;
}
.acts .btn:not(.primary) {
  background: rgba(255, 255, 255, 0.14);
  border-color: transparent;
  color: #fff;
}
.acts .starred {
  color: var(--accent) !important;
}
.more {
  display: flex;
  justify-content: center;
  padding: 18px 0 6px;
}
.tabs {
  display: flex;
  gap: 26px;
  border-bottom: 1px solid var(--line);
  margin-bottom: 16px;
}
.tabs button {
  padding: 10px 0;
  color: var(--text-2);
  font-size: 15px;
  border-bottom: 2px solid transparent;
  margin-bottom: -1px;
}
.tabs button.on {
  color: var(--text);
  font-weight: 700;
  border-color: var(--accent);
}
.mvs {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 18px;
}
.mv {
  text-align: left;
}
.mvc {
  overflow: hidden;
  position: relative;
  aspect-ratio: 16/9;
  border-radius: 10px;
  background: var(--bg-elev2);
  display: grid;
  place-items: center;
  color: var(--text-3);
  margin-bottom: 8px;
}
.mv:hover .mvc {
  color: var(--accent);
}
.thumb {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.ext {
  z-index: 1;
  color: #fff;
  text-shadow: 0 1px 2px rgba(0, 0, 0, 0.6);
  position: absolute;
  right: 8px;
  bottom: 6px;
  font-size: 10px;
}
@media (max-width: 860px) {
  .binner {
    flex-direction: column;
    align-items: center;
    text-align: center;
    padding-top: 24px;
  }
  .av {
    width: 130px;
  }
  h1 {
    font-size: 30px;
  }
  .acts {
    justify-content: center;
  }
  .tabs {
    gap: 18px;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .tabs::-webkit-scrollbar {
    display: none;
  }
  .tabs button {
    white-space: nowrap;
  }
  .mvs {
    grid-template-columns: 1fr 1fr;
    gap: 14px 10px;
  }
}
</style>
