<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { api } from '../lib/api'
import { activeLine, parseLrc, type Lyrics } from '../lib/lrc'
import { player, current, seek } from '../stores/player'

const lyr = ref<Lyrics | null>(null)
const loading = ref(false)
const source = ref('')
const box = ref<HTMLElement>()
const shift = ref(0) // user offset in seconds (+ = earlier)
let userScrollUntil = 0
let request = 0

const sourceName: Record<string, string> = { file: '本地 LRC', tag: '内嵌歌词', lrclib: 'LRCLIB', netease: '网易云音乐', qq: 'QQ 音乐', kugou: '酷狗' }

async function load(id: number, refresh = false) {
  const version = ++request
  loading.value = true
  lyr.value = null
  shift.value = Number(localStorage.getItem('smplayer.lrcshift.' + id) ?? '0')
  try {
    const r = await api.lyrics(id, refresh)
    if (version !== request || current.value?.id !== id) return
    source.value = r.source
    lyr.value = r.lrc ? parseLrc(r.lrc) : null
  } catch {
    if (version === request) lyr.value = null
  } finally {
    if (version === request) loading.value = false
  }
}

watch(
  () => current.value?.id,
  (id) => {
    if (id && id > 0) load(id)
    else {
      request++
      loading.value = false
      lyr.value = null
    }
  },
  { immediate: true },
)

const idx = computed(() => (lyr.value?.synced ? activeLine(lyr.value.lines, player.time + shift.value + 0.15) : -1))

function center(smooth = true) {
  if (!box.value || idx.value < 0 || Date.now() < userScrollUntil) return
  const el = box.value.querySelector<HTMLElement>(`[data-i="${idx.value}"]`)
  if (!el) return
  box.value.scrollTo({ top: el.offsetTop - box.value.clientHeight / 2 + el.clientHeight / 2, behavior: smooth ? 'smooth' : 'auto' })
}
watch(idx, () => nextTick(() => center()))
watch(lyr, () => nextTick(() => center(false)))

function userScroll() {
  userScrollUntil = Date.now() + 3500
}

function adjust(d: number) {
  shift.value = Math.round((shift.value + d) * 10) / 10
  if (current.value) localStorage.setItem('smplayer.lrcshift.' + current.value.id, String(shift.value))
}

onBeforeUnmount(() => (userScrollUntil = 0))
defineExpose({ refresh: () => current.value && load(current.value.id, true) })
</script>

<template>
  <div class="lyrics">
    <div ref="box" class="scroll" @wheel.passive="userScroll" @touchmove.passive="userScroll">
      <div v-if="loading" class="msg">正在加载歌词…</div>
      <div v-else-if="!lyr || !lyr.lines.length" class="msg">
        暂无歌词
        <button v-if="current && current.id > 0" class="btn small" @click="load(current.id, true)">重新搜索</button>
      </div>
      <template v-else>
        <div class="pad" />
        <p
          v-for="(l, i) in lyr.lines"
          :key="i"
          :data-i="i"
          class="line"
          :class="{ on: i === idx, synced: lyr.synced, past: i < idx }"
          @click="lyr.synced && seek(l.t - shift + 0.01)"
        >
          {{ l.text || '♪' }}
          <span v-if="l.sub" class="sub">{{ l.sub }}</span>
        </p>
        <div class="pad" />
      </template>
    </div>
    <div v-if="lyr?.synced" class="tools">
      <span class="src">{{ sourceName[source] ?? source }}</span>
      <button class="btn small" title="歌词提前 0.5 秒" @click="adjust(0.5)">提前</button>
      <span class="sh">{{ shift > 0 ? '+' : '' }}{{ shift.toFixed(1) }}s</span>
      <button class="btn small" title="歌词延后 0.5 秒" @click="adjust(-0.5)">延后</button>
    </div>
  </div>
</template>

<style scoped>
.lyrics {
  position: relative;
  height: 100%;
  display: flex;
  flex-direction: column;
  min-height: 0;
}
.scroll {
  flex: 1;
  overflow-y: auto;
  scrollbar-width: none;
  mask-image: linear-gradient(transparent, #000 14%, #000 86%, transparent);
  -webkit-mask-image: linear-gradient(transparent, #000 14%, #000 86%, transparent);
}
.scroll::-webkit-scrollbar {
  display: none;
}
.pad {
  height: 45%;
}
.line {
  margin: 0;
  padding: 9px 0;
  font-size: 18px;
  line-height: 1.5;
  color: rgba(255, 255, 255, 0.42);
  transition: color 0.3s, transform 0.3s, font-size 0.3s;
  transform-origin: left center;
}
.line.synced {
  cursor: pointer;
}
.line.synced:hover {
  color: rgba(255, 255, 255, 0.7);
}
.line.on {
  color: #fff;
  font-size: 24px;
  font-weight: 700;
}
.sub {
  display: block;
  margin-top: 2px;
  font-size: 14px;
  font-weight: 400;
  white-space: pre-line;
}
.line.on .sub {
  font-size: 16px;
}
.msg {
  height: 100%;
  display: flex;
  flex-direction: column;
  gap: 14px;
  align-items: center;
  justify-content: center;
  color: rgba(255, 255, 255, 0.5);
}
.tools {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-top: 8px;
  font-size: 12px;
  color: rgba(255, 255, 255, 0.5);
  opacity: 0;
  transition: opacity 0.2s;
}
@media (hover: hover) {
  .lyrics:hover .tools {
    opacity: 1;
  }
}
@media (hover: none) {
  .tools {
    opacity: 1;
  }
}
.tools .btn {
  background: rgba(255, 255, 255, 0.1);
  border-color: transparent;
  color: #fff;
  height: 26px;
}
.src {
  margin-right: auto;
}
.sh {
  min-width: 44px;
  text-align: center;
  font-variant-numeric: tabular-nums;
}
@media (max-width: 860px) {
  .line {
    font-size: 16px;
    text-align: center;
  }
  .line.on {
    font-size: 19px;
  }
  .sub,
  .line.on .sub {
    font-size: 13px;
  }
  .tools {
    opacity: 1;
  }
}
</style>
