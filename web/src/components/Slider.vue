<script setup lang="ts">
import { computed, ref } from 'vue'

const props = defineProps<{ value: number; max: number; buffered?: number; thin?: boolean }>()
const emit = defineEmits<{ seek: [number]; input: [number] }>()
const el = ref<HTMLElement>()
const dragging = ref<number | null>(null)

const pct = computed(() => {
  const v = dragging.value ?? props.value
  return props.max > 0 ? Math.max(0, Math.min(100, (v / props.max) * 100)) : 0
})
const bpct = computed(() => (props.max > 0 && props.buffered ? Math.min(100, (props.buffered / props.max) * 100) : 0))

function at(e: PointerEvent) {
  const r = el.value!.getBoundingClientRect()
  return Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)) * props.max
}
function down(e: PointerEvent) {
  if (!props.max) return
  el.value!.setPointerCapture(e.pointerId)
  dragging.value = at(e)
  emit('input', dragging.value)
}
function move(e: PointerEvent) {
  if (dragging.value === null) return
  dragging.value = at(e)
  emit('input', dragging.value)
}
function up(e: PointerEvent) {
  if (dragging.value === null) return
  const v = at(e)
  dragging.value = null
  emit('seek', v)
}
</script>

<template>
  <div ref="el" class="slider" :class="{ thin, drag: dragging !== null }" @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="dragging = null">
    <div class="track">
      <div class="buf" :style="{ width: bpct + '%' }" />
      <div class="fill" :style="{ width: pct + '%' }" />
    </div>
    <div class="knob" :style="{ left: pct + '%' }" />
  </div>
</template>

<style scoped>
.slider {
  position: relative;
  height: 16px;
  display: flex;
  align-items: center;
  cursor: pointer;
  touch-action: none;
}
.track {
  position: relative;
  width: 100%;
  height: 4px;
  border-radius: 4px;
  background: var(--bg-active);
  overflow: hidden;
}
.thin .track {
  height: 3px;
}
.buf {
  position: absolute;
  inset: 0 auto 0 0;
  background: var(--bg-active);
}
.fill {
  position: absolute;
  inset: 0 auto 0 0;
  background: var(--accent);
}
.knob {
  position: absolute;
  width: 12px;
  height: 12px;
  border-radius: 50%;
  background: #fff;
  box-shadow: 0 1px 4px rgba(0, 0, 0, 0.4);
  transform: translateX(-50%) scale(0);
  transition: transform 0.12s;
}
.slider:hover .knob,
.slider.drag .knob {
  transform: translateX(-50%) scale(1);
}
</style>
