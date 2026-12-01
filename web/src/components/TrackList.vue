<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Heart, Play, Volume2, MoreHorizontal, Music2 } from 'lucide-vue-next'
import { trackCover, type Track } from '../lib/api'
import { dur, badge } from '../lib/format'
import { player, current, playList } from '../stores/player'
import { toggleStar } from '../stores/stars'
import { openTrackMenu } from '../stores/ui'
import Cover from './Cover.vue'

const props = withDefaults(
  defineProps<{
    tracks: Track[]
    showAlbum?: boolean
    showArtist?: boolean
    numbered?: boolean
    playlistId?: number
    discs?: boolean
    /** small artwork per row; defaults on for lists that mix albums */
    covers?: boolean
    empty?: string
  }>(),
  { showAlbum: true, showArtist: true, numbered: true, covers: undefined, empty: '暂无歌曲' },
)
const withCovers = computed(() => props.covers ?? !props.discs)
const shown = ref(150)
watch(() => props.tracks, () => { shown.value = 150 })

const groups = computed(() => {
  const visible = props.tracks.slice(0, shown.value)
  if (!props.discs) return [{ disc: 0, items: visible.map((t, i) => ({ t, i })) }]
  const out: { disc: number; items: { t: Track; i: number }[] }[] = []
  visible.forEach((t, i) => {
    const d = t.disc ?? 0
    if (!out.length || out[out.length - 1].disc !== d) out.push({ disc: d, items: [] })
    out[out.length - 1].items.push({ t, i })
  })
  return out
})
const multiDisc = computed(() => props.discs && groups.value.length > 1)

function play(i: number) {
  playList(props.tracks, i)
}
</script>

<template>
  <div class="tl" :class="{ covers: withCovers, compact: !withCovers }">
    <div v-if="tracks.length" class="hd row">
      <span class="n">#</span>
      <span class="title">标题</span>
      <span v-if="showAlbum" class="album hide-m">专辑</span>
      <span class="d hide-m">时长</span>
      <span class="act" />
    </div>
    <template v-for="g in groups" :key="g.disc">
      <div v-if="multiDisc" class="disc">CD {{ g.disc || 1 }}</div>
      <div
        v-for="{ t, i } in g.items"
        :key="t.id + '-' + i"
        class="row tr"
        :class="{ on: current?.id === t.id }"
        @dblclick="play(i)"
        @contextmenu="openTrackMenu($event, [t], playlistId ? { playlistId, index: i } : undefined)"
      >
        <span class="n">
          <Volume2 v-if="current?.id === t.id && player.playing" :size="15" class="eq" />
          <template v-else>
            <span class="num">{{ numbered ? (t.track_no && discs ? t.track_no : i + 1) : '' }}</span>
            <button class="pb" title="播放" @click="play(i)"><Play :size="14" fill="currentColor" /></button>
          </template>
        </span>
        <span class="title" @click="play(i)">
          <Cover v-if="withCovers" class="tc" :src="trackCover(t, 120)" :seed="t.album || t.title" />
          <span class="tx">
          <span class="tt ellipsis">{{ t.title }}</span>
          <span class="ta ellipsis muted">
            <span v-if="badge(t)" class="tag">{{ badge(t) }}</span>
            <RouterLink v-if="showArtist && t.artist_id" :to="`/artist/${t.artist_id}`" class="link" @click.stop>{{ t.artist }}</RouterLink>
            <span v-else-if="showArtist">{{ t.artist || '未知歌手' }}</span>
            <span v-if="t.why" class="why faint ellipsis">· {{ t.why }}</span>
          </span>
          </span>
        </span>
        <span v-if="showAlbum" class="album hide-m ellipsis muted">
          <RouterLink v-if="t.album_id" :to="`/album/${t.album_id}`" class="link">{{ t.album }}</RouterLink>
          <span v-else class="faint">单曲</span>
        </span>
        <span class="d faint">{{ dur(t.duration_ms) }}</span>
        <span class="act">
          <button class="icon-btn heart" :class="{ on: t.starred }" title="喜欢" @click.stop="toggleStar('track', t)">
            <Heart :size="16" :fill="t.starred ? 'currentColor' : 'none'" />
          </button>
          <button class="icon-btn" title="更多" @click.stop="openTrackMenu($event, [t], playlistId ? { playlistId, index: i } : undefined)">
            <MoreHorizontal :size="16" />
          </button>
        </span>
      </div>
    </template>
    <button v-if="tracks.length > shown" class="btn" @click="shown += 150">显示更多歌曲</button>
    <div v-if="!tracks.length" class="empty">
      <Music2 :size="34" />
      <div>{{ empty }}</div>
    </div>
  </div>
