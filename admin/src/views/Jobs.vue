<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import Icon from '../Icon.vue'
import { api, type Failure, type Job } from '../api'
import { attempt, num, stamp } from '../ui'

const route = useRoute()
const jobs = ref<Job[] | null>(null)
const libraryMode = ref<'local' | 'cd2'>('local')
const open = ref<string>(typeof route.query.open === 'string' ? route.query.open : '')
const failures = ref<Failure[]>([])
let timer: number | undefined

const error = ref('')
let loading = false
let alive = true
async function load() {
  if (loading) return
  loading = true
  clearTimeout(timer) // called by hand between ticks: keep one chain
  try {
    const s = await api.status()
    jobs.value = s.jobs
    libraryMode.value = s.library_mode ?? 'local'
    error.value = ''
    if (open.value) await readFailures(open.value)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loading = false
    if (alive) timer = window.setTimeout(load, 5000)
  }
}
onMounted(load)
onBeforeUnmount(() => {
  alive = false
  clearTimeout(timer)
})

async function expand(name: string) {
  open.value = open.value === name ? '' : name
  failures.value = []
  if (open.value) await attempt(() => readFailures(name))
}
async function readFailures(name: string) {
  const result = await api.failures(name)
  if (open.value === name) failures.value = result
}
function state(j: Job): { text: string; kind: string } {
  if (j.paused) return { text: '已暂停', kind: '' }
  if (j.last_error && j.pending > 0) return { text: '出错重试中', kind: 'warn' }
  if (j.running) return { text: '运行中', kind: 'ok' }
  if (j.pending > 0) return { text: '等待中', kind: '' }
  return { text: '没有待办', kind: '' }
}
const pct = (j: Job) => (j.done + j.pending ? Math.max(1, Math.round((j.done / (j.done + j.pending)) * 100)) : 100)

async function act(j: Job, action: 'pause' | 'resume' | 'kick') {
  await attempt(() => api.job(j.name, action), action === 'kick' ? '已经叫它马上再试一次' : undefined)
  load()
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>任务</h1>
      <div class="muted">{{ libraryMode === 'local' ? '服务器在后台自动处理音频信息、封面、歌词等任务，不影响听歌' : '服务器在后台自己做的事。访问 115 的任务排着队一个个来，听歌不受影响' }}</div>
    </div>

    <div v-if="!jobs" class="card empty">{{ error ? `读不到服务器的状态：${error}（会自动重试）` : '正在读取…' }}</div>
    <section v-else class="card">
      <div v-if="error" class="note">刷新失败，当前显示上次读取的数据。{{ error }}</div>
      <div v-for="j in jobs" :key="j.name" class="row job">
        <div class="line">
          <button class="name" :aria-expanded="open === j.name" @click="expand(j.name)">
            <Icon :name="open === j.name ? 'up' : 'down'" :size="16" />
            <b>{{ j.title }}</b>
          </button>
          <span class="tag" :class="state(j).kind">{{ state(j).text }}</span>
          <span class="grow small muted">待处理 {{ num(j.pending) }} · 本次完成 {{ num(j.done) }} · 失败 {{ num(j.failed) }}</span>
          <button v-if="j.pending > 0 && !j.paused" class="btn" @click="act(j, 'kick')">马上再试</button>
          <button class="btn" @click="act(j, j.paused ? 'resume' : 'pause')">{{ j.paused ? '继续' : '暂停' }}</button>
        </div>
        <div v-if="j.pending > 0" class="bar"><i :style="{ width: pct(j) + '%' }" /></div>
        <div v-if="j.last_item" class="small muted clip">刚处理：{{ j.last_item }}<template v-if="j.updated"> · {{ stamp(j.updated) }}</template></div>
        <div v-if="j.last_error" class="note">{{ j.last_error }}</div>

        <div v-if="open === j.name" class="fails">
          <div class="small" style="font-weight: 600">失败记录 <span class="faint" style="font-weight: 500">服务器这次启动以来最近 100 条</span></div>
          <div v-if="!failures.length" class="small muted" style="padding: 8px 0">没有失败记录</div>
          <div v-else class="scroll-x">
            <table>
              <thead>
                <tr>
                  <th style="width: 150px">时间</th>
                  <th>哪一项</th>
                  <th>原因</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(f, i) in failures" :key="i">
                  <td class="num muted small" style="white-space: nowrap">{{ stamp(f.at) }}</td>
                  <td class="small item">{{ f.item || '—' }}</td>
                  <td class="small item">{{ f.error }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <RouterLink v-if="j.name === 'lyrics'" to="/lyrics?f=none" class="small more">没找到歌词的歌在“歌词”页里看</RouterLink>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.job {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 8px;
}
.line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 10px;
}
.name {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: 36px;
  font-size: 15px;
}
.fails {
  margin-top: 4px;
  padding: 12px 14px;
  border-radius: 12px;
  background: var(--side);
  border: 1px solid var(--line);
}
.fails table {
  min-width: 560px;
}
.fails th:first-child,
.fails td:first-child {
  padding-left: 0;
}
.fails td {
  height: auto;
  padding-top: 8px;
  padding-bottom: 8px;
  vertical-align: top;
}
.item {
  overflow-wrap: anywhere;
}
.more {
  display: inline-block;
  margin-top: 8px;
  text-decoration: underline;
  text-underline-offset: 3px;
}
</style>
