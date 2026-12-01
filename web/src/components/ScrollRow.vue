<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { ChevronLeft, ChevronRight } from 'lucide-vue-next'

// A horizontally scrolling shelf. Phones swipe; with a mouse, arrow buttons
// appear on hover and a fade marks the side that has more.
const el = ref<HTMLElement | null>(null)
const atStart = ref(true)
const atEnd = ref(true)

function update() {
  const e = el.value
  if (!e) return
  atStart.value = e.scrollLeft <= 2
  atEnd.value = e.scrollLeft + e.clientWidth >= e.scrollWidth - 2
}
function go(dir: number) {
  const e = el.value
  if (e) e.scrollBy({ left: dir * Math.max(200, e.clientWidth - 160), behavior: 'smooth' })
}
let ro: ResizeObserver | undefined
onMounted(() => {
  update()
  if (el.value) {
    ro = new ResizeObserver(update)
    ro.observe(el.value)
  }
})
onBeforeUnmount(() => ro?.disconnect())
</script>

<template>
  <div class="shelf" :class="{ 'more-l': !atStart, 'more-r': !atEnd }">
    <div ref="el" class="row-scroll" @scroll.passive="update"><slot /></div>
    <button v-show="!atStart" class="arrow l" title="向左" @click="go(-1)"><ChevronLeft :size="20" /></button>
    <button v-show="!atEnd" class="arrow r" title="向右" @click="go(1)"><ChevronRight :size="20" /></button>
  </div>
</template>

<style scoped>
.shelf {
  position: relative;
}
.row-scroll {
  scroll-snap-type: x proximity;
}
.row-scroll > :deep(*) {
  scroll-snap-align: start;
}
.shelf.more-r .row-scroll {
  mask-image: linear-gradient(to right, #000 calc(100% - 48px), transparent);
}
.shelf.more-l .row-scroll {
  mask-image: linear-gradient(to left, #000 calc(100% - 48px), transparent);
}
.shelf.more-l.more-r .row-scroll {
  mask-image: linear-gradient(to right, transparent, #000 48px, #000 calc(100% - 48px), transparent);
}
.arrow {
  position: absolute;
  top: 40%;
  transform: translateY(-50%);
  width: 38px;
  height: 38px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: var(--bg-elev2);
  border: 1px solid var(--line);
  box-shadow: var(--shadow);
  color: var(--text);
  opacity: 0;
  transition: opacity 0.15s;
  z-index: 2;
}
.arrow.l {
  left: -10px;
}
.arrow.r {
  right: -10px;
}
.shelf:hover .arrow {
  opacity: 1;
}
.arrow:hover {
  background: var(--bg-active);
}
@media (hover: none) {
  .arrow {
    display: none;
  }
}
</style>
