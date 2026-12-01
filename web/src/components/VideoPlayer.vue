<script setup lang="ts">
import { onMounted } from 'vue'
import { X } from 'lucide-vue-next'
import { ui } from '../stores/ui'
import { player, toggle } from '../stores/player'

const v = ui.video!
onMounted(() => {
  if (player.playing) toggle()
})
</script>

<template>
  <div class="overlay" @click.self="ui.video = null">
    <div class="box">
      <header>
        <div class="ellipsis"><b>{{ v.title }}</b> <span class="faint">{{ v.artist }}</span></div>
        <button class="icon-btn" @click="ui.video = null"><X :size="20" /></button>
      </header>
      <video :src="`/api/video/${encodeURIComponent(v.fid)}`" controls autoplay playsinline />
    </div>
  </div>
</template>

<style scoped>
.overlay {
  position: fixed;
  inset: 0;
  z-index: 160;
  background: rgba(0, 0, 0, 0.8);
  display: grid;
  place-items: center;
  padding: 16px;
}
.box {
  width: min(1100px, 100%);
}
header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  color: #fff;
  padding-bottom: 8px;
}
header .icon-btn {
  color: #fff;
}
video {
  width: 100%;
  max-height: 80vh;
  background: #000;
  border-radius: 10px;
}
</style>
