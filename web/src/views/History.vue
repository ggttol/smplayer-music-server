<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Play } from 'lucide-vue-next'
import { api, type Track } from '../lib/api'
import { playList } from '../stores/player'
import TrackList from '../components/TrackList.vue'

const tracks = ref<Track[] | null>(null)
onMounted(async () => (tracks.value = await api.history(0, 300)))
</script>

<template>
  <div class="page">
    <div class="section-head">
      <h1 class="page-title">最近播放</h1>
      <button class="btn primary" :disabled="!tracks?.length" @click="tracks && playList(tracks, 0)"><Play :size="16" fill="currentColor" />播放全部</button>
    </div>
    <div v-if="!tracks" class="spinner" />
    <div v-else-if="!tracks.length" class="empty">还没有播放记录</div>
    <TrackList v-else :tracks="tracks" empty="还没有播放记录" />
  </div>
</template>
