<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Play } from 'lucide-vue-next'
import { api, type Track } from '../lib/api'
import { playList } from '../stores/player'
import TrackList from '../components/TrackList.vue'

const tracks = ref<Track[] | null>(null)
onMounted(async () => (tracks.value = await api.daily()))
const d = new Date()
</script>

<template>
  <div class="page">
    <div class="head">
      <div class="cal"><span>{{ d.getMonth() + 1 }}月</span><b>{{ d.getDate() }}</b></div>
      <div>
        <h1 class="page-title">每日推荐</h1>
        <p class="muted">常听歌手的代表作、好久没听的旧爱、相近的歌手和大家在听的，每天 0 点换一批</p>
        <button class="btn primary" :disabled="!tracks?.length" @click="tracks && playList(tracks, 0)"><Play :size="16" fill="currentColor" />播放全部</button>
      </div>
    </div>
    <div v-if="!tracks" class="spinner" />
    <TrackList v-else :tracks="tracks" />
  </div>
</template>

<style scoped>
.head {
  display: flex;
  gap: 24px;
  align-items: center;
  margin-bottom: 24px;
}
.cal {
  width: 120px;
  height: 120px;
  border-radius: 20px;
  background: var(--grad);
  color: #fff;
  display: grid;
  place-items: center;
  align-content: center;
}
.cal b {
  font-size: 52px;
  line-height: 1;
}
.page-title {
  margin: 0;
}
p {
  margin: 6px 0 14px;
}
</style>
