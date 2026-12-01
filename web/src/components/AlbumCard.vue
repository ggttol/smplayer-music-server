<script setup lang="ts">
import { Play } from 'lucide-vue-next'
import { api, coverURL, type Album } from '../lib/api'
import { playList } from '../stores/player'
import Cover from './Cover.vue'

const props = defineProps<{ album: Album; sub?: 'artist' | 'year' }>()
async function play() {
  const r = await api.album(props.album.id)
  playList(r.tracks, 0)
}
</script>

<template>
  <RouterLink :to="`/album/${album.id}`" class="ac">
    <Cover :src="coverURL('album', album.has_cover ? album.id : undefined, 300)" :seed="album.title">
      <button class="play" title="播放" @click.prevent.stop="play"><Play :size="18" fill="currentColor" /></button>
      <span v-if="album.hires" class="corner">Hi-Res</span>
    </Cover>
    <div class="t ellipsis">{{ album.title }}</div>
    <div class="s ellipsis muted">
      <template v-if="sub === 'year'">{{ album.year || '未知年份' }}<template v-if="album.edition"> · {{ album.edition }}</template></template>
      <template v-else>{{ album.artist }}<template v-if="album.year"> · {{ album.year }}</template></template>
    </div>
  </RouterLink>
</template>

<style scoped>
.ac {
  display: block;
  min-width: 0;
}
.ac :deep(.cover) {
  width: 100%;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.25);
  transition: transform 0.2s;
}
.ac:hover :deep(.cover) {
  transform: translateY(-3px);
}
.play {
  position: absolute;
  right: 10px;
  bottom: 10px;
  width: 40px;
  height: 40px;
  border-radius: 50%;
  background: var(--grad);
  color: #fff;
  display: grid;
  place-items: center;
  padding-left: 2px;
  opacity: 0;
  transform: translateY(6px);
  transition: all 0.2s;
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.35);
}
@media (hover: hover) {
  .ac:hover .play {
    opacity: 1;
    transform: none;
  }
}
.corner {
  position: absolute;
  left: 8px;
  top: 8px;
  font-size: 10px;
  font-weight: 800;
  color: #1a1408;
  background: #e2b34c;
  padding: 1px 6px;
  border-radius: 4px;
}
.t {
  margin-top: 10px;
  font-weight: 600;
}
.s {
  font-size: 12px;
}
@media (hover: none) {
  .play {
    opacity: 1;
    transform: none;
    right: 6px;
    bottom: 6px;
    width: 28px;
    height: 28px;
    background: rgba(0, 0, 0, 0.45);
    backdrop-filter: blur(6px);
    box-shadow: none;
  }
  .play :deep(svg) {
    width: 12px;
    height: 12px;
  }
}
</style>
