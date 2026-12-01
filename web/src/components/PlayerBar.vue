<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Play, Pause, SkipBack, SkipForward, Repeat, Repeat1, Shuffle, ArrowRightToLine, ListMusic, Volume2, VolumeX, Heart, Loader2 } from 'lucide-vue-next'
import { trackCover } from '../lib/api'
import { secs, badge } from '../lib/format'
import { player, current, toggle, next, prev, seek, cycleMode, setVolume, toggleMute, modeName } from '../stores/player'
import { toggleStar } from '../stores/stars'
import Cover from './Cover.vue'
import Slider from './Slider.vue'

const preview = ref<number | null>(null)
// transcodes can take a few seconds before Safari starts playing
const slowLoad = ref(false)
let slowTimer: number | undefined
watch(
  () => player.loading,
  (l) => {
    clearTimeout(slowTimer)
    slowLoad.value = false
    if (l) slowTimer = window.setTimeout(() => (slowLoad.value = player.loading), 2000)
  },
)
const shown = computed(() => preview.value ?? player.time)
const modeIcon = computed(() => ({ loop: Repeat, one: Repeat1, shuffle: Shuffle, order: ArrowRightToLine })[player.mode])
function doSeek(v: number) {
  preview.value = null
  seek(v)
}
</script>

<template>
  <footer v-if="current" class="bar">
    <Slider class="m-progress" thin :value="player.time" :max="player.duration" />
    <div class="left">
      <button class="cv" title="展开播放页" @click="player.showNowPlaying = true">
        <Cover :src="trackCover(current, 120)" :seed="current.album || current.title" />
      </button>
      <div class="meta" @click="player.showNowPlaying = true">
        <div class="t ellipsis">
          {{ current.title }}
          <span v-if="badge(current)" class="tag" :class="{ hr: badge(current) === 'Hi-Res' }">{{ badge(current) }}</span>
        </div>
        <div v-if="slowLoad" class="a ellipsis prep">正在准备音频…</div>
        <div v-else class="a ellipsis muted">
          <RouterLink v-if="current.artist_id" :to="`/artist/${current.artist_id}`" class="link" @click.stop>{{ current.artist }}</RouterLink>
          <span v-else>{{ current.artist || '未知歌手' }}</span>
        </div>
      </div>
      <button v-if="!current.src" class="icon-btn heart" :class="{ on: current.starred }" title="喜欢" @click="toggleStar('track', current)">
        <Heart :size="18" :fill="current.starred ? 'currentColor' : 'none'" />
      </button>
    </div>
    <div class="center">
      <div class="ctrls">
        <button class="icon-btn hide-m" :title="modeName[player.mode]" @click="cycleMode"><component :is="modeIcon" :size="18" /></button>
        <button class="icon-btn hide-m" title="上一首" @click="prev"><SkipBack :size="20" fill="currentColor" /></button>
        <button class="play" :title="player.playing ? '暂停' : '播放'" @click="toggle">
          <Loader2 v-if="player.loading && player.playing" :size="20" class="spin" />
          <Pause v-else-if="player.playing" :size="20" fill="currentColor" />
          <Play v-else :size="20" fill="currentColor" class="pl" />
        </button>
        <button class="icon-btn nx" title="下一首" @click="next()"><SkipForward :size="20" fill="currentColor" /></button>
        <button class="icon-btn only-m" title="播放队列" @click="player.showQueue = !player.showQueue"><ListMusic :size="20" /></button>
        <button class="icon-btn hide-m" title="播放列表" @click="player.showQueue = !player.showQueue"><ListMusic :size="18" /></button>
      </div>
      <div class="prog hide-m">
        <span class="time">{{ secs(shown) }}</span>
        <Slider :value="player.time" :max="player.duration" :buffered="player.buffered" @input="preview = $event" @seek="doSeek" />
        <span class="time">{{ secs(player.duration) }}</span>
      </div>
    </div>
    <div class="right hide-m">
      <button class="icon-btn" title="静音" @click="toggleMute">
        <VolumeX v-if="player.muted || player.volume === 0" :size="18" />
        <Volume2 v-else :size="18" />
      </button>
      <Slider class="vol" :value="player.muted ? 0 : player.volume" :max="1" @input="setVolume" @seek="setVolume" />
    </div>
  </footer>
</template>

<style scoped>
.bar {
  position: fixed;
  left: 0;
  right: 0;
  bottom: 0;
  height: var(--bar);
  z-index: 40;
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr) minmax(0, 1fr);
  align-items: center;
  gap: 16px;
  padding: 0 20px;
  background: var(--bg-elev);
  border-top: 1px solid var(--line);
}
.m-progress {
  display: none;
}
.left {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.cv {
  width: 52px;
  height: 52px;
  flex: none;
}
.cv :deep(.cover) {
  width: 100%;
  border-radius: 8px;
}
.meta {
  min-width: 0;
  cursor: pointer;
}
.t {
  font-weight: 600;
  font-size: 14px;
}
.a {
  font-size: 12px;
}
.prep {
  color: var(--accent);
}
.center {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
}
.ctrls {
  display: flex;
  align-items: center;
  gap: 14px;
}
.play {
  width: 40px;
  height: 40px;
  border-radius: 50%;
  background: var(--grad);
  color: #fff;
  display: grid;
  place-items: center;
  box-shadow: 0 4px 14px rgba(238, 53, 80, 0.3);
  transition: transform 0.1s;
}
.play:active {
  transform: scale(0.94);
}
.pl {
  margin-left: 2px;
}
.spin {
  animation: spin 0.9s linear infinite;
}
.prog {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  max-width: 560px;
}
.prog .slider {
  flex: 1;
}
.time {
  font-size: 11px;
  color: var(--text-3);
  font-variant-numeric: tabular-nums;
  width: 40px;
  text-align: center;
}
.right {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}
.vol {
  width: 110px;
}
.only-m {
  display: none;
}
@media (max-width: 860px) {
  .bar {
    left: 10px;
    right: 10px;
    bottom: calc(74px + env(safe-area-inset-bottom));
    height: 60px;
    grid-template-columns: 1fr auto;
    padding: 0 8px 0 10px;
    gap: 8px;
    border: 1px solid var(--line);
    border-radius: 18px;
    background: var(--glass);
    -webkit-backdrop-filter: blur(24px) saturate(1.6);
    backdrop-filter: blur(24px) saturate(1.6);
    box-shadow: 0 8px 28px rgba(0, 0, 0, 0.14);
  }
  .m-progress {
    display: flex;
    position: absolute;
    left: 18px;
    right: 18px;
    top: auto;
    bottom: -3px;
    pointer-events: none;
  }
  .only-m {
    display: inline-grid;
    color: var(--text);
  }
  .nx {
    color: var(--text);
  }
  .play {
    box-shadow: none;
  }
  .hide-m,
  .heart {
    display: none;
  }
  .cv {
    width: 44px;
    height: 44px;
  }
  .ctrls {
    gap: 6px;
  }
}
</style>
