<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api } from '../lib/api'
import { longDur } from '../lib/format'
import { playList } from '../stores/player'
import TrackList from '../components/TrackList.vue'

type Stats = Awaited<ReturnType<typeof api.stats>>
const ranges = [
  { d: 7, n: '最近一周' },
  { d: 30, n: '最近一月' },
  { d: 365, n: '最近一年' },
]
const days = ref(30)
const st = ref<Stats | null>(null)
const error = ref('')
async function load() {
  st.value = null
  error.value = ''
  const range = days.value
  try {
    const result = await api.stats(range)
    if (days.value === range) st.value = result
  } catch (e) {
    if (days.value === range) error.value = (e as Error).message
  }
}
watch(days, load)
onMounted(load)

// plays by hour: one series, magnitude -> single hue bars on a shared baseline.
// Drawn at the box's real width so text stays at its CSS size.
const box = ref<HTMLElement | null>(null)
const W = ref(720)
const narrow = computed(() => W.value < 560)
const H = 190
let ro: ResizeObserver | undefined
watch(box, (el) => {
  ro?.disconnect()
  if (!el) return
  ro = new ResizeObserver(() => (W.value = Math.max(280, Math.round(el.clientWidth))))
  ro.observe(el)
})
onBeforeUnmount(() => ro?.disconnect())
const PAD_B = 22
const PAD_T = 10
const max = computed(() => Math.max(1, ...(st.value?.hours ?? [0])))
const ticks = computed(() => {
  const m = max.value
  const step = m <= 5 ? 1 : Math.ceil(m / 4 / 5) * 5
  const out: number[] = []
  for (let v = 0; v <= m; v += step) out.push(v)
  return out
})
const top = computed(() => Math.max(max.value, ticks.value[ticks.value.length - 1] ?? 1))
const bw = computed(() => (W.value - 30) / 24)
const hover = ref<number | null>(null)
const y = (v: number) => PAD_T + (H - PAD_T - PAD_B) * (1 - v / top.value)
// 4px rounded top, square at the baseline
function bar(i: number, v: number): string {
  const w = Math.max(4, Math.min(28, bw.value * 0.62))
  const x = 30 + i * bw.value + (bw.value - w) / 2
  const y0 = H - PAD_B
  const y1 = y(v)
  const r = Math.min(4, w / 2, y0 - y1)
  if (v <= 0) return ''
  return `M${x},${y0}V${y1 + r}Q${x},${y1} ${x + r},${y1}H${x + w - r}Q${x + w},${y1} ${x + w},${y1 + r}V${y0}Z`
}
const peak = computed(() => {
  const h = st.value?.hours ?? []
  let best = 0
  h.forEach((v, i) => v > h[best] && (best = i))
  return h[best] ? best : -1
})
</script>

