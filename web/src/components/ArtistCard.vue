<script setup lang="ts">
import { coverURL, type Artist } from '../lib/api'
import Cover from './Cover.vue'

defineProps<{ artist: Artist }>()
</script>

<template>
  <RouterLink :to="`/artist/${artist.id}`" class="arc">
    <Cover :src="coverURL('artist', artist.has_image || artist.cover_album_id ? artist.id : undefined, 300, artist.image_v)" :seed="artist.name" :label="artist.name" round />
    <div class="t ellipsis">{{ artist.name }}</div>
    <div class="s faint ellipsis">{{ artist.n_tracks }} 首<span class="alb" v-if="artist.n_albums"> · {{ artist.n_albums }} 张专辑</span></div>
  </RouterLink>
</template>

<style scoped>
.arc {
  display: block;
  text-align: center;
  min-width: 0;
}
.arc :deep(.cover) {
  width: 100%;
  transition: transform 0.2s;
}
.arc:hover :deep(.cover) {
  transform: scale(1.03);
}
.t {
  margin-top: 10px;
  font-weight: 600;
}
.s {
  font-size: 12px;
}
@media (max-width: 860px) {
  .t {
    font-size: 13px;
    margin-top: 6px;
  }
  .alb {
    display: none;
  }
}
</style>
