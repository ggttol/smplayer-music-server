<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Play } from 'lucide-vue-next'
import { api, type SearchResult } from '../lib/api'
import { playList } from '../stores/player'
import TrackList from '../components/TrackList.vue'
import AlbumCard from '../components/AlbumCard.vue'
import ArtistCard from '../components/ArtistCard.vue'

const route = useRoute()
const res = ref<SearchResult | null>(null)
const q = ref('')
const tab = ref<'all' | 'tracks' | 'albumtracks' | 'albums' | 'artists'>('all')
const albumTracks = computed(() => res.value?.album_tracks ?? [])
const pageSize = 100
const more = ref(false)
const busy = ref(false)
const error = ref('')
let offset = 0
let request: AbortController | undefined
async function load() {
  request?.abort()
  const controller = new AbortController()
  request = controller
  busy.value = true
  error.value = ''
  try {
    const page = await api.search(q.value, false, pageSize, true, offset, controller.signal)
    if (controller.signal.aborted) return
    more.value = Math.max(page.artists.length, page.albums.length, page.tracks.length + (page.album_tracks?.length ?? 0)) >= pageSize
    if (!res.value) res.value = page
    else {
      res.value.artists.push(...page.artists)
      res.value.albums.push(...page.albums)
      res.value.tracks.push(...page.tracks)
      ;(res.value.album_tracks ??= []).push(...(page.album_tracks ?? []))
    }
    offset += pageSize
  } catch (e) {
    if (!controller.signal.aborted) error.value = (e as Error).message
  } finally {
    if (!controller.signal.aborted) busy.value = false
  }
}
onBeforeUnmount(() => request?.abort())
watch(
  () => route.query.q,
  (v) => {
    request?.abort()
    q.value = typeof v === 'string' ? v.trim() : ''
    res.value = null
    offset = 0
    more.value = busy.value = false
    error.value = ''
    if (q.value) load()
  },
  { immediate: true },
)
</script>

<template>
  <div class="page">
    <h1 class="page-title">搜索 “{{ q }}”</h1>
    <div v-if="!q" class="empty">请输入搜索词</div>
    <template v-if="res">
      <div class="tabs">
        <button class="chip" :class="{ on: tab === 'all' }" @click="tab = 'all'">综合</button>
        <button class="chip" :class="{ on: tab === 'tracks' }" @click="tab = 'tracks'">单曲 {{ res.tracks.length }}</button>
        <button class="chip" :class="{ on: tab === 'albumtracks' }" @click="tab = 'albumtracks'">专辑歌曲 {{ albumTracks.length }}</button>
        <button class="chip" :class="{ on: tab === 'albums' }" @click="tab = 'albums'">专辑 {{ res.albums.length }}</button>
        <button class="chip" :class="{ on: tab === 'artists' }" @click="tab = 'artists'">歌手 {{ res.artists.length }}</button>
      </div>
      <div v-if="!res.tracks.length && !albumTracks.length && !res.albums.length && !res.artists.length" class="empty">没有找到相关内容，试试拼音或更短的关键词</div>
      <section v-if="(tab === 'all' || tab === 'artists') && res.artists.length" class="section">
        <div class="section-head"><h2>歌手</h2></div>
        <div class="grid artists"><ArtistCard v-for="a in tab === 'all' ? res.artists.slice(0, 6) : res.artists" :key="a.id" :artist="a" /></div>
      </section>
      <section v-if="(tab === 'all' || tab === 'tracks') && res.tracks.length" class="section">
        <div class="section-head">
          <h2>单曲</h2>
          <button class="btn small primary" @click="playList(res.tracks, 0)"><Play :size="14" fill="currentColor" />播放全部</button>
        </div>
        <TrackList :tracks="tab === 'all' ? res.tracks.slice(0, 20) : res.tracks" />
      </section>
      <section v-if="(tab === 'all' || tab === 'albumtracks') && albumTracks.length" class="section">
        <div class="section-head">
          <h2>专辑歌曲</h2>
          <button class="btn small primary" @click="playList(albumTracks, 0)"><Play :size="14" fill="currentColor" />播放全部</button>
        </div>
        <TrackList :tracks="tab === 'all' ? albumTracks.slice(0, 20) : albumTracks" />
      </section>
      <section v-if="(tab === 'all' || tab === 'albums') && res.albums.length" class="section">
        <div class="section-head"><h2>专辑</h2></div>
        <div class="grid"><AlbumCard v-for="a in res.albums" :key="a.id" :album="a" /></div>
      </section>
    </template>
    <div v-if="busy" class="spinner" />
    <div v-else-if="error" class="empty">{{ error }} <button class="btn" @click="load">重试</button></div>
    <button v-else-if="more" class="btn" @click="load">加载更多结果</button>
  </div>
</template>

<style scoped>
.tabs {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.artists {
  grid-template-columns: repeat(auto-fill, minmax(130px, 1fr));
}
@media (max-width: 860px) {
  .artists {
    display: grid;
    grid-auto-flow: column;
    grid-template-columns: none;
    grid-auto-columns: 92px;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .tabs {
    flex-wrap: nowrap;
    overflow-x: auto;
    scrollbar-width: none;
  }
}
</style>
