<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Play, RefreshCw, Trash2 } from 'lucide-vue-next'
import { api, episodeTrack, podcastCoverURL, type PodcastChannel } from '../lib/api'
import { playList } from '../stores/player'
import { toast } from '../stores/ui'
import Cover from '../components/Cover.vue'
import EpisodeList from '../components/EpisodeList.vue'

const route = useRoute()
const router = useRouter()
const ch = ref<PodcastChannel | null>(null)
const more = ref(false)
const id = Number(route.params.id)
const error = ref('')
let timer: number | undefined
let version = 0
async function load() {
  clearTimeout(timer)
  const request = ++version
  try {
    const channel = await api.podcast(id)
    if (request !== version) return
    ch.value = channel
    error.value = ''
    if (channel.status === 'new') timer = window.setTimeout(load, 3000)
  } catch (e) {
    if (request === version) error.value = (e as Error).message
  }
}
onMounted(load)
onBeforeUnmount(() => {
  version++
  clearTimeout(timer)
})
async function refresh() {
  try {
    await api.refreshPodcast(ch.value!.id)
    await load()
    toast('已更新')
  } catch (e) {
    toast((e as Error).message)
  }
}
async function unsubscribe() {
  if (!ch.value || !confirm(`取消订阅「${ch.value.title}」？`)) return
  await api.deletePodcast(ch.value.id)
  router.replace('/podcasts')
}
function playLatest() {
  const eps = ch.value?.episodes ?? []
  if (eps.length) playList(eps.map((e) => episodeTrack(e, ch.value!.title)), 0)
}
</script>

<template>
  <div v-if="error" class="empty">{{ error }} <button class="btn" @click="load">重试</button></div>
  <div v-else-if="!ch" class="spinner" />
  <div v-else class="page">
    <div class="head">
      <Cover :src="ch.image_url ? podcastCoverURL(ch.id, 600) : ''" :seed="ch.title" class="cv" />
      <div class="info">
        <div class="kind">播客 · {{ ch.n_episodes }} 期</div>
        <h1>{{ ch.title }}</h1>
        <p v-if="ch.description" class="desc muted" :class="{ more }" @click="more = !more">{{ ch.description }}</p>
        <p v-if="ch.status === 'error'" class="err">更新失败：{{ ch.error }}</p>
        <p v-else-if="ch.status === 'new'" class="faint">正在拉取节目…</p>
        <div class="acts">
          <button class="btn primary" :disabled="!ch.episodes?.length" @click="playLatest"><Play :size="16" fill="currentColor" />播放最新一期</button>
          <button class="btn" @click="refresh"><RefreshCw :size="16" />检查更新</button>
          <button class="btn" @click="unsubscribe"><Trash2 :size="16" />取消订阅</button>
        </div>
      </div>
    </div>
    <EpisodeList v-if="ch.episodes?.length" :episodes="ch.episodes" :channel="ch.title" />
  </div>
</template>

<style scoped>
.head {
  display: flex;
  gap: 28px;
  align-items: flex-end;
  margin: 10px 0 24px;
}
.cv {
  width: 200px;
  flex: none;
  border-radius: 14px;
}
.info {
  min-width: 0;
}
.kind {
  font-size: 12px;
  color: var(--text-3);
}
h1 {
  margin: 4px 0 8px;
  font-size: 30px;
}
.desc {
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
  white-space: pre-line;
  cursor: pointer;
  max-width: 760px;
}
.desc.more {
  -webkit-line-clamp: unset;
}
.err {
  color: var(--accent);
}
.acts {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 14px;
}
@media (max-width: 860px) {
  .head {
    flex-direction: column;
    align-items: center;
    text-align: center;
  }
  .cv {
    width: 160px;
  }
  h1 {
    font-size: 22px;
  }
  .acts {
    justify-content: center;
  }
}
</style>
