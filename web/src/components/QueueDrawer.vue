<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue'
import { X, Trash2, Volume2 } from 'lucide-vue-next'
import { dur } from '../lib/format'
import { player, removeAt, clearQueue, jump } from '../stores/player'
import { openTrackMenu } from '../stores/ui'

const list = ref<HTMLElement>()
onMounted(() =>
  nextTick(() => {
    const el = list.value?.querySelector<HTMLElement>('.on')
    el?.scrollIntoView({ block: 'center' })
  }),
)
function play(i: number) {
  jump(i)
}
</script>

<template>
  <div class="mask" @click="player.showQueue = false" />
  <aside class="drawer">
    <header>
      <div>
        <h3>播放列表</h3>
        <span class="faint">共 {{ player.queue.length }} 首{{ player.radio ? ' · 随心听' : '' }}</span>
      </div>
      <button class="btn small" @click="clearQueue"><Trash2 :size="14" />清空</button>
      <button class="icon-btn" @click="player.showQueue = false"><X :size="18" /></button>
    </header>
    <div ref="list" class="list">
      <div
        v-for="(t, i) in player.queue"
        :key="t.id + '-' + i"
        class="row"
        :class="{ on: i === player.index }"
        @click="play(i)"
        @contextmenu="openTrackMenu($event, [t])"
      >
        <Volume2 v-if="i === player.index" :size="14" class="now" />
        <div class="txt">
          <div class="ellipsis">{{ t.title }}</div>
          <div class="ellipsis faint small">{{ t.artist }}</div>
        </div>
        <span class="faint small">{{ dur(t.duration_ms) }}</span>
        <button class="icon-btn rm" title="移除" @click.stop="removeAt(i)"><X :size="14" /></button>
      </div>
    </div>
  </aside>
</template>

<style scoped>
.mask {
  position: fixed;
  inset: 0;
  z-index: 69;
}
.drawer {
  position: fixed;
  top: 0;
  right: 0;
  bottom: 0;
  width: min(420px, 100vw);
  z-index: 70;
  background: var(--bg-elev);
  border-left: 1px solid var(--line);
  box-shadow: var(--shadow);
  display: flex;
  flex-direction: column;
  color: var(--text);
}
header {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 18px 16px 12px 20px;
  border-bottom: 1px solid var(--line);
}
header div {
  flex: 1;
}
h3 {
  margin: 0;
  font-size: 18px;
}
.list {
  flex: 1;
  overflow-y: auto;
  padding: 6px 8px;
}
.row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 10px;
  border-radius: 8px;
  cursor: pointer;
}
@media (hover: hover) {
  .row:hover {
    background: var(--bg-hover);
  }
  .row:hover .rm {
    opacity: 1;
  }
}
.row:active {
  background: var(--bg-hover);
}
.row.on .txt > div:first-child {
  color: var(--accent);
  font-weight: 600;
}
.now {
  color: var(--accent);
  flex: none;
}
.txt {
  flex: 1;
  min-width: 0;
}
.small {
  font-size: 12px;
}
.rm {
  width: 26px;
  height: 26px;
  opacity: 0;
}
@media (hover: none) {
  .rm {
    opacity: 1;
    width: 44px;
    height: 44px;
  }
}
</style>
