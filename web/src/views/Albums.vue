<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, type Album } from '../lib/api'
import AlbumCard from '../components/AlbumCard.vue'

defineOptions({ name: 'Albums' })
const route = useRoute()
const router = useRouter()
const types = [
  { k: 'random', n: '随机' },
  { k: 'year', n: '按年份' },
  { k: 'hires', n: 'Hi-Res' },
  { k: 'title', n: '按名称' },
  { k: 'starred', n: '我收藏的' },
  { k: 'highest', n: '评分最高' },
  { k: 'recent', n: '最近听过' },
]
const regions = ['全部', '华语', '欧美', '韩国', '日本']
const type = ref((route.query.type as string) || 'random')
const region = ref('全部')
const list = ref<Album[]>([])
const loading = ref(false)
const done = ref(false)
const PAGE = 60
const error = ref('')
let sequence = 0

async function load(reset = true) {
  if (reset) {
    list.value = []
    done.value = false
  }
  loading.value = true
  error.value = ''
  const version = ++sequence
  try {
    const rs = await api.albums({ type: type.value, region: region.value === '全部' ? undefined : region.value, offset: type.value === 'random' ? 0 : list.value.length, limit: PAGE })
    if (version !== sequence) return
    const have = new Set(list.value.map((a) => a.id))
    list.value.push(...rs.filter((a) => !have.has(a.id)))
    done.value = rs.length < PAGE
  } catch (e) {
    if (version === sequence) error.value = (e as Error).message
  } finally {
    if (version === sequence) loading.value = false
  }
}
watch([type, region], () => {
  router.replace({ query: { type: type.value } })
  load()
})
watch(
  () => route.query.type,
  (t) => route.name === 'albums' && typeof t === 'string' && t !== type.value && (type.value = t),
)
onMounted(() => load())
</script>

<template>
  <div class="page">
    <h1 class="page-title">专辑</h1>
    <div class="filters">
      <div class="frow"><button v-for="t in types" :key="t.k" class="chip" :class="{ on: type === t.k }" @click="type = t.k">{{ t.n }}</button></div>
      <div class="frow"><button v-for="r in regions" :key="r" class="chip" :class="{ on: region === r }" @click="region = r">{{ r }}</button></div>
    </div>
    <div class="grid"><AlbumCard v-for="a in list" :key="a.id" :album="a" /></div>
    <div v-if="loading" class="spinner" />
    <div v-else-if="error" class="empty">{{ error }} <button class="btn" @click="load(false)">重试</button></div>
    <div v-else-if="!list.length" class="empty">暂无专辑</div>
    <div v-else-if="!done" class="more"><button class="btn" @click="load(false)">{{ type === 'random' ? '再来一些' : '加载更多' }}</button></div>
  </div>
</template>

<style scoped>
.filters {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 24px;
  align-items: center;
}
.frow {
  display: flex;
  gap: 6px;
  margin-right: 16px;
}
@media (max-width: 860px) {
  .filters {
    flex-direction: column;
    align-items: stretch;
    gap: 8px;
  }
  .frow {
    overflow-x: auto;
    scrollbar-width: none;
    margin-right: 0;
  }
  .frow::-webkit-scrollbar {
    display: none;
  }
}
.more {
  text-align: center;
  margin-top: 24px;
}
</style>
