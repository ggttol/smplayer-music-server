<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import Icon from '../Icon.vue'
import { api, type Invite, type NewAccount, type User, type UserDetail } from '../api'
import { ago, attempt, clientName, clientShort, copy, day, num, session, toast } from '../ui'

const route = useRoute()
const users = ref<User[] | null>(null)
const q = ref('')
const filter = ref(typeof route.query.f === 'string' ? route.query.f : 'all')
const sortKey = ref<'id' | 'name' | 'expires' | 'active'>('id')
const sortDir = ref(1)
const page = ref(0)
const perPage = 50
const picked = ref(new Set<number>())
const expiryDays = ref(0)

async function load() {
  users.value = await api.users()
}
onMounted(async () => {
  await attempt(load)
  api.settings().then((r) => (expiryDays.value = r.settings.expiry_days)).catch(() => {})
})

const soon = (u: User) => !u.expired && u.days_left != null && u.days_left <= 30
const unused = (u: User) => !u.plays && !u.last_active
const tests: Record<string, (u: User) => boolean> = {
  all: () => true,
  expiring: soon,
  expired: (u) => u.expired,
  unused,
  disabled: (u) => u.disabled,
  admin: (u) => u.is_admin,
}
const filters = computed(() =>
  [
    ['all', '全部'],
    ['expiring', '快到期'],
    ['expired', '已到期'],
    ['unused', '没用过'],
    ['disabled', '已停用'],
    ['admin', '管理员'],
  ].map(([key, label]) => ({ key, label, n: (users.value ?? []).filter(tests[key]).length })),
)

const shown = computed(() => {
  const word = q.value.trim().toLowerCase()
  const list = (users.value ?? []).filter((u) => tests[filter.value]?.(u) ?? true).filter((u) => !word || u.username.toLowerCase().includes(word))
  const far = '9999'
  const key = (u: User): string | number =>
    sortKey.value === 'name' ? u.username.toLowerCase() : sortKey.value === 'expires' ? (u.expires ?? far) : sortKey.value === 'active' ? (u.last_active ?? '') : u.id
  return list.sort((a, b) => {
    const x = key(a)
    const y = key(b)
    return (x < y ? -1 : x > y ? 1 : a.id - b.id) * sortDir.value
  })
})
const pages = computed(() => Math.max(1, Math.ceil(shown.value.length / perPage)))
const rows = computed(() => shown.value.slice(page.value * perPage, (page.value + 1) * perPage))
watch([q, filter], () => (page.value = 0))
watch(pages, (n) => (page.value = Math.min(page.value, n - 1)))

function sort(k: typeof sortKey.value) {
  if (sortKey.value === k) sortDir.value = -sortDir.value
  else {
    sortKey.value = k
    sortDir.value = k === 'active' ? -1 : 1
  }
}
const arrow = (k: string) => (sortKey.value === k ? (sortDir.value > 0 ? ' ↑' : ' ↓') : '')

function status(u: User): { text: string; kind: string } {
  if (u.disabled) return { text: '已停用', kind: 'bad' }
  if (u.is_admin) return { text: '管理员', kind: 'dark' }
  if (u.expired) return { text: '已到期', kind: 'bad' }
  if (soon(u)) return { text: '快到期', kind: 'warn' }
  if (unused(u)) return { text: '没用过', kind: '' }
  return { text: '正常', kind: 'ok' }
}
function left(u: { expires: string | null; expired: boolean; days_left: number | null; is_admin: boolean }): string {
  if (!u.expires) return ''
  if (u.expired) return '已过期'
  return u.days_left === 0 ? '今天到期' : `还有 ${u.days_left} 天`
}
const deviceText = (u: User) => (u.devices.length ? u.devices.map(clientShort).join(' · ') : '—')

// --- picking ---
function togglePick(id: number) {
  const s = new Set(picked.value)
  s.has(id) ? s.delete(id) : s.add(id)
  picked.value = s
}
const pageAll = computed(() => rows.value.length > 0 && rows.value.every((u) => picked.value.has(u.id)))
function togglePage() {
  const s = new Set(picked.value)
  for (const u of rows.value) pageAll.value ? s.delete(u.id) : s.add(u.id)
  picked.value = s
}
function pickAllShown() {
  picked.value = new Set(shown.value.map((u) => u.id))
}

