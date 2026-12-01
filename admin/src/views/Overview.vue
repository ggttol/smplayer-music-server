<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { api, ApiError, type Job, type Live, type Status } from '../api'
import { ago, attempt, bytes, clientShort, day, num, stamp, toast } from '../ui'

const st = ref<Status | null>(null)
const live = ref<Live[]>([])
const importing = ref(false)
const scanning = ref(false)
const isLocal = computed(() => (st.value?.library_mode ?? 'local') === 'local')
let timer: number | undefined

const error = ref('')
let loading = false
let alive = true
// one request at a time: the next one waits until this one is back
async function load() {
  if (loading) return
  loading = true
  clearTimeout(timer) // called by hand between ticks: keep one chain
  try {
    st.value = await api.status()
    error.value = ''
    live.value = await api.live()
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

interface Todo {
  tag: string
  kind: 'warn' | 'bad' | ''
  title: string
  sub: string
  action: string
  to: string
}
// What needs a look, most urgent first. Everything here is computed from the
// status: nothing shows unless it is true right now.
const todo = computed<Todo[]>(() => {
  const s = st.value
  if (!s) return []
  const out: Todo[] = []
  if (s.library_mode === 'cd2') {
    if (!s.cd2_ready) out.push({ tag: '网盘', kind: 'bad', title: '115 网盘没连上', sub: 'CloudDrive2 还没准备好，歌放不出来，后台任务也不跑', action: '看系统', to: '/system' })
  } else if (!s.storage_ready) {
    out.push({ tag: '曲库', kind: 'bad', title: '本地音乐目录不可用', sub: '请检查 music_dirs 配置和目录读取权限', action: '看系统', to: '/system' })
  }
  if (s.users.expired) out.push({ tag: '账号', kind: 'bad', title: `${num(s.users.expired)} 个账号已到期`, sub: '到期的账号不能登录、不能播放，续期后马上恢复', action: '去续期', to: '/users?f=expired' })
  if (s.users.expiring) out.push({ tag: '账号', kind: 'warn', title: `${num(s.users.expiring)} 个账号 30 天内到期`, sub: '可以批量延长', action: '去续期', to: '/users?f=expiring' })
  for (const j of s.jobs) {
    if (j.last_error && j.pending > 0 && !j.paused)
      out.push({ tag: '任务', kind: 'warn', title: `「${j.title}」任务出错了，正在自动重试`, sub: `还有 ${num(j.pending)} 项待处理 · ${j.last_error}`, action: '看失败记录', to: `/jobs?open=${j.name}` })
    else if (j.paused && j.pending > 0) out.push({ tag: '任务', kind: '', title: `「${j.title}」任务暂停着`, sub: `还有 ${num(j.pending)} 项待处理`, action: '去继续', to: `/jobs?open=${j.name}` })
  }
  const cue = s.counts.cue_unsplit ?? 0
  const cueJob = s.jobs.find((j) => j.name === 'cue')
  if (cue > 0 && cueJob && !cueJob.running && !cueJob.pending)
    out.push({ tag: '曲库', kind: '', title: `${num(cue)} 张整轨专辑没能分轨`, sub: `CUE 文件读不出来或对不上音频，这几张只能整张播放`, action: '看任务', to: '/jobs?open=cue' })
  return out
})

const busyJobs = computed(() => (st.value?.jobs ?? []).filter((j) => j.pending > 0 || j.running || j.paused || j.last_error || j.done > 0))
const idleJobs = computed(() => (st.value?.jobs ?? []).filter((j) => !busyJobs.value.includes(j)))

function state(j: Job): { text: string; kind: string } {
  if (j.paused) return { text: '已暂停', kind: '' }
  if (j.last_error && j.pending > 0) return { text: '出错重试中', kind: 'warn' }
  if (j.running) return { text: '运行中', kind: 'ok' }
  if (j.pending > 0) return { text: '等待中', kind: '' }
  return { text: '已完成', kind: '' }
}
const pct = (j: Job) => (j.done + j.pending ? Math.max(1, Math.round((j.done / (j.done + j.pending)) * 100)) : 100)

async function toggle(j: Job) {
  await attempt(() => api.job(j.name, j.paused ? 'resume' : 'pause'))
  load()
}
async function reimport() {
  if (!confirm('从外部目录库重新导入曲库？\n用户的收藏、歌单、播放记录都不受影响。')) return
  importing.value = true
  try {
    const r = await api.importCatalog()
    toast(r.result, 6000)
    load()
  } catch (e) {
    toast((e as Error).message, 6000)
  } finally {
    importing.value = false
  }
}
async function rescan(allowRemovals = false) {
  scanning.value = true
  try {
    const r = await api.scanLibrary(allowRemovals)
    toast(r.result, 6000)
    load()
  } catch (e) {
    if (!allowRemovals && e instanceof ApiError && e.status === 409 && e.needConfirm) {
      if (confirm(`${e.message}\n\n确认确实删除了这些文件并继续扫描？`)) {
        await rescan(true)
      }
      return
    }
    toast((e as Error).message, 6000)
  } finally {
    scanning.value = false
  }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1 class="grow">概览</h1>
      <template v-if="st">
        <span v-if="isLocal" class="pill"><i :class="st.storage_ready ? 'dot ok' : 'dot bad'" />{{ st.storage_ready ? '本地曲库已就绪' : '本地曲库不可用' }}</span>
        <span v-else class="pill"><i :class="st.cd2_ready ? 'dot ok' : 'dot bad'" />{{ st.cd2_ready ? '115 网盘已连接' : '115 网盘未连接' }}</span>
        <span class="pill muted">在线元数据：{{ st.online_metadata ? '已开启' : '已关闭' }}</span>
        <span class="pill muted">版本 {{ st.version }}</span>
      </template>
    </div>

    <div v-if="st && error" class="note">刷新失败，当前显示上次读取的数据。{{ error }}</div>
    <template v-if="st">
      <section class="card" aria-label="需要处理">
        <div class="card-head">
          <h2>需要处理 <span v-if="todo.length" class="muted small" style="font-weight: 500; margin-left: 6px">{{ todo.length }} 件</span></h2>
        </div>
        <div v-if="!todo.length" class="row muted">现在没有需要处理的事</div>
        <div v-for="t in todo" :key="t.title" class="row">
          <span class="tag" :class="t.kind">{{ t.tag }}</span>
          <div class="grow" style="flex-basis: 320px">
            <div style="font-weight: 600">{{ t.title }}</div>
            <div class="small muted" style="overflow-wrap: anywhere">{{ t.sub }}</div>
          </div>
          <RouterLink :to="t.to" class="btn">{{ t.action }}</RouterLink>
        </div>
      </section>

      <div class="tiles">
        <div class="card tile">
          <div class="small muted">曲目</div>
          <div class="big num">{{ num(st.counts.tracks) }}</div>
          <div class="tiny faint clip">音频文件 {{ num(st.counts.audio) }} 个，已扫描 {{ num(st.counts.scanned) }}</div>
        </div>
        <div class="card tile">
          <div class="small muted">专辑</div>
          <div class="big num">{{ num(st.counts.albums) }}</div>
          <div class="tiny faint clip">MV {{ num(st.counts.videos) }} 个</div>
        </div>
        <div class="card tile">
          <div class="small muted">歌手</div>
          <div class="big num">{{ num(st.counts.artists) }}</div>
          <div class="tiny faint clip">整轨分轨 {{ num(st.counts.cues) }} / {{ num(st.counts.cue_files) }}</div>
        </div>
        <RouterLink to="/users" class="card tile">
          <div class="small muted">账号</div>
          <div class="big num">{{ num(st.users.total) }}</div>
          <div class="tiny faint clip">
            <template v-if="st.next_expiry.date">最近到期 {{ st.next_expiry.date }} · {{ num(st.next_expiry.count) }} 个</template>
            <template v-else>管理员 {{ st.users.admins }} · 已停用 {{ st.users.disabled }}</template>
          </div>
        </RouterLink>
        <RouterLink to="/system" class="card tile">
          <div class="small muted">转码缓存</div>
          <div class="big num">{{ bytes(st.cache_bytes) }}</div>
          <div class="tiny faint clip">{{ num(st.cache_files) }} 个文件 · 上限 {{ bytes(st.cache_max) }}</div>
        </RouterLink>
      </div>

      <div class="cols">
        <section class="card" style="flex: 3 1 520px" aria-label="后台任务">
          <div class="card-head">
            <h2>后台任务</h2>
            <RouterLink to="/jobs" class="small muted link">全部任务与失败记录</RouterLink>
          </div>
          <div v-if="!busyJobs.length" class="row muted">所有任务都没有待办</div>
          <div v-for="j in busyJobs" :key="j.name" class="row job">
            <div class="line">
              <b>{{ j.title }}</b>
              <span class="tag" :class="state(j).kind">{{ state(j).text }}</span>
              <span class="grow small muted">待处理 {{ num(j.pending) }} · 本次完成 {{ num(j.done) }} · 失败 {{ num(j.failed) }}</span>
              <button class="btn" @click="toggle(j)">{{ j.paused ? '继续' : '暂停' }}</button>
            </div>
            <div v-if="j.pending > 0" class="bar"><i :style="{ width: pct(j) + '%' }" /></div>
            <div v-if="j.last_item" class="small muted clip">刚处理：{{ j.last_item }}</div>
            <div v-if="j.last_error" class="note">{{ j.last_error }}</div>
          </div>
          <div v-if="idleJobs.length" class="row small muted">另外 {{ idleJobs.length }} 项没有待办：{{ idleJobs.map((j) => j.title).join('、') }}</div>
        </section>

        <section class="card" style="flex: 2 1 320px" aria-label="正在听">
          <div class="card-head">
            <h2>正在听</h2>
            <RouterLink to="/users" class="small muted link">全部账号</RouterLink>
          </div>
          <div v-if="!live.length" class="row muted">最近半小时没有人听歌</div>
          <div v-for="l in live" :key="l.user_id + l.client" class="row" style="flex-wrap: nowrap">
            <div class="avatar">{{ l.username.slice(0, 1).toUpperCase() }}</div>
            <div class="grow">
              <div class="clip" style="font-weight: 600">{{ l.username }} · {{ clientShort(l.client) }}</div>
              <div class="small muted clip">{{ l.title }} — {{ l.artist }}</div>
            </div>
            <div class="tiny" :class="l.playing ? 'playing' : 'faint'">{{ l.playing ? '播放中' : ago(l.at) }}</div>
          </div>
          <div v-if="st.can_scan" class="row" style="display: block">
            <div class="small muted">
              <template v-if="st.scan_at">最近扫描于 {{ stamp(st.scan_at) }}</template>
              <template v-else>尚未完成本地曲库扫描</template>
            </div>
            <div v-if="st.scan_msg" class="tiny faint" style="margin-top: 4px; overflow-wrap: anywhere">{{ st.scan_msg }}</div>
            <button class="btn" style="margin-top: 10px" :disabled="scanning || st.scanning" @click="rescan()">{{ scanning || st.scanning ? '正在扫描…' : '重新扫描曲库' }}</button>
          </div>
          <div v-else-if="st.can_import" class="row" style="display: block">
            <div class="small muted">目录库生成于 {{ day(st.catalog_time) }} · 导入于 {{ stamp(st.imported_at) }}</div>
            <button class="btn" style="margin-top: 10px" :disabled="importing" @click="reimport">{{ importing ? '正在导入…' : '重新导入曲库' }}</button>
          </div>
        </section>
      </div>
    </template>
    <div v-else class="card empty">{{ error ? `读不到服务器的状态：${error}（会自动重试）` : '正在读取…' }}</div>
  </div>
</template>

<style scoped>
.pill {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 32px;
  padding: 0 12px;
  border-radius: 16px;
  background: var(--soft);
  border: 1px solid var(--line);
  font-size: 13px;
}
.dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}
.dot.ok {
  background: var(--ok-dot);
}
.dot.bad {
  background: var(--accent);
}
.tiles {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
  gap: 14px;
}
.tile {
  padding: 16px 18px;
  display: block;
}
a.tile:hover {
  border-color: var(--line-2);
}
.big {
  font-size: 26px;
  font-weight: 700;
  white-space: nowrap;
}
.link:hover {
  color: var(--ink);
  text-decoration: underline;
  text-underline-offset: 3px;
}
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
.avatar {
  flex: 0 0 auto;
  width: 36px;
  height: 36px;
  border-radius: 50%;
  background: var(--grad);
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
  font-weight: 600;
}
.playing {
  color: var(--ok);
  font-weight: 700;
}
</style>
