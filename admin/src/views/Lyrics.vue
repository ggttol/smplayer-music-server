<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import Icon from '../Icon.vue'
import { api, type Lyric } from '../api'
import { attempt, day, num, toast } from '../ui'

const route = useRoute()
const q = ref('')
const filter = ref(typeof route.query.f === 'string' ? route.query.f : 'all')
const items = ref<Lyric[] | null>(null)
const more = ref(false)
const counts = ref<Record<string, number>>({})
const cur = ref<Lyric | null>(null)
const busy = ref('')
const error = ref('')
let selected = 0

const filters = [
  ['all', '全部'],
  ['none', '没找到'],
  ['rejected', '质检没过'],
  ['retry', '等着重查'],
  ['plain', '没有时间轴'],
  ['yue', '标了粤语'],
  ['removed', '已去掉'],
  ['pending', '还没查'],
]
const statusText: Record<Lyric['status'], [string, string]> = {
  synced: ['有同步歌词', 'ok'],
  plain: ['只有文字', ''],
  none: ['没找到', 'bad'],
  rejected: ['质检没过', 'warn'],
  retry: ['等着重查', 'warn'],
  removed: ['已去掉', ''],
  pending: ['还没查', ''],
}

let seq = 0
async function load() {
  const n = ++seq
  try {
    const r = await api.lyrics(q.value.trim(), filter.value)
    if (n !== seq) return // a newer search has gone out
    items.value = r.items
    more.value = r.more
    error.value = ''
  } catch (e) {
    if (n === seq) error.value = (e as Error).message
  }
}
let typing: number | undefined
watch(q, () => {
  clearTimeout(typing)
  typing = window.setTimeout(load, 300)
})
watch(filter, load)
onMounted(() => {
  load()
  api.lyricsCounts().then((c) => (counts.value = c)).catch(() => {})
})

async function open(id: number) {
  const version = ++selected
  cur.value = null
  await attempt(async () => {
    const lyric = await api.lyric(id)
    if (version === selected) cur.value = lyric
  })
}
function put(l: Lyric) {
  if (cur.value?.id === l.id) cur.value = l
  load()
  api.lyricsCounts(true).then((c) => (counts.value = c)).catch(() => {})
}
async function refetch(other: boolean) {
  if (!cur.value) return
  const id = cur.value.id
  busy.value = other ? 'other' : 'again'
  await attempt(async () => {
    const l = await api.refetchLyric(id, other)
    put(l)
    toast(l.status === 'synced' || l.status === 'plain' ? `找到了，来自${l.source_name || '文件'}` : '这次还是没找到')
  })
  busy.value = ''
}
async function remove() {
  if (!cur.value) return
  if (!confirm('不要这份歌词？\n以后也不会再自动去找，除非你在这里点“重新查找”。')) return
  const id = cur.value.id
  busy.value = 'remove'
  await attempt(async () => put(await api.removeLyric(id)), '已去掉')
  busy.value = ''
}