<template>
  <div class="page">
    <div class="section-head">
      <h1 class="page-title">听歌统计</h1>
      <div class="chips">
        <button v-for="r in ranges" :key="r.d" class="chip" :class="{ on: days === r.d }" @click="days = r.d">{{ r.n }}</button>
      </div>
    </div>
    <div v-if="error" class="empty">{{ error }} <button class="btn" @click="load">重试</button></div>
    <div v-else-if="!st" class="spinner" />
    <template v-else>
      <div class="tiles">
        <div class="card tile"><span class="muted">播放次数</span><b>{{ st.plays.toLocaleString() }}</b></div>
        <div class="card tile"><span class="muted">听歌时长</span><b>{{ longDur(st.ms_played) }}</b></div>
        <div class="card tile"><span class="muted">听过的歌</span><b>{{ st.tracks.toLocaleString() }}</b></div>
        <div class="card tile"><span class="muted">听过的歌手</span><b>{{ st.artists.toLocaleString() }}</b></div>
      </div>
      <div v-if="!st.plays" class="empty">这段时间还没有听歌记录，听满 30 秒的歌曲会计入统计。</div>
      <template v-else>
        <section class="card chart">
          <h3>一天中什么时候在听</h3>
          <p class="muted sub">按小时统计的播放次数<template v-if="peak >= 0">，最常在 {{ peak }} 点听歌</template></p>
          <div ref="box" class="plot">
          <svg :width="W" :height="H" :viewBox="`0 0 ${W} ${H}`" role="img" aria-label="按小时的播放次数" @mouseleave="hover = null">
            <g class="grid-l">
              <template v-for="t in ticks" :key="t">
                <line :x1="30" :x2="W" :y1="y(t)" :y2="y(t)" />
                <text :x="24" :y="y(t) + 4" text-anchor="end">{{ t }}</text>
              </template>
            </g>
            <g>
              <path v-for="(v, i) in st.hours" :key="i" :d="bar(i, v)" class="bar" :class="{ dim: hover !== null && hover !== i }" />
              <rect v-for="(v, i) in st.hours" :key="'h' + i" :x="30 + i * bw" :y="0" :width="bw" :height="H - PAD_B" fill="transparent" @mouseenter="hover = i" />
            </g>
            <g class="xl">
              <text v-for="h in narrow ? [0, 6, 12, 18] : [0, 3, 6, 9, 12, 15, 18, 21]" :key="h" :x="30 + h * bw + bw / 2" :y="H - 6" text-anchor="middle">{{ h }}时</text>
            </g>
            <g v-if="hover !== null" class="tip" :transform="`translate(${Math.min(30 + hover * bw + bw / 2, W - 60)}, ${Math.max(y(st.hours[hover]) - 34, 2)})`">
              <rect x="-52" y="0" width="104" height="26" rx="6" />
              <text x="0" y="17" text-anchor="middle">{{ hover }}:00 · {{ st.hours[hover] }} 次</text>
            </g>
          </svg>
          </div>
        </section>
        <div class="two">
          <section class="card">
            <h3>最常听的歌手</h3>
            <ol class="rank">
              <li v-for="(a, i) in st.top_artists" :key="a.id">
                <span class="no">{{ i + 1 }}</span>
                <RouterLink :to="`/artist/${a.id}`" class="link ellipsis">{{ a.name }}</RouterLink>
                <span class="faint">{{ a.count }} 次</span>
              </li>
            </ol>
          </section>
          <section class="card">
            <div class="section-head">
              <h3>最常听的歌</h3>
              <button class="btn small" @click="playList(st.top_tracks, 0)">播放</button>
            </div>
            <TrackList :tracks="st.top_tracks" :show-album="false" />
          </section>
        </div>
      </template>
    </template>
  </div>
</template>

<style scoped>
.chips {
  display: flex;
  gap: 6px;
}
.tiles {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 14px;
  margin-bottom: 16px;
}
.tile {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.tile b {
  font-size: 24px;
}
.chart h3,
.card h3 {
  margin: 0;
  font-size: 16px;
}
.sub {
  margin: 4px 0 10px;
  font-size: 12px;
}
svg {
  display: block;
}
.grid-l line {
  stroke: var(--line);
  stroke-width: 1;
}
.grid-l text,
.xl text {
  fill: var(--text-3);
  font-size: 11px;
}
.bar {
  fill: var(--accent);
  transition: opacity 0.15s;
}
.bar.dim {
  opacity: 0.45;
}
.tip rect {
  fill: var(--bg-elev2);
  stroke: var(--line);
}
.tip text {
  fill: var(--text);
  font-size: 11px;
}
.two {
  display: grid;
  grid-template-columns: 1fr 2fr;
  align-items: start;
  gap: 16px;
  margin-top: 16px;
}
.plot {
  width: 100%;
  overflow: hidden;
}
.rank {
  list-style: none;
  padding: 0;
  margin: 10px 0 0;
}
.rank li {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 8px 0;
  border-bottom: 1px solid var(--line);
}
.rank li a {
  flex: 1;
}
.no {
  width: 22px;
  color: var(--text-3);
  font-variant-numeric: tabular-nums;
}
.rank li:nth-child(-n + 3) .no {
  color: var(--accent);
  font-weight: 700;
}
@media (max-width: 860px) {
  .tiles {
    grid-template-columns: 1fr 1fr;
  }
  .two {
    grid-template-columns: 1fr;
  }
}
</style>
