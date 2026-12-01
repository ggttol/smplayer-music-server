<script setup lang="ts">
import { onActivated, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Play, Radio, CalendarDays, RefreshCw, Music, MoreHorizontal } from 'lucide-vue-next'
import { api, coverURL, type Album, type Home } from '../lib/api'
import { badge, dur } from '../lib/format'
import { current, playList, startRadio } from '../stores/player'
import { openTrackMenu } from '../stores/ui'
import AlbumCard from '../components/AlbumCard.vue'
import ArtistCard from '../components/ArtistCard.vue'
import Cover from '../components/Cover.vue'
import ScrollRow from '../components/ScrollRow.vue'

defineOptions({ name: 'Home' })
const router = useRouter()
const home = ref<Home | null>(null)
const random = ref<Album[]>([])
let loadedAt = 0
const error = ref('')

async function load() {
  error.value = ''
  try {
    home.value = await api.home()
    random.value = home.value.random_albums ?? []
    loadedAt = Date.now()
  } catch (e) {
    error.value = (e as Error).message
  }
}
async function reshuffle() {
  random.value = await api.albums({ type: 'random', limit: 12 })
}
onActivated(() => Date.now() - loadedAt > 10 * 60 * 1000 && load())

// 和 App 一样按钟点问好
const hello = (() => {
  const h = new Date().getHours()
  return h >= 5 && h < 11 ? '早上好' : h >= 11 && h < 13 ? '中午好' : h >= 13 && h < 18 ? '下午好' : '晚上好'
})()
const today = `${new Date().getMonth() + 1}月${new Date().getDate()}日`
const regionIcon: Record<string, string> = { 华语: '华', 欧美: 'EN', 韩国: 'K', 日本: 'J', 其他: '…' }
</script>