interface Line {
  t: string
  s: string
}
// "[00:21.40]明月几时有" -> time + text; lines without a time keep an empty time column
const lines = computed<Line[]>(() =>
  (cur.value?.lrc ?? '')
    .split('\n')
    .map((raw) => {
      const m = raw.match(/^((?:\[\d{1,3}:\d{1,2}(?:[.:]\d{1,3})?\])+)(.*)$/)
      return m ? { t: m[1].slice(1, m[1].indexOf(']')), s: m[2].trim() } : { t: '', s: raw.trim() }
    })
    .filter((l) => l.s && !/^\[[a-z]+:/.test(l.s)),
)
const online = computed(() => ['netease', 'qq', 'kugou', 'lrclib'].includes(cur.value?.source ?? ''))
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>歌词</h1>
      <div class="muted">查一首歌的歌词是哪来的、为什么没有，让它重新查</div>
    </div>

    <div class="page-head" style="gap: 10px">
      <label class="field" style="flex: 1 1 260px; max-width: 360px; height: 44px">
        <Icon name="search" :size="16" />
        <input v-model="q" type="search" aria-label="搜歌名或歌手" placeholder="搜歌名或歌手" style="font-weight: 600" />
      </label>
      <button v-for="[key, label] in filters" :key="key" class="chip" :class="{ on: filter === key }" :aria-pressed="filter === key" @click="filter = key">
        {{ label }}<span v-if="counts[key] != null" class="n">{{ num(counts[key]) }}</span>
      </button>
    </div>

    <div class="cols">
      <section class="card" style="flex: 3 1 520px" aria-label="歌曲">
        <div v-if="error" class="empty">{{ error }} <button class="btn" @click="load">重试</button></div>
        <div v-else-if="!items" class="empty">正在读取…</div>
        <template v-else>
          <div class="scroll-x">
            <table style="min-width: 640px">
              <thead>
                <tr>
                  <th>歌曲</th>
                  <th>歌词来源</th>
                  <th>结果</th>
                  <th>查于</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="r in items" :key="r.id" class="click" :class="{ on: cur?.id === r.id }" @click="open(r.id)">
                  <td class="song">
                    <div>
                      <b>{{ r.title }}</b> <span class="muted">— {{ r.artist }}</span>
                    </div>
                    <div class="tiny faint">{{ r.album || '单曲' }}</div>
                  </td>
                  <td style="white-space: nowrap">{{ r.source_name || '—' }}</td>
                  <td>
                    <span class="tag" :class="statusText[r.status][1]">{{ statusText[r.status][0] }}</span>
                    <span v-if="r.yue" class="tag" style="margin-left: 6px">粤语</span>
                  </td>
                  <td class="num muted" style="white-space: nowrap">{{ r.fetched_at ? day(r.fetched_at).slice(5) : '—' }}</td>
                </tr>
                <tr v-if="!items.length">
                  <td colspan="4" class="empty">{{ q.trim() ? '没有搜到这首歌' : '这一类里没有歌' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="row small muted">
            <template v-if="q.trim()">找到 {{ items.length }}{{ more ? '+' : '' }} 首{{ more ? '，只列出前 100 首，再多打几个字' : '' }}</template>
            <template v-else>最近查过的 {{ items.length }} 首{{ more ? '，搜歌名或歌手找别的' : '' }}</template>
          </div>
        </template>
      </section>

      <aside v-if="cur" class="card detail" aria-label="歌词详情">
        <div class="head">
          <div class="grow">
            <div style="font-size: 18px; font-weight: 700; overflow-wrap: anywhere">{{ cur.title }}</div>
            <div class="small muted" style="overflow-wrap: anywhere">{{ cur.artist }}{{ cur.album ? ' · ' + cur.album : '' }}</div>
          </div>
          <button class="x" aria-label="关闭详情" @click="cur = null"><Icon name="close" /></button>
        </div>

        <div class="sec meta">
          <div>
            <div class="tiny faint">结果</div>
            <b>{{ statusText[cur.status][0] }}</b>
          </div>
          <div>
            <div class="tiny faint">来源</div>
            <b>{{ cur.source_name || '—' }}</b>
          </div>
          <div>
            <div class="tiny faint">语种标记</div>
            <b>{{ cur.yue ? '粤语' : '无' }}</b>
          </div>
          <div>
            <div class="tiny faint">查于</div>
            <b class="num">{{ cur.fetched_at ? day(cur.fetched_at) : '—' }}</b>
          </div>
        </div>
        <div v-if="cur.note" class="sec"><div class="note">{{ cur.note }}</div></div>

        <div v-if="lines.length" class="sec">
          <div class="tiny faint">歌词内容</div>
          <div class="lrc">
            <div v-for="(l, i) in lines" :key="i"><span class="num">{{ l.t }}</span><span>{{ l.s }}</span></div>
          </div>
        </div>

        <div class="sec">
          <button class="btn dark big" :disabled="!!busy" @click="refetch(false)">{{ busy === 'again' ? '正在查…' : '重新查找' }}</button>
          <div style="display: flex; gap: 8px">
            <button class="btn big" style="flex: 1 1 0" :disabled="!!busy || !online" @click="refetch(true)">{{ busy === 'other' ? '正在查…' : '换一个来源' }}</button>
            <button class="btn big danger" style="flex: 1 1 0" :disabled="!!busy || cur.status === 'removed' || cur.status === 'pending'" @click="remove">不要这份歌词</button>
          </div>
          <div class="small muted">不提供手动编辑歌词：不对就换来源或去掉，让任务自己再找。</div>
        </div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.song {
  padding-top: 10px;
  padding-bottom: 10px;
  height: auto;
  min-width: 240px;
  overflow-wrap: anywhere;
}
.detail {
  flex: 1 1 340px;
  max-width: 440px;
  position: sticky;
  top: 20px;
}
.head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 18px 14px 14px 20px;
}
.x {
  flex: 0 0 auto;
  width: 40px;
  height: 40px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--ink-2);
}
.x:hover {
  background: var(--bg);
}
.sec {
  padding: 14px 20px;
  border-top: 1px solid var(--line);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.meta {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px 16px;
}
.lrc {
  max-height: 320px;
  overflow: auto;
  padding: 12px 14px;
  border-radius: 12px;
  background: var(--soft);
  font-size: 13px;
  line-height: 1.9;
  color: var(--ink);
}
.lrc > div {
  display: flex;
  gap: 12px;
}
.lrc .num {
  flex: 0 0 78px;
  color: var(--ink-3);
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
}
/* narrow screens: the detail covers the page instead of sitting far below the list */
@media (max-width: 1100px) {
  .detail {
    position: fixed;
    inset: 0;
    z-index: 40;
    max-width: none;
    border-radius: 0;
    border: 0;
    overflow: auto;
  }
}
/* clear the floating tab bar */
@media (max-width: 860px) {
  .detail {
    padding-bottom: calc(78px + env(safe-area-inset-bottom));
  }
}
</style>
