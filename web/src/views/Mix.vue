<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Info, Play, Shuffle } from 'lucide-vue-next'
import { api, coverURL, type Mix, type MixSource, type Track } from '../lib/api'
import { playList } from '../stores/player'
import Cover from '../components/Cover.vue'
import TrackList from '../components/TrackList.vue'

// 一个精选歌单：按收录次数排的歌
const route = useRoute()
const mix = ref<Mix | null>(null)
const tracks = ref<Track[]>([])
const sources = ref<MixSource[] | null>(null)
const showSources = ref(false)
const error = ref('')
async function load() {
  const id = String(route.params.id || '')
  if (!id) return
  mix.value = null
  sources.value = null
  showSources.value = false
  error.value = ''
  try {
    const r = await api.mix(id)
    mix.value = r.mix
    tracks.value = r.tracks
  } catch (e) {
    error.value = (e as Error).message
  }
}
watch(() => route.params.id, load, { immediate: true })

// 随机播放：服务器按收录次数和你听过、收藏过的加权打乱
async function shuffle() {
  if (!mix.value) return
  const r = await api.mix(mix.value.id, true).catch(() => null)
  if (r?.tracks.length) playList(r.tracks, 0)
}
async function toggleSources() {
  showSources.value = !showSources.value
  if (showSources.value && !sources.value && mix.value) sources.value = await api.mixSources(mix.value.id).catch(() => [])
}
const plays = (n: number) => (n >= 10000 ? `${Math.floor(n / 10000)} 万次播放` : `${n} 次播放`)
</script>

<template>
  <div v-if="error" class="empty">{{ error }} <button class="btn" @click="load">重试</button></div>
  <div v-else-if="!mix" class="spinner" />
  <div v-else class="page">
    <div class="head">
      <Cover :src="coverURL('track', mix.cover_track, 600)" :seed="mix.name" class="cv" />
      <div>
        <div class="kind">精选歌单 · {{ mix.category }}</div>
        <h1>{{ mix.name }}</h1>
        <div class="muted">{{ tracks.length }} 首<template v-if="mix.playlists"> · 汇总自 {{ mix.playlists }} 个网易云公开歌单</template> · 每周更新，只收曲库里有的歌</div>
        <div class="acts">
          <button class="btn primary" :disabled="!tracks.length" @click="playList(tracks, 0)"><Play :size="16" fill="currentColor" />播放全部</button>
          <button class="btn" :disabled="!tracks.length" @click="shuffle"><Shuffle :size="15" />随机播放</button>
          <button class="btn" @click="toggleSources"><Info :size="15" />来源歌单</button>
        </div>
      </div>
    </div>
    <div v-if="showSources" class="card sources">
      <div v-if="!sources" class="spinner" />
      <template v-else>
        <div v-for="s in sources" :key="s.id" class="src">
          <span class="ellipsis">{{ s.name }}</span><span class="faint">{{ plays(s.plays) }}</span>
        </div>
        <div v-if="!sources.length" class="faint">还没有</div>
        <p class="faint note">服务器每周把这些公开歌单里的歌和你的曲库对一遍，出现在越多歌单里的排得越前。</p>
      </template>
    </div>
    <TrackList :tracks="tracks" empty="曲库里还没有这个歌单的歌" />
  </div>
</template>

<style scoped>
.head {
  display: flex;
  gap: 28px;
  align-items: flex-end;
  margin: 10px 0 26px;
}
.cv {
  width: 200px;
  border-radius: 14px;
}
.kind {
  font-size: 13px;
  color: var(--text-2);
}
h1 {
  font-size: 32px;
  margin: 4px 0 8px;
}
.acts {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 16px;
}
.sources {
  margin-bottom: 22px;
  max-width: 640px;
}
.src {
  display: flex;
  justify-content: space-between;
  gap: 16px;
  padding: 7px 0;
  border-bottom: 1px solid var(--line);
  font-size: 14px;
}
.src .faint {
  flex: none;
}
.note {
  font-size: 12px;
  margin: 12px 0 0;
}
@media (max-width: 860px) {
  .head {
    flex-direction: column;
    align-items: center;
    text-align: center;
  }
  .acts {
    justify-content: center;
  }
}
</style>
