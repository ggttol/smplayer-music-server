<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { Film, Play } from 'lucide-vue-next'
import { api, videoCoverURL, type Video } from '../lib/api'
import { bytes } from '../lib/format'
import { ui } from '../stores/ui'

const list = ref<Video[]>([])
const noThumb = reactive<Record<string, boolean>>({})
const loading = ref(false)
const done = ref(false)
async function load() {
  loading.value = true
  const rs = await api.videos(undefined, list.value.length, 120)
  list.value.push(...rs)
  done.value = rs.length < 120
  loading.value = false
}
onMounted(load)
</script>

<template>
  <div class="page">
    <h1 class="page-title">MV</h1>
    <div class="mvs">
      <button v-for="v in list" :key="v.fid" class="mv" @click="ui.video = { fid: v.fid, title: v.title, artist: v.artist }">
        <div class="mvc"><img v-if="!noThumb[v.fid]" class="thumb" :src="videoCoverURL(v.fid)" loading="lazy" alt="" @error="noThumb[v.fid] = true" /><Film v-else :size="30" /><span class="pl"><Play :size="22" fill="currentColor" /></span><span class="ext">{{ v.ext.toUpperCase() }} · {{ bytes(v.size) }}</span></div>
        <div class="ellipsis t">{{ v.title }}</div>
        <div class="ellipsis faint s">{{ v.artist }}</div>
      </button>
    </div>
    <div v-if="loading" class="spinner" />
    <div v-else-if="!done" class="more"><button class="btn" @click="load">加载更多</button></div>
  </div>
</template>

<style scoped>
.mvs {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(230px, 1fr));
  gap: 20px 16px;
}
.mv {
  text-align: left;
  min-width: 0;
}
.mvc {
  overflow: hidden;
  position: relative;
  aspect-ratio: 16/9;
  border-radius: 10px;
  background: linear-gradient(135deg, var(--bg-elev2), var(--bg-elev));
  border: 1px solid var(--line);
  display: grid;
  place-items: center;
  color: var(--text-3);
  margin-bottom: 8px;
}
.mv:hover .mvc {
  color: var(--accent);
}
.thumb {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.ext {
  z-index: 1;
  color: #fff;
  background: rgba(0, 0, 0, 0.55);
  backdrop-filter: blur(4px);
  padding: 1px 7px;
  border-radius: 999px;
  position: absolute;
  right: 8px;
  bottom: 8px;
  font-size: 10px;
  line-height: 16px;
}
.pl {
  position: absolute;
  z-index: 1;
  width: 48px;
  height: 48px;
  border-radius: 50%;
  background: rgba(0, 0, 0, 0.45);
  backdrop-filter: blur(6px);
  color: #fff;
  display: grid;
  place-items: center;
  padding-left: 3px;
  opacity: 0;
  transform: scale(0.9);
  transition: all 0.15s;
}
@media (hover: hover) {
  .mv:hover .pl {
    opacity: 1;
    transform: none;
  }
  .mv:hover .thumb {
    transform: scale(1.04);
  }
}
.thumb {
  transition: transform 0.3s;
}
.t {
  font-weight: 600;
}
.s {
  font-size: 12px;
}
.more {
  text-align: center;
  margin-top: 24px;
}
@media (max-width: 860px) {
  .mvs {
    grid-template-columns: 1fr 1fr;
    gap: 16px 10px;
  }
}
</style>