</template>

<style scoped>
.row {
  display: grid;
  grid-template-columns: 44px minmax(0, 3fr) minmax(0, 2fr) 64px 80px;
  align-items: center;
  gap: 12px;
  padding: 0 10px;
}
.tl:not(:has(.album)) .row {
  grid-template-columns: 44px minmax(0, 1fr) 64px 80px;
}
.hd {
  height: 34px;
  font-size: 12px;
  color: var(--text-3);
  border-bottom: 1px solid var(--line);
  margin-bottom: 4px;
}
.disc {
  padding: 14px 10px 6px;
  font-size: 13px;
  font-weight: 700;
  color: var(--text-2);
}
.tr {
  height: 58px;
  border-radius: 10px;
  cursor: default;
}
/* reveal-on-hover only with a mouse: on iPhone a hover that shows new
   content eats the first tap, so a song needed two taps to play */
@media (hover: hover) {
  .tr:hover {
    background: var(--bg-hover);
  }
  .tr:hover .num {
    display: none;
  }
  .tr:hover .pb {
    display: inline-grid;
  }
  .tr:hover .heart {
    opacity: 1;
  }
}
.tr:active {
  background: var(--bg-hover);
}
@media (hover: none) {
  .heart:not(.on) {
    opacity: 1;
  }
}
.tr.on .tt {
  color: var(--accent);
}
.n {
  text-align: center;
  color: var(--text-3);
  font-variant-numeric: tabular-nums;
  position: relative;
}
.eq {
  color: var(--accent);
}
.pb {
  display: none;
  color: var(--text);
}
.title {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
  cursor: pointer;
}
.tx {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.tc {
  width: 40px;
  height: 40px;
  flex: none;
  border-radius: 6px;
}
.tc :deep(svg) {
  width: 16px;
  height: 16px;
}
.compact .tr {
  height: 58px;
}
.empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
}
.empty svg {
  opacity: 0.5;
}
.tt {
  font-size: 15px;
}
.ta {
  font-size: 12px;
  display: flex;
  align-items: center;
  gap: 6px;
}
.ta .tag {
  vertical-align: 0;
}
.tr + .tr {
  box-shadow: inset 0 1px 0 var(--line);
  border-radius: 0;
}
.album {
  font-size: 13px;
}
.d {
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}
.act {
  display: flex;
  justify-content: flex-end;
  gap: 2px;
}
.act .icon-btn {
  width: 30px;
  height: 30px;
}
.heart:not(.on) {
  opacity: 0;
}
@media (max-width: 860px) {
  .row,
  .tl:not(:has(.album)) .row {
    grid-template-columns: 30px minmax(0, 1fr) 44px 36px;
    gap: 8px;
    padding: 0 4px;
  }
  .act .heart {
    display: none;
  }
  .hide-m {
    display: none;
  }
  .hd {
    display: none;
  }
  .heart:not(.on) {
    opacity: 1;
  }
  .tr,
  .compact .tr {
    height: 58px;
  }
  .covers .n {
    display: none;
  }
  .covers .row,
  .tl.covers:not(:has(.album)) .row {
    grid-template-columns: minmax(0, 1fr) 44px 36px;
  }
}
</style>
