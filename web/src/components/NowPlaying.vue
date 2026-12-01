<script setup lang="ts">
import { computed, ref } from 'vue'
import { ChevronDown, Play, Pause, SkipBack, SkipForward, Repeat, Repeat1, Shuffle, ArrowRightToLine, ListMusic, Heart, ListPlus, Loader2 } from 'lucide-vue-next'
import { trackCover, type Quality } from '../lib/api'
import { secs, badge } from '../lib/format'
import { player, current, toggle, next, prev, seek, cycleMode, modeName, reloadCurrent } from '../stores/player'
import { toggleStar } from '../stores/stars'
import { session, saveSettings } from '../stores/session'
import { ui } from '../stores/ui'
import { useRouter } from 'vue-router'
import Slider from './Slider.vue'
import LyricsView from './LyricsView.vue'

const router = useRouter()
const preview = ref<number | null>(null)
const mView = ref<'cover' | 'lyrics'>('cover')
const modeIcon = computed(() => ({ loop: Repeat, one: Repeat1, shuffle: Shuffle, order: ArrowRightToLine })[player.mode])
const big = computed(() => (current.value ? trackCover(current.value, 600) : ''))
const qualities: { k: Quality; n: string }[] = [
  { k: 'orig', n: '原始' },
  { k: 'lossless', n: '无损' },
  { k: 'high', n: '高品 320k' },
  { k: 'low', n: '省流 128k' },
]
const quality = computed(() => session.me?.settings.quality ?? 'lossless')
const fmt = computed(() => {
  const t = current.value
  if (!t) return ''
  const parts = [t.ext.toUpperCase()]
  if (t.sample_rate) parts.push(`${(t.sample_rate / 1000).toFixed(t.sample_rate % 1000 ? 1 : 0)}kHz`)
  if (t.bits && t.bits > 1) parts.push(`${t.bits}bit`)
  if (t.cue) parts.push('CUE 分轨')
  return parts.join(' · ')
})

async function setQuality(q: Quality) {
  await saveSettings({ quality: q })
  reloadCurrent()
}
function go(path: string) {
  player.showNowPlaying = false
  router.push(path)
}
</script>

<template>
  <div v-if="current" class="np">
    <div class="bg" :style="{ backgroundImage: big ? `url(${big})` : undefined }" />
    <div class="shade" />
    <header class="head">
      <button class="icon-btn" title="收起" @click="player.showNowPlaying = false"><ChevronDown :size="26" /></button>
      <div class="mtabs">
        <button :class="{ on: mView === 'cover' }" @click="mView = 'cover'">歌曲</button>
        <button :class="{ on: mView === 'lyrics' }" @click="mView = 'lyrics'">歌词</button>
      </div>
      <select class="q" :value="quality" title="音质" @change="setQuality(($event.target as HTMLSelectElement).value as Quality)">
        <option v-for="q in qualities" :key="q.k" :value="q.k">{{ q.n }}</option>
      </select>
    </header>
    <div class="body" :class="'v-' + mView">
      <section class="art">
        <div class="disc" :class="{ spin: player.playing }">
          <img v-if="big" :src="big" alt="" />
        </div>
        <div class="info">
          <h1 class="ellipsis">{{ current.title }}</h1>
          <div class="sub">
            <a v-if="current.artist_id" class="link" @click="go(`/artist/${current.artist_id}`)">{{ current.artist }}</a>
            <span v-else>{{ current.artist }}</span>
            <template v-if="current.album_id">
              <span class="dot">·</span>
              <a class="link" @click="go(`/album/${current.album_id}`)">{{ current.album }}</a>
            </template>
          </div>
          <div class="fmt">
            <span v-if="badge(current)" class="tag" :class="{ hr: badge(current) === 'Hi-Res' }">{{ badge(current) }}</span>
            {{ fmt }}
          </div>
        </div>
      </section>
      <section class="lrc">
        <LyricsView />
      </section>
    </div>
    <footer class="foot">
      <div class="prog">
        <span class="time">{{ secs(preview ?? player.time) }}</span>
        <Slider :value="player.time" :max="player.duration" :buffered="player.buffered" @input="preview = $event" @seek="(v: number) => { preview = null; seek(v) }" />
        <span class="time">{{ secs(player.duration) }}</span>
      </div>
      <div class="ctrls">
        <button v-if="!current.src" class="icon-btn" :class="{ on: current.starred }" title="喜欢" @click="toggleStar('track', current)">
          <Heart :size="22" :fill="current.starred ? 'currentColor' : 'none'" />
        </button>
        <button class="icon-btn" :title="modeName[player.mode]" @click="cycleMode"><component :is="modeIcon" :size="22" /></button>
        <button class="icon-btn" title="上一首" @click="prev"><SkipBack :size="26" fill="currentColor" /></button>
        <button class="play" @click="toggle">
          <Loader2 v-if="player.loading && player.playing" :size="28" class="spin-i" />
          <Pause v-else-if="player.playing" :size="28" fill="currentColor" />
          <Play v-else :size="28" fill="currentColor" style="margin-left: 3px" />
        </button>
        <button class="icon-btn" title="下一首" @click="next()"><SkipForward :size="26" fill="currentColor" /></button>
        <button v-if="!current.src" class="icon-btn" title="收藏到歌单" @click="ui.addToPlaylist = [current]"><ListPlus :size="22" /></button>
        <button class="icon-btn" title="播放列表" @click="player.showQueue = true"><ListMusic :size="22" /></button>
      </div>
    </footer>
  </div>
