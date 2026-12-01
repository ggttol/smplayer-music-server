<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Plus } from 'lucide-vue-next'
import { api, coverURL, type Mix, type Playlist } from '../lib/api'
import { session } from '../stores/session'
import { ui, toast } from '../stores/ui'
import Cover from '../components/Cover.vue'
import MixCard from '../components/MixCard.vue'
import ScrollRow from '../components/ScrollRow.vue'

const lists = ref<Playlist[] | null>(null)
async function load() {
  lists.value = await api.playlists()
}
onMounted(load)
watch(() => ui.playlistsVersion, load)

// 精选歌单按分类一排排横着放（服务器已按分类排好）
const mixes = ref<Mix[]>([])
onMounted(async () => {
  mixes.value = await api.mixes().catch(() => [])
})
const shelves = computed(() => {
  const out: { category: string; mixes: Mix[] }[] = []
  for (const m of mixes.value) {
    const last = out[out.length - 1]
    if (last?.category === m.category) last.mixes.push(m)
    else out.push({ category: m.category, mixes: [m] })
  }
  return out
})

async function create() {
  const name = prompt('新建歌单名称')
  if (!name?.trim()) return
  await api.createPlaylist(name.trim())
  ui.playlistsVersion++
  toast('歌单已创建')
}
</script>

<template>
  <div class="page">
    <h1 class="page-title">歌单</h1>
    <section v-for="s in shelves" :key="s.category" class="section">
      <div class="section-head"><h2>{{ s.category }}</h2></div>
      <ScrollRow><MixCard v-for="m in s.mixes" :key="m.id" :mix="m" /></ScrollRow>
    </section>
    <section class="section">
      <div class="section-head">
        <h2>我的歌单</h2>
        <button class="btn primary" @click="create"><Plus :size="16" />新建歌单</button>
      </div>
      <div v-if="!lists" class="spinner" />
      <div v-else-if="!lists.length" class="empty">还没有歌单。在歌曲上右键或点“…”可以收藏到歌单。</div>
      <div v-else class="grid">
        <RouterLink v-for="p in lists" :key="p.id" :to="`/playlist/${p.id}`" class="pc">
          <Cover :src="coverURL('track', p.cover_track, 300)" :seed="p.name" />
          <div class="t ellipsis">{{ p.name }}</div>
          <div class="s faint">{{ p.n_tracks }} 首<template v-if="p.owner_id !== session.me?.id"> · {{ p.owner }}</template><template v-if="p.public"> · 公开</template></div>
        </RouterLink>
      </div>
    </section>
  </div>
</template>

<style scoped>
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
</style>
