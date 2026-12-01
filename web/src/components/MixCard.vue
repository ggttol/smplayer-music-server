<script setup lang="ts">
import { Footprints } from 'lucide-vue-next'
import { coverURL, type Mix } from '../lib/api'
import Cover from './Cover.vue'

defineProps<{ mix: Mix }>()
</script>

<template>
  <RouterLink :to="`/mix/${mix.id}`" class="mc">
    <Cover :src="coverURL('track', mix.cover_track, 300)" :seed="mix.name">
      <div class="shade" />
      <div class="name"><Footprints v-if="mix.running" :size="14" />{{ mix.name }}</div>
    </Cover>
    <div class="s muted">{{ mix.n_tracks }} 首</div>
  </RouterLink>
</template>

<style scoped>
.mc {
  display: block;
  min-width: 0;
}
.mc :deep(.cover) {
  width: 100%;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.25);
  transition: transform 0.2s;
}
.mc:hover :deep(.cover) {
  transform: translateY(-3px);
}
.shade {
  position: absolute;
  inset: 0;
  background: linear-gradient(to bottom, transparent 45%, rgba(0, 0, 0, 0.65));
}
.name {
  position: absolute;
  left: 12px;
  right: 12px;
  bottom: 10px;
  display: flex;
  align-items: center;
  gap: 5px;
  color: #fff;
  font-size: 17px;
  font-weight: 800;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.s {
  margin-top: 8px;
  font-size: 12px;
}
</style>
