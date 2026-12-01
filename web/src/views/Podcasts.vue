<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Plus, RefreshCw } from 'lucide-vue-next'
import { api, podcastCoverURL, type PodcastChannel, type PodcastEpisode } from '../lib/api'
import { toast } from '../stores/ui'
import Cover from '../components/Cover.vue'
import EpisodeList from '../components/EpisodeList.vue'

const channels = ref<PodcastChannel[] | null>(null)
const newest = ref<PodcastEpisode[]>([])
const url = ref('')
const adding = ref(false)
const refreshing = ref(false)
async function load() {
  const [c, n] = await Promise.all([api.podcasts(), api.newestEpisodes(30).catch(() => [])])
  channels.value = c
  newest.value = n
  // 刚订阅的还在拉取：过几秒再看
  if (c.some((x) => x.status === 'new')) setTimeout(load, 3000)
}
onMounted(load)
async function add() {
  adding.value = true
  try {
    await api.addPodcast(url.value.trim())
    url.value = ''
    toast('已订阅，服务器正在拉取节目')
    load()
  } catch (e) {
    toast((e as Error).message)
  } finally {
    adding.value = false
  }
}
async function refresh() {
  refreshing.value = true
  try {
    await api.refreshPodcast()
    await load()
    toast('已更新')
  } finally {
    refreshing.value = false
  }
}
</script>

<template>
  <div class="page">
    <div class="section-head">
      <h1 class="page-title">播客</h1>
      <button class="btn" :disabled="refreshing || !channels?.length" @click="refresh"><RefreshCw :size="16" :class="{ spin: refreshing }" />检查更新</button>
    </div>
    <form class="add" @submit.prevent="add">
      <input v-model="url" class="field" placeholder="粘贴播客的 RSS 订阅地址，例如 https://…/feed.xml" />
      <button class="btn primary" :disabled="!url.trim() || adding"><Plus :size="16" />订阅</button>
    </form>
    <p class="muted intro">订阅存在账号里，网页、手机、Mac 共用；服务器每 6 小时自动检查新节目。</p>
    <div v-if="!channels" class="spinner" />
    <div v-else-if="!channels.length" class="empty">还没有订阅。小宇宙、Apple 播客等节目页一般都能找到 RSS 地址。</div>
    <template v-else>
      <section class="section">
        <div class="section-head"><h2>我的订阅</h2></div>
        <div class="grid">
          <RouterLink v-for="c in channels" :key="c.id" :to="`/podcast/${c.id}`" class="pc">
            <Cover :src="c.image_url ? podcastCoverURL(c.id, 300) : ''" :seed="c.title" />
            <div class="t ellipsis">{{ c.title }}</div>
            <div class="s faint">
              <template v-if="c.status === 'new'">正在拉取…</template>
              <template v-else-if="c.status === 'error'">更新失败</template>
              <template v-else>{{ c.n_episodes }} 期</template>
            </div>
          </RouterLink>
        </div>
      </section>
      <section v-if="newest.length" class="section">
        <div class="section-head"><h2>最新节目</h2></div>
        <EpisodeList :episodes="newest" show-channel />
      </section>
    </template>
  </div>
</template>

<style scoped>
.add {
  display: flex;
  gap: 10px;
  max-width: 680px;
}
.intro {
  margin: 10px 0 18px;
}
.pc :deep(.cover) {
  width: 100%;
}
.t {
  margin-top: 10px;
  font-weight: 600;
}
.s {
  font-size: 12px;
}
.spin {
  animation: spin 1s linear infinite;
}
@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
