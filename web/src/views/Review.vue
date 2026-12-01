<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Download, Play } from 'lucide-vue-next'
import { api, type Stats } from '../lib/api'
import { playList } from '../stores/player'

const now = new Date().getFullYear()
const years = Array.from({ length: 5 }, (_, i) => now - i)
const year = ref(now)
const st = ref<Stats | null>(null)
const error = ref('')
watch(
  year,
  async (y) => {
    st.value = null
    error.value = ''
    try {
      const result = await api.stats(0, y)
      if (year.value === y) st.value = result
    } catch (e) {
      if (year.value === y) error.value = (e as Error).message
    }
  },
  { immediate: true },
)
const hours = computed(() => Math.round((st.value?.ms_played ?? 0) / 3600000))
const peakHour = computed(() => {
  const h = st.value?.hours ?? []
  let best = -1
  h.forEach((v, i) => v > (h[best] ?? 0) && (best = i))
  return best
})
const maxMonth = computed(() => Math.max(1, ...(st.value?.months ?? [1])))
const when = (h: number) => (h < 5 ? '深夜' : h < 9 ? '清晨' : h < 12 ? '上午' : h < 14 ? '中午' : h < 18 ? '下午' : h < 22 ? '晚上' : '深夜')
const day = (d?: string) => (d ? `${Number(d.slice(5, 7))} 月 ${Number(d.slice(8, 10))} 日` : '')

// 存成一张竖图（和 App 的分享图一样的内容）
function saveImage() {
  const s = st.value
  if (!s) return
  const W = 1080
  const H = 1920
  const c = document.createElement('canvas')
  c.width = W
  c.height = H
  const g = c.getContext('2d')!
  const bg = g.createLinearGradient(0, 0, W, H)
  bg.addColorStop(0, '#2b1055')
  bg.addColorStop(1, '#d53369')
  g.fillStyle = bg
  g.fillRect(0, 0, W, H)
  g.fillStyle = '#fff'
  const font = (px: number, w = 400) => (g.font = `${w} ${px}px -apple-system, "PingFang SC", "Microsoft YaHei", sans-serif`)
  let y = 170
  font(54, 600)
  g.fillText(`${year.value} 年听歌回顾`, 90, y)
  y += 150
  font(150, 800)
  g.fillText(s.plays.toLocaleString(), 90, y)
  font(44)
  g.fillText(`次播放 · ${hours.value} 小时 · ${s.tracks} 首歌 · ${s.artists} 位歌手`, 90, y + 76)
  y += 220
  const block = (title: string, rows: string[]) => {
    font(40, 700)
    g.globalAlpha = 0.75
    g.fillText(title, 90, y)
    g.globalAlpha = 1
    y += 70
    font(48, 500)
    rows.forEach((r, i) => {
      const t = `${i + 1}. ${r}`
      g.fillText(t.length > 22 ? t.slice(0, 21) + '…' : t, 90, y)
      y += 68
    })
    y += 50
  }
  block('最爱的歌手', s.top_artists.slice(0, 5).map((a) => `${a.name}（${a.count} 次）`))
  block('最爱的歌', s.top_tracks.slice(0, 5).map((t) => `${t.title} - ${t.artist}`))
  font(44)
  if (peakHour.value >= 0) g.fillText(`最常在${when(peakHour.value)} ${peakHour.value} 点听歌`, 90, y)
  if (s.busiest_day) g.fillText(`${day(s.busiest_day)}听得最多：${s.busiest_day_plays} 首`, 90, y + 70)
  g.globalAlpha = 0.6
  font(36)
  g.fillText('SMPlayer', 90, H - 90)
  c.toBlob((b) => {
    if (!b) return
    const a = document.createElement('a')
    a.href = URL.createObjectURL(b)
    a.download = `听歌回顾-${year.value}.png`
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 5000)
  }, 'image/png')
}
</script>

