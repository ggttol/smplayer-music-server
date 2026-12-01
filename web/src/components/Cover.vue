<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Music2 } from 'lucide-vue-next'
import { gradient } from '../lib/format'

const props = defineProps<{ src?: string; seed?: string; round?: boolean; label?: string }>()
const failed = ref(false)
const loaded = ref(false)
watch(
  () => props.src,
  () => {
    failed.value = false
    loaded.value = false
  },
)
const bg = computed(() => gradient(props.seed || '?'))
const letter = computed(() => (props.label ?? props.seed ?? '').trim().slice(0, 1))
</script>

<template>
  <div class="cover" :class="{ round }" :style="{ background: bg }">
    <img v-if="src && !failed" :src="src" alt="" loading="lazy" decoding="async" :class="{ show: loaded }" @load="loaded = true" @error="failed = true" />
    <div v-if="!src || failed || !loaded" class="ph">
      <span v-if="letter && round" class="letter">{{ letter }}</span>
      <Music2 v-else :size="28" />
    </div>
    <slot />
  </div>
</template>

<style scoped>
.cover {
  position: relative;
  aspect-ratio: 1;
  border-radius: 10px;
  overflow: hidden;
  flex: none;
}
.cover.round {
  border-radius: 50%;
}
img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  opacity: 0;
  transition: opacity 0.25s;
}
img.show {
  opacity: 1;
}
.ph {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  color: rgba(255, 255, 255, 0.55);
}
.letter {
  font-size: 2.2em;
  font-weight: 700;
  color: rgba(255, 255, 255, 0.85);
}
</style>
