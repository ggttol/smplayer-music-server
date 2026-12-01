<script setup lang="ts">
import { reactive } from 'vue'
import { X } from 'lucide-vue-next'
import type { SmartRule } from '../lib/api'
import { ORDERS, SOURCES } from '../lib/smart'

const props = defineProps<{ rule: SmartRule }>()
const emit = defineEmits<{ save: [SmartRule]; close: [] }>()
const r = reactive<SmartRule>(JSON.parse(JSON.stringify(props.rule)))
const years = reactive({ on: r.fromYear !== undefined && r.toYear !== undefined, from: r.fromYear ?? 1990, to: r.toYear ?? 1999 })

function save() {
  const out: SmartRule = { ...r, name: r.name.trim() || '智能歌单' }
  if (years.on) {
    out.fromYear = Math.min(years.from, years.to)
    out.toYear = Math.max(years.from, years.to)
  } else {
    delete out.fromYear
    delete out.toYear
  }
  if (out.hiResOnly) out.losslessOnly = false
  emit('save', out)
}
</script>

<template>
  <div class="mask" @click="emit('close')" />
  <form class="dlg card" @submit.prevent="save">
    <div class="hd">
      <h3>智能歌单</h3>
      <button type="button" class="icon-btn" @click="emit('close')"><X :size="18" /></button>
    </div>
    <label class="row"><span>名称</span><input v-model="r.name" class="field" maxlength="40" /></label>
    <label class="row">
      <span>从哪里挑</span>
      <select v-model="r.source" class="field"><option v-for="s in SOURCES" :key="s.k" :value="s.k">{{ s.n }}</option></select>
    </label>
    <div class="row">
      <span>年代</span>
      <div class="inline">
        <label class="switch"><input v-model="years.on" type="checkbox" /><i /></label>
        <template v-if="years.on">
          <input v-model.number="years.from" class="field yr" type="number" min="1900" max="2100" />–
          <input v-model.number="years.to" class="field yr" type="number" min="1900" max="2100" />
        </template>
        <span v-else class="faint">不限</span>
      </div>
    </div>
    <label class="row">
      <span>评分</span>
      <select v-model.number="r.minRating" class="field">
        <option :value="0">不限</option>
        <option v-for="n in 5" :key="n" :value="n">{{ n }} 星以上</option>
      </select>
    </label>
    <label class="row">
      <span>最近听过的不要</span>
      <select v-model.number="r.skipPlayedDays" class="field">
        <option :value="0">不限</option>
        <option v-for="d in [7, 14, 30, 60, 90, 180, 365]" :key="d" :value="d">{{ d }} 天内听过的</option>
      </select>
    </label>
    <div class="row">
      <span>音质</span>
      <div class="inline">
        <button type="button" class="chip" :class="{ on: !r.losslessOnly && !r.hiResOnly }" @click="(r.losslessOnly = false), (r.hiResOnly = false)">不限</button>
        <button type="button" class="chip" :class="{ on: r.losslessOnly && !r.hiResOnly }" @click="(r.losslessOnly = true), (r.hiResOnly = false)">无损</button>
        <button type="button" class="chip" :class="{ on: r.hiResOnly }" @click="(r.hiResOnly = true), (r.losslessOnly = false)">Hi-Res</button>
      </div>
    </div>
    <label class="row">
      <span>排序</span>
      <select v-model="r.order" class="field"><option v-for="o in ORDERS" :key="o.k" :value="o.k">{{ o.n }}</option></select>
    </label>
    <label class="row">
      <span>最多</span>
      <select v-model.number="r.limit" class="field"><option v-for="n in [25, 50, 100, 200, 500]" :key="n" :value="n">{{ n }} 首</option></select>
    </label>
    <div class="ft">
      <button type="button" class="btn" @click="emit('close')">取消</button>
      <button class="btn primary">保存</button>
    </div>
  </form>
</template>

<style scoped>
.mask {
  position: fixed;
  inset: 0;
  z-index: 300;
  background: rgba(0, 0, 0, 0.5);
}
.dlg {
  position: fixed;
  z-index: 301;
  left: 50%;
  top: 50%;
  transform: translate(-50%, -50%);
  width: min(460px, calc(100vw - 32px));
  max-height: calc(100vh - 40px);
  overflow-y: auto;
  background: var(--bg-elev);
}
.hd {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 10px;
}
h3 {
  margin: 0;
}
.row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-height: 46px;
  border-bottom: 1px solid var(--line);
}
.row > span {
  flex: none;
  color: var(--text-2);
}
.row .field {
  max-width: 230px;
}
.inline {
  display: flex;
  align-items: center;
  gap: 6px;
}
.yr {
  width: 84px;
}
.ft {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 16px;
}
</style>