<template>
  <div class="page narrow">
    <div class="section-head">
      <h1 class="page-title">年度回顾</h1>
      <div class="chips">
        <button v-for="y in years" :key="y" class="chip" :class="{ on: year === y }" @click="year = y">{{ y }}</button>
      </div>
    </div>
    <div v-if="error" class="empty">{{ error }}</div>
    <div v-else-if="!st" class="spinner" />
    <div v-else-if="!st.plays" class="empty">{{ year }} 年还没有记录。网页、手机、Mac 上听满 30 秒的歌都会记下来。</div>
    <template v-else>
      <section class="hero">
        <div class="yr">{{ year }}</div>
        <div class="big">{{ st.plays.toLocaleString() }}<small> 次播放</small></div>
        <div class="sub">{{ hours }} 小时 · {{ st.tracks.toLocaleString() }} 首歌 · {{ st.artists }} 位歌手</div>
        <div class="facts">
          <div v-if="peakHour >= 0">最常在<b>{{ when(peakHour) }} {{ peakHour }} 点</b>听歌</div>
          <div v-if="st.busiest_day"><b>{{ day(st.busiest_day) }}</b>听得最多，一天 {{ st.busiest_day_plays }} 首</div>
          <div v-if="st.first_track">这一年的第一首：<b>{{ st.first_track.title }}</b> - {{ st.first_track.artist }}</div>
        </div>
        <button class="btn save" @click="saveImage"><Download :size="16" />存成图片</button>
      </section>

      <section class="card">
        <h3>每个月</h3>
        <div class="months">
          <div v-for="(v, i) in st.months" :key="i" class="mo" :title="`${i + 1} 月 · ${v} 次`">
            <div class="bar" :style="{ height: (v / maxMonth) * 100 + '%' }" />
            <span>{{ i + 1 }}</span>
          </div>
        </div>
      </section>

      <div class="two">
        <section class="card">
          <h3>最爱的歌手</h3>
          <ol class="rank">
            <li v-for="(a, i) in st.top_artists.slice(0, 5)" :key="a.id">
              <span class="no">{{ i + 1 }}</span>
              <RouterLink :to="`/artist/${a.id}`" class="link ellipsis">{{ a.name }}</RouterLink>
              <span class="faint">{{ a.count }} 次</span>
            </li>
          </ol>
        </section>
        <section class="card">
          <h3>最常听的专辑</h3>
          <ol class="rank">
            <li v-for="(a, i) in st.top_albums.slice(0, 5)" :key="a.id">
              <span class="no">{{ i + 1 }}</span>
              <RouterLink :to="`/album/${a.id}`" class="link ellipsis">{{ a.name }}<span class="faint"> · {{ a.artist }}</span></RouterLink>
              <span class="faint">{{ a.count }} 次</span>
            </li>
          </ol>
        </section>
      </div>
      <section class="card">
        <div class="section-head">
          <h3>最爱的歌</h3>
          <button class="btn small" @click="playList(st.top_tracks, 0)"><Play :size="14" fill="currentColor" />播放</button>
        </div>
        <ol class="rank">
          <li v-for="(t, i) in st.top_tracks.slice(0, 10)" :key="t.id">
            <span class="no">{{ i + 1 }}</span>
            <a class="link ellipsis" @click="playList(st.top_tracks, i)">{{ t.title }}<span class="faint"> · {{ t.artist }}</span></a>
            <span class="faint">{{ t.count }} 次</span>
          </li>
        </ol>
      </section>
    </template>
  </div>
</template>

<style scoped>
.narrow {
  max-width: 900px;
}
.chips {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.section-head {
  flex-wrap: wrap;
  gap: 10px;
}
.page-title {
  white-space: nowrap;
}
.hero {
  position: relative;
  border-radius: 20px;
  padding: 28px;
  color: #fff;
  background: linear-gradient(135deg, #2b1055, #d53369);
  margin-bottom: 16px;
}
.yr {
  font-size: 15px;
  opacity: 0.8;
}
.big {
  font-size: 56px;
  font-weight: 800;
  line-height: 1.15;
}
.big small {
  font-size: 18px;
  font-weight: 500;
}
.sub {
  opacity: 0.85;
}
.facts {
  margin-top: 18px;
  display: grid;
  gap: 6px;
}
.facts b {
  margin: 0 3px;
}
.save {
  position: absolute;
  right: 20px;
  top: 20px;
  background: rgba(255, 255, 255, 0.18);
  color: #fff;
  border: none;
}
.card {
  margin-bottom: 16px;
}
h3 {
  margin: 0 0 12px;
  font-size: 16px;
}
.months {
  display: grid;
  grid-template-columns: repeat(12, 1fr);
  gap: 6px;
  height: 140px;
  align-items: end;
}
.mo {
  height: 100%;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  color: var(--text-3);
}
.bar {
  width: 70%;
  min-height: 2px;
  border-radius: 4px 4px 0 0;
  background: var(--accent);
}
.two {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 16px;
}
.rank {
  list-style: none;
  margin: 0;
  padding: 0;
}
.rank li {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 0;
}
.rank .link {
  flex: 1;
  min-width: 0;
  cursor: pointer;
}
.no {
  width: 20px;
  color: var(--text-3);
  font-variant-numeric: tabular-nums;
}
@media (max-width: 860px) {
  .two {
    grid-template-columns: 1fr;
  }
  .big {
    font-size: 44px;
  }
  .save {
    position: static;
    margin-top: 16px;
  }
}
</style>