</template>

<style scoped>
.np {
  position: fixed;
  inset: 0;
  z-index: 60;
  color: #fff;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: #111;
}
.bg {
  position: absolute;
  inset: -80px;
  background-size: cover;
  background-position: center;
  filter: blur(70px) saturate(1.4) brightness(0.75);
  transform: scale(1.2);
}
.shade {
  position: absolute;
  inset: 0;
  background: linear-gradient(180deg, rgba(0, 0, 0, 0.25), rgba(0, 0, 0, 0.55));
}
.head,
.body,
.foot {
  position: relative;
}
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 22px;
  padding-top: max(14px, env(safe-area-inset-top));
}
.head .icon-btn,
.foot .icon-btn {
  color: rgba(255, 255, 255, 0.8);
}
.head .icon-btn:hover,
.foot .icon-btn:hover {
  color: #fff;
  background: rgba(255, 255, 255, 0.1);
}
.foot .icon-btn.on {
  color: var(--accent);
}
.mtabs {
  display: none;
  gap: 18px;
}
.mtabs button {
  color: rgba(255, 255, 255, 0.55);
  font-size: 16px;
}
.mtabs button.on {
  color: #fff;
  font-weight: 700;
}
.q {
  background: rgba(255, 255, 255, 0.12);
  color: #fff;
  border: 0;
  border-radius: 999px;
  padding: 6px 12px;
  outline: none;
}
.q option {
  color: #000;
}
.body {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 6vw;
  padding: 0 7vw;
  align-items: center;
}
.art {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 24px;
}
/* the album cover as it is: a rounded square, the same on every device */
.disc {
  flex: none;
  width: min(34vw, 52vh, 440px);
  height: min(34vw, 52vh, 440px);
  border-radius: 22px;
  overflow: hidden;
  background: rgba(255, 255, 255, 0.08);
  box-shadow: 0 30px 70px rgba(0, 0, 0, 0.45);
  transition: transform 0.35s cubic-bezier(0.2, 0.8, 0.2, 1);
  transform: scale(0.94);
}
.disc.spin {
  transform: none;
}
.disc img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}
.info {
  width: min(34vw, 52vh, 440px);
  max-width: 100%;
}
.info h1 {
  font-size: 26px;
  margin: 0 0 6px;
}
.sub {
  color: rgba(255, 255, 255, 0.7);
}
.sub a {
  cursor: pointer;
}
.dot {
  margin: 0 6px;
}
.fmt {
  margin-top: 8px;
  font-size: 12px;
  color: rgba(255, 255, 255, 0.55);
}
.lrc {
  height: min(68vh, 640px);
  min-width: 0;
}
.foot {
  padding: 10px 7vw 26px;
  padding-bottom: max(26px, env(safe-area-inset-bottom));
}
.prog {
  display: flex;
  align-items: center;
  gap: 12px;
  max-width: 900px;
  margin: 0 auto;
}
.prog .slider {
  flex: 1;
}
.prog :deep(.track) {
  background: rgba(255, 255, 255, 0.2);
}
.time {
  width: 46px;
  font-size: 12px;
  text-align: center;
  color: rgba(255, 255, 255, 0.6);
  font-variant-numeric: tabular-nums;
}
.ctrls {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 22px;
  margin-top: 10px;
}
.play {
  width: 62px;
  height: 62px;
  border-radius: 50%;
  background: #fff;
  color: #111;
  display: grid;
  place-items: center;
}
.spin-i {
  animation: spin 0.9s linear infinite;
}
@media (max-width: 860px) {
  .mtabs {
    display: flex;
  }
  .body {
    display: flex;
    flex-direction: column;
    justify-content: center;
    padding: 0 24px;
    gap: 0;
  }
  .body.v-cover .lrc,
  .body.v-lyrics .art {
    display: none;
  }
  .art {
    gap: 22px;
    min-height: 0;
  }
  .disc {
    flex: none;
    width: min(76vw, 42vh);
    height: min(76vw, 42vh);
  }
  .info {
    width: min(76vw, 42vh);
  }
  .info h1 {
    font-size: 21px;
  }
  .lrc {
    flex: 1;
    height: auto;
    min-height: 0;
    width: 100%;
  }
  .ctrls {
    gap: 10px;
  }
  .foot {
    padding: 10px 18px 26px;
  }
}
</style>
