<script setup lang="ts">
import { episodeTrack, type PodcastEpisode } from '../lib/api'
import { current, playList } from '../stores/player'

const props = defineProps<{ episodes: PodcastEpisode[]; channel?: string; showChannel?: boolean }>()
function play(i: number) {
  playList(props.episodes.map((e) => episodeTrack(e, props.channel)), i)
}
const mins = (s: number) => (s >= 3600 ? `${Math.floor(s / 3600)} 小时 ${Math.round((s % 3600) / 60)} 分` : `${Math.max(1, Math.round(s / 60))} 分钟`)
</script>

<template>
  <div class="eps">
    <button v-for="(e, i) in episodes" :key="e.id" class="ep" :class="{ on: current?.id === -e.id }" @click="play(i)">
      <div class="t">{{ e.title }}</div>
      <div class="m faint">
        <span v-if="showChannel && e.channel">{{ e.channel }} · </span>
        <span v-if="e.published">{{ e.published.slice(0, 10) }}</span>
        <span v-if="e.duration"> · {{ mins(e.duration) }}</span>
      </div>
      <div v-if="e.description" class="d faint">{{ e.description }}</div>
    </button>
  </div>
</template>

<style scoped>
.ep {
  display: block;
  width: 100%;
  text-align: left;
  padding: 12px 10px;
  border-radius: 10px;
  border-bottom: 1px solid var(--line);
}
.ep:hover {
  background: var(--bg-hover);
}
.ep.on .t {
  color: var(--accent);
}
.t {
  font-weight: 600;
}
.m {
  font-size: 12px;
  margin-top: 3px;
}
.d {
  font-size: 13px;
  margin-top: 6px;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  white-space: pre-line;
}
</style>