const dateDialog = ref(false)
const batchDate = ref('')
async function batch(p: { action: 'disable' | 'enable' | 'expires' | 'extend'; expires?: string; days?: number }, what: string) {
  const ids = [...picked.value]
  if (p.action === 'disable' && !confirm(`停用选中的 ${ids.length} 个账号？\n停用后马上不能登录、不能播放，可以再启用。`)) return
  const ok = await attempt(async () => {
    const r = await api.batch({ ids, ...p })
    const skipped = ids.length - r.changed
    toast(`${what}：改了 ${r.changed} 个` + (skipped ? `，${skipped} 个没动（管理员、永久账号或你自己）` : ''), 5000)
  })
  if (!ok) return
  dateDialog.value = false
  await load()
  if (cur.value) open(cur.value.id)
}

// --- one account ---
const cur = ref<UserDetail | null>(null)
const mode = ref<'never' | 'date'>('never')
const date = ref('')
const self = computed(() => cur.value?.id === session.me?.id)
const dirty = computed(() => !!cur.value && (mode.value === 'never' ? !!cur.value.expires : !!date.value && date.value !== cur.value.expires))

let selection = 0
async function open(id: number) {
  const request = ++selection
  cur.value = null
  await attempt(async () => {
    const d = await api.user(id)
    if (selection !== request) return
    cur.value = d
    mode.value = d.expires ? 'date' : 'never'
    date.value = d.expires ?? ''
  })
}
function addDays(d: Date, n: number) {
  const x = new Date(d)
  x.setDate(x.getDate() + n)
  return `${x.getFullYear()}-${String(x.getMonth() + 1).padStart(2, '0')}-${String(x.getDate()).padStart(2, '0')}`
}
function pickDate() {
  mode.value = 'date'
  if (!date.value) date.value = addDays(new Date(), 365)
}
// +N days from the date in the box (from today when it is empty or already past)
function plus(n: number) {
  mode.value = 'date'
  const base = date.value && new Date(date.value + 'T00:00:00') > new Date() ? new Date(date.value + 'T00:00:00') : new Date()
  date.value = addDays(base, n)
}
async function change(p: Parameters<typeof api.updateUser>[1], done: string) {
  if (!cur.value) return
  const id = cur.value.id
  const request = selection
  if (await attempt(() => api.updateUser(id, p), done)) {
    await load()
    if (selection === request) await open(id)
  }
}
const saveExpiry = () => change({ expires: mode.value === 'never' ? '' : date.value }, mode.value === 'never' ? '已改成永久' : `到期日改成 ${date.value}`)

async function kick(sid: string) {
  if (!cur.value) return
  const id = cur.value.id
  if (await attempt(() => api.kick(id, sid), '已让它下线')) {
    await load()
    if (cur.value?.id === id) open(id)
  }
}
function rename() {
  const name = prompt('新的用户名（2–32 位字母、数字、下划线或中文）', cur.value?.username)
  if (name && name.trim() !== cur.value?.username) change({ username: name.trim() }, '已改名，App 里要用新用户名重新登录')
}
function randomPassword() {
  const chars = 'abcdefghjkmnpqrstuvwxyzACDEFGHJKLMNPQRTUVWXY2346789'
  const buf = new Uint32Array(10)
  crypto.getRandomValues(buf)
  return Array.from(buf, (v) => chars[v % chars.length]).join('')
}
const newPw = ref<{ name: string; pw: string } | null>(null)
async function resetPw() {
  if (!cur.value) return
  const name = cur.value.username
  if (!confirm(`给 ${name} 换一个新密码？\n它在所有设备上都会被退出，要用新密码重新登录。`)) return
  const pw = randomPassword()
  const id = cur.value.id
  if (await attempt(() => api.updateUser(id, { password: pw }))) {
    newPw.value = { name, pw }
    await load()
    if (cur.value?.id === id) open(id)
  }
}
function toggleDisabled() {
  const u = cur.value
  if (!u) return
  if (!u.disabled && !confirm(`停用 ${u.username}？\n停用后马上不能登录、不能播放，可以再启用。`)) return
  change({ disabled: !u.disabled }, u.disabled ? '已启用' : '已停用')
}
function toggleAdmin() {
  const u = cur.value
  if (!u) return
  if (!confirm(u.is_admin ? `取消 ${u.username} 的管理员权限？` : `把 ${u.username} 设为管理员？\n管理员能进这个后台、能管理所有账号，而且不会到期。`)) return
  change({ is_admin: !u.is_admin }, u.is_admin ? '已取消管理员' : '已设为管理员')
}