<template>
  <div class="page">
    <div v-if="error" class="empty">{{ error }} <button class="btn" @click="load">重试</button></div>
    <div v-else-if="!home" class="spinner" />
    <template v-else>
      <h1 class="page-title hello">{{ hello }}</h1>
      <div class="hero">
        <button class="hc daily" @click="router.push('/daily')">
          <Music class="note" :size="84" />
          <CalendarDays :size="24" />
          <b>每日推荐</b>
          <small>{{ today }}<template v-if="home.daily?.length"> · {{ home.daily.length }} 首</template></small>
          <span class="go" title="播放每日推荐" @click.stop="home.daily?.length && playList(home.daily, 0)"><Play :size="20" fill="currentColor" /></span>
        </button>
        <button class="hc fm" @click="startRadio()">
          <Radio :size="24" />
          <b>随心听</b>
          <small>根据你的口味一直放下去</small>
          <span class="go"><Play :size="20" fill="currentColor" /></span>
        </button>
      </div>

      <section v-if="home.daily?.length" class="section">
        <div class="section-head">
          <h2>今日为你推荐</h2>
          <RouterLink to="/daily">全部</RouterLink>
        </div>
        <div class="songs">
          <div v-for="(t, i) in home.daily.slice(0, 12)" :key="t.id" class="song" :class="{ on: current?.id === t.id }" @click="playList(home.daily!, i)">
            <Cover :src="coverURL('track', t.id, 120)" :seed="t.album || t.title" />
            <div class="st">
              <div class="sn ellipsis">{{ t.title }}</div>
              <div class="ellipsis faint"><span v-if="badge(t)" class="tag">{{ badge(t) }}</span> {{ t.artist }}<template v-if="t.why"> · {{ t.why }}</template></div>
            </div>
            <span class="sd faint">{{ dur(t.duration_ms) }}</span>
            <button class="icon-btn" title="更多" @click.stop="openTrackMenu($event, [t])"><MoreHorizontal :size="18" /></button>
          </div>
        </div>
      </section>

      <section v-if="home.recent_albums?.length" class="section">
        <div class="section-head"><h2>最近常听</h2><RouterLink to="/history">最近播放</RouterLink></div>
        <ScrollRow><AlbumCard v-for="a in home.recent_albums" :key="a.id" :album="a" /></ScrollRow>
      </section>

      <section v-if="home.new_albums?.length" class="section">
        <div class="section-head"><h2>新入库</h2><RouterLink :to="{ path: '/albums', query: { type: 'newest' } }">全部</RouterLink></div>
        <ScrollRow><AlbumCard v-for="a in home.new_albums" :key="a.id" :album="a" /></ScrollRow>
      </section>

      <section class="section">
        <div class="section-head">
          <h2>随便听听</h2>
          <a href="#" @click.prevent="reshuffle"><RefreshCw :size="13" style="vertical-align: -2px" /> 换一批</a>
        </div>
        <ScrollRow><AlbumCard v-for="a in random" :key="a.id" :album="a" /></ScrollRow>
      </section>

      <section v-if="home.hires_albums?.length" class="section">
        <div class="section-head"><h2>Hi-Res 高解析</h2><RouterLink :to="{ path: '/albums', query: { type: 'hires' } }">更多</RouterLink></div>
        <ScrollRow><AlbumCard v-for="a in home.hires_albums" :key="a.id" :album="a" /></ScrollRow>
      </section>

      <section v-if="home.artists?.length" class="section">
        <div class="section-head"><h2>歌手</h2><RouterLink to="/artists">全部歌手</RouterLink></div>
        <ScrollRow class="artists"><ArtistCard v-for="a in home.artists" :key="a.id" :artist="a" /></ScrollRow>
      </section>

      <section class="section">
        <div class="section-head"><h2>按地区</h2></div>
        <div class="regions">
          <RouterLink v-for="r in home.regions" :key="r.name" :to="{ path: '/artists', query: { region: r.name } }" class="region">
            <span class="ri">{{ regionIcon[r.name] ?? r.name.slice(0, 1) }}</span>
            <div>
              <b>{{ r.name }}</b>
              <div class="faint">{{ r.artists }} 位歌手<span class="rn"> · {{ r.tracks.toLocaleString() }} 首</span></div>
            </div>
          </RouterLink>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.hello {
  font-size: 30px;
}
.hero {
  display: grid;
  grid-auto-flow: column;
  grid-auto-columns: minmax(280px, 1fr);
  gap: 14px;
  overflow-x: auto;
  scrollbar-width: none;
}
.hero::-webkit-scrollbar {
  display: none;
}
/* the apps' two big cards */
.hc {
  position: relative;
  overflow: hidden;
  height: 168px;
  padding: 18px;
  border-radius: 18px;
  color: #fff;
  text-align: left;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  gap: 2px;
}
.hc::after {
  content: '';
  position: absolute;
  inset: 50% 0 0;
  background: linear-gradient(transparent, rgba(0, 0, 0, 0.32));
  pointer-events: none;
}
.hc > * {
  position: relative;
  z-index: 1;
}
.hc b {
  font-size: 24px;
  line-height: 1.25;
  margin-top: 6px;
}
.hc small {
  font-size: 14px;
  opacity: 0.9;
}
.daily {
  background: linear-gradient(120deg, #f04d55, #ff8a45);
}
.fm {
  background: linear-gradient(120deg, #3f3bd8, #8a4fe0);
}
.note {
  position: absolute !important;
  left: 46%;
  top: 22%;
  opacity: 0.25;
  z-index: 0 !important;
}
.go {
  position: absolute !important;
  right: 16px;
  bottom: 16px;
  width: 44px;
  height: 44px;
  border-radius: 50%;
  background: rgba(255, 255, 255, 0.28);
  display: grid;
  place-items: center;
  padding-left: 2px;
}
.songs {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 2px 24px;
}
.song {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 7px 4px 7px 8px;
  border-radius: 10px;
  min-width: 0;
  cursor: pointer;
}
.song:hover {
  background: var(--bg-hover);
}
.song :deep(.cover) {
  width: 46px;
  flex: none;
  border-radius: 6px;
}
.st {
  min-width: 0;
  flex: 1;
}
.sn {
  font-size: 15px;
}
.song.on .sn {
  color: var(--accent);
}
.st .faint {
  font-size: 12px;
}
.sd {
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}
.artists :deep(.row-scroll) {
  grid-auto-columns: 140px;
}
@media (max-width: 860px) {
  .artists :deep(.row-scroll) {
    grid-auto-columns: 96px;
  }
}
.regions {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 12px;
}
.region {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 14px;
  border-radius: 14px;
  background: var(--bg-elev);
  border: 1px solid var(--line);
}
.region:hover {
  background: var(--bg-elev2);
}
.ri {
  width: 44px;
  height: 44px;
  border-radius: 12px;
  background: var(--accent-soft);
  color: var(--accent);
  font-weight: 800;
  display: grid;
  place-items: center;
}
.region .faint {
  font-size: 12px;
}
@media (max-width: 1100px) {
  .songs {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 860px) {
  .hello {
    font-size: 28px;
    margin-top: 0;
  }
  .hero {
    grid-auto-columns: 72%;
    margin: 0 -16px;
    padding: 0 16px;
    gap: 12px;
  }
  .hc {
    height: 156px;
  }
  .rn {
    display: none;
  }
  /* 四首一列，横着滑，和 App 一样 */
  .songs {
    grid-template-columns: none;
    grid-template-rows: repeat(4, auto);
    grid-auto-flow: column;
    grid-auto-columns: 86%;
    gap: 0 14px;
    overflow-x: auto;
    margin: 0 -16px;
    padding: 0 16px;
    scrollbar-width: none;
  }
  .songs::-webkit-scrollbar {
    display: none;
  }
  .song {
    padding: 6px 0;
  }
  .regions {
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }
  .region {
    padding: 12px;
    gap: 10px;
  }
  .ri {
    width: 36px;
    height: 36px;
    border-radius: 10px;
    font-size: 13px;
  }
}
</style>
