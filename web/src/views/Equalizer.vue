<script setup lang="ts">
import { eq, LABELS, PRESETS, usePreset } from '../stores/eq'

const ios = /iP(hone|ad|od)/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)
function setBand(i: number, v: number) {
  eq.bands[i] = v
  eq.preset = '自定义'
  eq.enabled = true
}
</script>

<template>
  <div class="page narrow">
    <div class="section-head">
      <h1 class="page-title">均衡器</h1>
      <label class="switch" title="开启均衡器"><input v-model="eq.enabled" type="checkbox" /><i /></label>
    </div>
    <p class="muted">和 App 一样的 10 段均衡器和预设。设置只存在这台设备的浏览器里。</p>
    <p v-if="ios" class="faint">iPhone / iPad 的浏览器开了均衡器后，锁屏或切到后台可能会停播；要后台听歌建议用 App。</p>
    <div class="chips">
      <button v-for="p in PRESETS" :key="p.name" class="chip" :class="{ on: eq.enabled && eq.preset === p.name }" @click="usePreset(p)">{{ p.name }}</button>
    </div>
    <section class="card bands" :class="{ off: !eq.enabled }">
      <div class="band">
        <span class="v">{{ eq.preamp > 0 ? '+' : '' }}{{ eq.preamp.toFixed(1) }}</span>
        <input type="range" min="-12" max="12" step="0.5" :value="eq.preamp" @input="(eq.preamp = Number(($event.target as HTMLInputElement).value)), (eq.enabled = true)" />
        <span class="l">前级</span>
      </div>
      <div class="sep" />
      <div v-for="(l, i) in LABELS" :key="l" class="band">
        <span class="v">{{ eq.bands[i] > 0 ? '+' : '' }}{{ eq.bands[i].toFixed(1) }}</span>
        <input type="range" min="-12" max="12" step="0.5" :value="eq.bands[i]" @input="setBand(i, Number(($event.target as HTMLInputElement).value))" />
        <span class="l">{{ l }}</span>
      </div>
    </section>
  </div>
</template>

<style scoped>
.narrow {
  max-width: 820px;
}
.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin: 16px 0;
}
.bands {
  display: flex;
  justify-content: space-between;
  gap: 4px;
  padding: 20px 14px;
  overflow-x: auto;
}
.bands.off {
  opacity: 0.5;
}
.band {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.band input {
  writing-mode: vertical-lr;
  direction: rtl;
  height: 200px;
  width: 24px;
  margin: 0;
  accent-color: var(--accent);
}
@media (max-width: 860px) {
  .bands {
    padding: 16px 6px;
    gap: 0;
  }
  .v {
    font-size: 9px;
  }
  .l {
    font-size: 10px;
  }
  .sep {
    margin: 0 2px;
  }
}
.v {
  font-size: 11px;
  color: var(--text-3);
  font-variant-numeric: tabular-nums;
}
.l {
  font-size: 12px;
  color: var(--text-2);
}
.sep {
  width: 1px;
  background: var(--line);
  margin: 0 4px;
}
</style>
