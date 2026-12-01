<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, type Artist } from '../lib/api'
import ArtistCard from '../components/ArtistCard.vue'

defineOptions({ name: 'Artists' })
const route = useRoute()
const router = useRouter()
const letters = ['热门', ...'ABCDEFGHIJKLMNOPQRSTUVWXYZ'.split(''), '#']
// NetEase Cloud Music's artist categories: region x 男 / 女 / 组合
const regions = ['华语', '欧美', '日本', '韩国', '其他']
const kinds = [
  { k: '男', label: '男歌手' },
  { k: '女', label: '女歌手' },
  { k: '组合', label: '组合/乐队' },
]
const letter = ref((route.query.l as string) || '热门')
const region = ref((route.query.region as string) || '')
const kind = ref((route.query.kind as string) || '')
const list = ref<Artist[]>([])
const loading = ref(false)
const done = ref(false)
const PAGE = 120
const error = ref('')
let sequence = 0

const title = computed(() => {
  if (!region.value && !kind.value) return '全部歌手'
  const k = kinds.find((x) => x.k === kind.value)?.label ?? '歌手'
  return (region.value || '') + k
})

function pick(r: string, k: string) {
  region.value = r
  kind.value = k
}

async function load(reset = true) {
  if (reset) {
    list.value = []
    done.value = false
  }
  loading.value = true
  error.value = ''
  const version = ++sequence
  try {
    const rs = await api.artists({
      initial: letter.value === '热门' ? undefined : letter.value,
      region: region.value || undefined,
      kind: kind.value || undefined,
      sort: letter.value === '热门' ? 'popular' : undefined,
      offset: list.value.length,
      limit: PAGE,
    })
    if (version !== sequence) return
    list.value.push(...rs)
    done.value = rs.length < PAGE
  } catch (e) {
    if (version === sequence) error.value = (e as Error).message
  } finally {
    if (version === sequence) loading.value = false
  }
}
watch([letter, region, kind], () => {
  router.replace({
    query: { l: letter.value, region: region.value || undefined, kind: kind.value || undefined },
  })
  load()
})
watch(
  () => [route.query.region, route.query.kind],
  ([r, k]) => {
    if (route.name !== 'artists') return
    if ((r ?? '') !== region.value) region.value = (r as string) ?? ''
    if ((k ?? '') !== kind.value) kind.value = (k as string) ?? ''
  },
)
onMounted(() => load())
</script>

<template>
  <div class="page">
    <div class="layout">
      <aside class="cats">
        <button class="cat all" :class="{ on: !region && !kind }" @click="pick('', '')">全部歌手</button>
        <div v-for="r in regions" :key="r" class="group">
          <h3>{{ r }}</h3>
          <button
            v-for="k in kinds"
            :key="k.k"
            class="cat"
            :class="{ on: region === r && kind === k.k }"
            @click="pick(r, k.k)"
          >
            {{ r }}{{ k.label }}
          </button>
        </div>
      </aside>
      <section class="main">
        <h1 class="page-title">{{ title }}</h1>
        <div class="mobile-cats">
          <div class="chips">
            <button class="chip" :class="{ on: !region }" @click="region = ''">全部</button>
            <button v-for="r in regions" :key="r" class="chip" :class="{ on: region === r }" @click="region = r">{{ r }}</button>
          </div>
          <div class="chips">
            <button class="chip" :class="{ on: !kind }" @click="kind = ''">全部</button>
            <button v-for="k in kinds" :key="k.k" class="chip" :class="{ on: kind === k.k }" @click="kind = k.k">{{ k.label }}</button>
          </div>
        </div>
        <div class="chips letters">
          <button v-for="l in letters" :key="l" class="chip" :class="{ on: letter === l }" @click="letter = l">{{ l }}</button>
        </div>
        <div class="grid">
          <ArtistCard v-for="a in list" :key="a.id" :artist="a" />
        </div>
        <div v-if="loading" class="spinner" />
        <div v-else-if="error" class="empty">{{ error }} <button class="btn" @click="load(false)">重试</button></div>
        <div v-else-if="!list.length" class="empty">没有符合条件的歌手</div>
        <div v-else-if="!done" class="more"><button class="btn" @click="load(false)">加载更多</button></div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.layout {
  display: grid;
  grid-template-columns: 180px minmax(0, 1fr);
  gap: 28px;
  align-items: start;
}
.cats {
  position: sticky;
  top: 12px;
  display: flex;
  flex-direction: column;
  border-right: 1px solid var(--line);
  padding-right: 12px;
}
.group {
  border-top: 1px solid var(--line);
  padding: 10px 0 6px;
}
.group h3 {
  margin: 0 0 4px 10px;
  font-size: 15px;
}
.cat {
  display: block;
  width: 100%;
  text-align: left;
  padding: 6px 10px;
  border-radius: 8px;
  color: var(--text-2);
  font-size: 13px;
}
.cat:hover {
  color: var(--text);
  background: var(--bg-hover);
}
.cat.on {
  color: var(--accent);
  background: var(--accent-soft);
  font-weight: 600;
}
.cat.all {
  font-size: 15px;
  font-weight: 600;
  margin-bottom: 8px;
}
.mobile-cats {
  display: none;
}
.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.letters {
  margin-bottom: 22px;
}
.letters .chip {
  padding: 0 10px;
  min-width: 34px;
  justify-content: center;
}
.grid {
  grid-template-columns: repeat(auto-fill, minmax(140px, 1fr));
}
.more {
  text-align: center;
  margin-top: 24px;
}
@media (max-width: 860px) {
  .layout {
    display: block;
  }
  .cats {
    display: none;
  }
  .mobile-cats {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-bottom: 8px;
  }
  .chips {
    flex-wrap: nowrap;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .grid {
    grid-template-columns: repeat(3, 1fr);
  }
}
</style>
