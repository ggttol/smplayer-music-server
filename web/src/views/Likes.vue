<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { Play, Heart } from 'lucide-vue-next'
import { api, type Album, type Artist, type Track } from '../lib/api'
import { playList } from '../stores/player'
import TrackList from '../components/TrackList.vue'
import AlbumCard from '../components/AlbumCard.vue'
import ArtistCard from '../components/ArtistCard.vue'

const tab = ref<'track' | 'album' | 'artist'>('track')
const tracks = ref<Track[] | null>(null)
const albums = ref<Album[] | null>(null)
const artists = ref<Artist[] | null>(null)
async function load() {
  if (tab.value === 'track') tracks.value = await api.favorites<Track>('track')
  if (tab.value === 'album') albums.value = await api.favorites<Album>('album')
  if (tab.value === 'artist') artists.value = await api.favorites<Artist>('artist')
}
watch(tab, load)
onMounted(load)
</script>

<template>
  <div class="page">
    <div class="head">
      <div class="heart"><Heart :size="44" fill="currentColor" /></div>
      <div>
        <h1 class="page-title">我喜欢的音乐</h1>
        <button class="btn primary" :disabled="!tracks?.length" @click="tracks && playList(tracks, 0)"><Play :size="16" fill="currentColor" />播放全部</button>
      </div>
    </div>
    <div class="tabs">
      <button class="chip" :class="{ on: tab === 'track' }" @click="tab = 'track'">歌曲</button>
      <button class="chip" :class="{ on: tab === 'album' }" @click="tab = 'album'">专辑</button>
      <button class="chip" :class="{ on: tab === 'artist' }" @click="tab = 'artist'">歌手</button>
    </div>
    <template v-if="tab === 'track'">
      <div v-if="!tracks" class="spinner" />
      <TrackList v-else :tracks="tracks" empty="还没有喜欢的歌曲，点歌曲旁的 ♡ 就能收藏" />
    </template>
    <template v-else-if="tab === 'album'">
      <div v-if="!albums" class="spinner" />
      <div v-else-if="!albums.length" class="empty">还没有收藏专辑</div>
      <div v-else class="grid"><AlbumCard v-for="a in albums" :key="a.id" :album="a" /></div>
    </template>
    <template v-else>
      <div v-if="!artists" class="spinner" />
      <div v-else-if="!artists.length" class="empty">还没有收藏歌手</div>
      <div v-else class="grid"><ArtistCard v-for="a in artists" :key="a.id" :artist="a" /></div>
    </template>
  </div>
</template>

<style scoped>
.head {
  display: flex;
  align-items: center;
  gap: 22px;
  margin-bottom: 20px;
}
.heart {
  width: 110px;
  height: 110px;
  border-radius: 18px;
  background: var(--grad);
  color: #fff;
  display: grid;
  place-items: center;
}
.tabs {
  display: flex;
  gap: 6px;
  margin-bottom: 16px;
}
</style>