// --- batch create ---
const createOpen = ref(false)
const prefix = ref('sm')
const count = ref(10)
const creating = ref(false)
const created = ref<NewAccount[]>([])
const lifeText = computed(() => (expiryDays.value ? `新账号有效期 ${expiryDays.value} 天` : '新账号永久有效'))
async function createBatch() {
  creating.value = true
  try {
    created.value = await api.createUsers(prefix.value.trim(), count.value)
    await load()
  } catch (e) {
    toast((e as Error).message, 5000)
  } finally {
    creating.value = false
  }
}
function closeCreate() {
  if (created.value.length && !confirm('密码只显示这一次，关掉就看不到了。已经导出或记下了吗？')) return
  createOpen.value = false
  created.value = []
}
function downloadCSV() {
  const rows = [['用户名', '密码'], ...created.value.map((a) => [a.username, a.password])]
  const a = document.createElement('a')
  a.href = URL.createObjectURL(new Blob(['﻿' + rows.map((r) => r.join(',')).join('\n')], { type: 'text/csv' }))
  a.download = `SMPlayer-账号-${created.value[0].username}-${created.value[created.value.length - 1].username}.csv`
  a.click()
  URL.revokeObjectURL(a.href)
}

// --- invites ---
const inviteOpen = ref(false)
const invites = ref<Invite[]>([])
const inviteDays = ref(7)
const link = (code: string) => `${location.origin}/register?code=${code}`
async function openInvites() {
  inviteOpen.value = true
  await attempt(async () => { invites.value = await api.invites() })
}
async function newInvite() {
  await attempt(async () => {
    const r = await api.createInvite(inviteDays.value)
    invites.value = await api.invites()
    copy(link(r.code), '邀请链接已复制')
  })
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1 class="grow">用户</h1>
      <button class="btn big" @click="openInvites">邀请链接</button>
      <button class="btn big dark" @click="createOpen = true">批量建号</button>
    </div>

    <div class="page-head" style="gap: 10px">
      <label class="field" style="flex: 1 1 220px; max-width: 300px">
        <Icon name="search" :size="16" />
        <input v-model="q" type="search" aria-label="搜用户名" placeholder="搜用户名" />
      </label>
      <button v-for="f in filters" :key="f.key" class="chip" :class="{ on: filter === f.key }" :aria-pressed="filter === f.key" @click="filter = f.key">
        {{ f.label }}<span class="n">{{ num(f.n) }}</span>
      </button>
    </div>

    <div v-if="!users" class="card empty">正在读取…</div>
    <div v-else class="cols">
      <section class="card" style="flex: 3 1 520px" aria-label="用户列表">
        <div v-if="picked.size" class="batch">
          <div class="grow" style="font-weight: 600; padding: 0 4px">
            已选 {{ num(picked.size) }} 个账号
            <button v-if="picked.size < shown.length" class="under" @click="pickAllShown">选中全部 {{ num(shown.length) }} 个</button>
            <button class="under" @click="picked = new Set()">取消选择</button>
          </div>
          <span class="small" style="color: rgba(255, 255, 255, 0.78)">到期时间</span>
          <button class="bb" @click="batch({ action: 'extend', days: 30 }, '延长 1 个月')">延长 1 个月</button>
          <button class="bb" @click="batch({ action: 'extend', days: 365 }, '延长 1 年')">延长 1 年</button>
          <button class="bb" @click="((batchDate = ''), (dateDialog = true))">指定日期</button>
          <button class="bb" @click="batch({ action: 'expires', expires: '' }, '改成永久')">永久</button>
          <button class="bb line" @click="batch({ action: 'disable' }, '停用')">停用</button>
          <button class="bb line" @click="batch({ action: 'enable' }, '启用')">启用</button>
        </div>

        <div class="scroll-x">
          <table style="min-width: 700px">
            <thead>
              <tr>
                <th style="width: 44px"><input type="checkbox" aria-label="选中这一页" :checked="pageAll" @change="togglePage" /></th>
                <th class="sort" @click="sort('name')">用户名{{ arrow('name') }}</th>
                <th>状态</th>
                <th class="sort" @click="sort('expires')">到期时间{{ arrow('expires') }}</th>
                <th>设备</th>
                <th class="sort" @click="sort('active')">最近使用{{ arrow('active') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="u in rows" :key="u.id" class="click" :class="{ on: cur?.id === u.id }" @click="open(u.id)">
                <td @click.stop><input type="checkbox" :aria-label="'选中 ' + u.username" :checked="picked.has(u.id)" @change="togglePick(u.id)" /></td>
                <td style="font-weight: 600">{{ u.username }}</td>
                <td>
                  <span class="tag" :class="status(u).kind">{{ status(u).text }}</span>
                </td>
                <td class="num" style="white-space: nowrap">
                  {{ u.is_admin || !u.expires ? '永久' : u.expires }} <span class="tiny" :class="u.expired ? 'bad' : 'faint'">{{ left(u) }}</span>
                </td>
                <td class="muted" style="white-space: nowrap">{{ deviceText(u) }}</td>
                <td class="muted" style="white-space: nowrap">{{ ago(u.last_active) }}</td>
              </tr>
              <tr v-if="!rows.length">
                <td colspan="6" class="empty">没有符合条件的账号</td>
              </tr>
            </tbody>
          </table>
        </div>

        <div class="row small muted" style="justify-content: space-between">
          <span>共 {{ num(shown.length) }} 个账号 · 第 {{ page + 1 }} / {{ pages }} 页</span>
          <div style="display: flex; gap: 8px">
            <button class="btn" :disabled="page === 0" @click="page--">上一页</button>
            <button class="btn" :disabled="page >= pages - 1" @click="page++">下一页</button>
          </div>
        </div>
      </section>

      <aside v-if="cur" class="card detail" aria-label="账号详情">
        <div class="head">
          <div class="avatar">{{ cur.username.slice(0, 1).toUpperCase() }}</div>
          <div class="grow">
            <div class="clip" style="font-size: 18px; font-weight: 700">{{ cur.username }}</div>
            <div class="small muted">{{ day(cur.created_at) }} 建号{{ cur.invited ? ' · 邀请码注册' : '' }}{{ cur.disabled ? ' · 已停用' : '' }}</div>
          </div>
          <button class="x" aria-label="关闭详情" @click="selection++; cur = null"><Icon name="close" /></button>
        </div>

        <div class="sec">
          <h3>到期时间</h3>
          <div v-if="cur.is_admin" class="small muted">管理员账号不会到期。</div>
          <template v-else>
            <div class="seg" role="radiogroup" aria-label="有效期">
              <button role="radio" :aria-checked="mode === 'never'" :disabled="self" @click="mode = 'never'">永久</button>
              <button role="radio" :aria-checked="mode === 'date'" :disabled="self" @click="pickDate">到指定日期</button>
            </div>
            <template v-if="mode === 'date'">
              <label class="dateline">
                <span class="muted">到期日</span>
                <input v-model="date" type="date" :disabled="self" aria-label="到期日" />
              </label>
              <div style="display: flex; gap: 8px">
                <button class="btn" style="flex: 1 1 0" :disabled="self" @click="plus(30)">+1 个月</button>
                <button class="btn" style="flex: 1 1 0" :disabled="self" @click="plus(90)">+3 个月</button>
                <button class="btn" style="flex: 1 1 0" :disabled="self" @click="plus(365)">+1 年</button>
              </div>
            </template>
            <button v-if="dirty" class="btn dark big" :disabled="mode === 'date' && !date" @click="saveExpiry">保存到期时间</button>
            <div class="small muted">
              <template v-if="cur.expired">已经到期：现在不能登录、不能播放。续期后马上恢复，歌单和收藏都还在。</template>
              <template v-else>到期后不能登录、不能播放，歌单和收藏都保留，续期后马上恢复。</template>
            </div>
          </template>
        </div>

        <div class="sec">
          <h3>登录的设备</h3>
          <div v-if="!cur.sessions.length && !cur.devices.length" class="small muted">还没有在任何地方登录过。</div>
          <div v-for="s in cur.sessions" :key="s.id" class="dev">
            <div class="grow">
              <div class="clip" style="font-weight: 600">网页 · {{ s.name }}</div>
              <div class="tiny faint clip">{{ ago(s.last_seen) }}用过{{ s.ip ? ' · ' + s.ip : '' }}</div>
            </div>
            <button class="btn" @click="kick(s.id)">下线</button>
          </div>
          <div v-for="d in cur.devices" :key="d.client" class="dev">
            <div class="grow">
              <div class="clip" style="font-weight: 600">{{ clientName(d.client) }}</div>
              <div class="tiny faint clip">{{ ago(d.last_seen) }}用过{{ d.ip ? ' · ' + d.ip : '' }}</div>
            </div>
          </div>
          <div v-if="cur.devices.length" class="small muted">App 每次连接都带着密码，没有单独的登录状态：要让 App 下线，点下面的“重置密码”。</div>
        </div>

        <div v-if="cur.recent.length" class="sec">
          <h3>最近听的</h3>
          <div v-for="(p, i) in cur.recent" :key="i" class="small" style="display: flex; gap: 10px">
            <span class="grow clip">{{ p.title }} <span class="muted">— {{ p.artist }}</span></span>
            <span class="faint tiny" style="flex: 0 0 auto">{{ ago(p.played_at) }}</span>
          </div>
        </div>

        <div class="sec">
          <div v-if="self" class="small muted">这是你自己的账号：改名和改密码在播放器的设置里，权限和停用不能自己改。</div>
          <div v-else style="display: flex; flex-wrap: wrap; gap: 8px">
            <button class="btn big" @click="resetPw">重置密码</button>
            <button class="btn big" @click="rename">改名</button>
            <button class="btn big" @click="toggleAdmin">{{ cur.is_admin ? '取消管理员' : '设为管理员' }}</button>
            <button class="btn big" :class="{ danger: !cur.disabled }" @click="toggleDisabled">{{ cur.disabled ? '启用账号' : '停用账号' }}</button>
          </div>
        </div>
      </aside>
    </div>

    <!-- batch: a date for everyone picked -->
    <div v-if="dateDialog" class="veil" @click.self="dateDialog = false">
      <div class="dialog" role="dialog" aria-label="指定到期日">
        <h2>给选中的 {{ num(picked.size) }} 个账号指定到期日</h2>
        <label class="label"><span>到期日（当天还能用）</span><input v-model="batchDate" class="input" type="date" /></label>
        <div class="actions">
          <button class="btn big" @click="dateDialog = false">取消</button>
          <button class="btn big dark" :disabled="!batchDate" @click="batch({ action: 'expires', expires: batchDate }, `到期日改成 ${batchDate}`)">确定</button>
        </div>
      </div>
    </div>

    <!-- a reset password, shown once -->
    <div v-if="newPw" class="veil">
      <div class="dialog" role="dialog" aria-label="新密码">
        <h2>{{ newPw.name }} 的新密码</h2>
        <div class="pw num">{{ newPw.pw }}</div>
        <div class="small muted">只显示这一次。它在所有设备上都已经被退出，要用新密码重新登录。</div>
        <div class="actions">
          <button class="btn big" @click="copy(`用户名：${newPw.name}\n密码：${newPw.pw}`)">复制用户名和密码</button>
          <button class="btn big dark" @click="newPw = null">记下了</button>
        </div>
      </div>
    </div>

    <!-- batch create -->
    <div v-if="createOpen" class="veil" @click.self="closeCreate">
      <div class="dialog" role="dialog" aria-label="批量建号">
        <h2>批量建号</h2>
        <template v-if="!created.length">
          <div class="small muted">用户名是“前缀 + 编号”，编号接着现有的最大号往后排，每个账号一个随机密码。{{ lifeText }}（在“系统”里改）。</div>
          <div style="display: flex; gap: 12px">
            <label class="label grow"><span>前缀</span><input v-model="prefix" class="input" autocapitalize="off" /></label>
            <label class="label" style="width: 120px"><span>个数（1–500）</span><input v-model.number="count" class="input right" type="number" min="1" max="500" /></label>
          </div>
          <div class="actions">
            <button class="btn big" @click="closeCreate">取消</button>
            <button class="btn big dark" :disabled="creating || !prefix.trim() || !(count >= 1 && count <= 500)" @click="createBatch">{{ creating ? '正在建号…' : '建号' }}</button>
          </div>
        </template>
        <template v-else>
          <div class="small muted">建好了 {{ created.length }} 个账号（{{ created[0].username }} – {{ created[created.length - 1].username }}）。密码只显示这一次，请现在导出。</div>
          <div class="list">
            <div v-for="a in created.slice(0, 200)" :key="a.id" class="num">
              <b>{{ a.username }}</b><span>{{ a.password }}</span>
            </div>
            <div v-if="created.length > 200" class="muted small">…其余的在导出的表格里</div>
          </div>
          <div class="actions">
            <button class="btn big" @click="closeCreate">关闭</button>
            <button class="btn big dark" @click="downloadCSV">导出表格</button>
          </div>
        </template>
      </div>
    </div>

    <!-- invites -->
    <div v-if="inviteOpen" class="veil" @click.self="inviteOpen = false">
      <div class="dialog" role="dialog" aria-label="邀请链接" style="max-width: 600px">
        <h2>邀请链接</h2>
        <div class="small muted">一个链接只能注册一个账号。{{ lifeText }}。</div>
        <div style="display: flex; gap: 8px; align-items: flex-end">
          <label class="label" style="width: 150px"
            ><span>链接几天内有效</span>
            <select v-model.number="inviteDays" class="input">
              <option :value="1">1 天</option>
              <option :value="7">7 天</option>
              <option :value="30">30 天</option>
            </select>
          </label>
          <button class="btn big dark" style="height: 44px" @click="newInvite">生成并复制</button>
        </div>
        <div class="list invites">
          <div v-if="!invites.length" class="muted small">还没有邀请链接</div>
          <div v-for="i in invites" :key="i.code">
            <span class="num grow clip">{{ i.code }}</span>
            <span v-if="i.used_by" class="tag ok">{{ i.used_by }} 用了</span>
            <span v-else-if="i.used_at" class="tag">已使用</span>
            <span v-else-if="i.expired" class="tag">已过期</span>
            <button v-else class="btn" @click="copy(link(i.code), '邀请链接已复制')">复制链接</button>
          </div>
        </div>
        <div class="actions"><button class="btn big" @click="inviteOpen = false">关闭</button></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.batch {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 10px 16px;
  border-radius: 13px 13px 0 0;
  background: var(--dark);
  color: #fff;
}
.bb {
  height: 34px;
  padding: 0 14px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.16);
  font-weight: 600;
  white-space: nowrap;
}
.bb:hover {
  background: rgba(255, 255, 255, 0.24);
}
.bb.line {
  background: transparent;
  border: 1px solid rgba(255, 255, 255, 0.4);
}
.under {
  margin-left: 10px;
  min-height: 32px;
  font-weight: 500;
  font-size: 13px;
  text-decoration: underline;
  text-underline-offset: 3px;
  color: rgba(255, 255, 255, 0.85);
}
.bad {
  color: var(--bad);
  font-weight: 600;
}
input[type='checkbox'] {
  width: 18px;
  height: 18px;
  accent-color: var(--accent);
  vertical-align: middle;
}
.detail {
  flex: 1 1 320px;
  max-width: 400px;
  position: sticky;
  top: 20px;
}
.head {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 18px 14px 14px 20px;
}
.avatar {
  flex: 0 0 auto;
  width: 40px;
  height: 40px;
  border-radius: 50%;
  background: var(--grad);
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
  font-weight: 600;
}
.x {
  width: 40px;
  height: 40px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--ink-2);
}
.x:hover {
  background: var(--bg);
}
.sec {
  padding: 14px 20px;
  border-top: 1px solid var(--line);
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.sec h3 {
  font-size: 14px;
}
.dateline {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  height: 44px;
  padding: 0 14px;
  border-radius: 12px;
  border: 1px solid var(--line-2);
}
.dateline input {
  border: 0;
  outline: 0;
  background: transparent;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  text-align: right;
}
.dev {
  display: flex;
  align-items: center;
  gap: 10px;
  min-height: 44px;
}
.pw {
  font-size: 26px;
  font-weight: 700;
  letter-spacing: 2px;
  padding: 14px;
  border-radius: 12px;
  background: var(--bg);
  text-align: center;
  user-select: all;
}
.list {
  max-height: 320px;
  overflow: auto;
  border-radius: 12px;
  background: var(--bg);
  padding: 10px 14px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.list > div {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  min-height: 28px;
}
.list.invites > div {
  min-height: 40px;
}
/* narrow screens: the detail covers the page instead of sitting far below the list */
@media (max-width: 1100px) {
  .detail {
    position: fixed;
    inset: 0;
    z-index: 40;
    max-width: none;
    border-radius: 0;
    border: 0;
    overflow: auto;
  }
}
/* clear the floating tab bar */
@media (max-width: 860px) {
  .detail {
    padding-bottom: calc(78px + env(safe-area-inset-bottom));
  }
}
</style>
