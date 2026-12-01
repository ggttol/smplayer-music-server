<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, type Backups, type Settings, type Status } from '../api'
import { attempt, bytes, num, stamp, toast } from '../ui'

const saved = ref<Settings | null>(null)
const form = ref<Settings | null>(null)
const fixed = ref<[string, string][]>([])
const libraryMode = ref<'local' | 'cd2'>('local')
const onlineMetadata = ref(false)
const backups = ref<Backups | null>(null)
const st = ref<Status | null>(null)
const saving = ref(false)
const backing = ref(false)

async function load() {
  const r = await api.settings()
  saved.value = r.settings
  form.value = { ...r.settings }
  fixed.value = r.fixed
  libraryMode.value = r.library_mode ?? 'local'
  onlineMetadata.value = !!r.online_metadata
}
onMounted(() => {
  attempt(load)
  attempt(async () => { backups.value = await api.backups() })
  attempt(async () => { st.value = await api.status() })
})

const changes = computed(() => {
  if (!saved.value || !form.value) return 0
  const a = saved.value as unknown as Record<string, unknown>
  const b = form.value as unknown as Record<string, unknown>
  return Object.keys(a).filter((k) => a[k] !== b[k]).length
})
async function save() {
  if (!form.value) return
  saving.value = true
  try {
    const r = await api.saveSettings(form.value)
    saved.value = r.settings
    form.value = { ...r.settings }
    toast('已保存，马上生效')
    api.status().then((s) => (st.value = s)).catch(() => {})
  } catch (e) {
    toast((e as Error).message, 5000)
  } finally {
    saving.value = false
  }
}
function revert() {
  if (saved.value) form.value = { ...saved.value }
}

async function backupNow() {
  backing.value = true
  try {
    backups.value = await api.backupNow()
    toast('备份好了')
  } catch (e) {
    toast((e as Error).message, 5000)
  } finally {
    backing.value = false
  }
}
async function clearCache() {
  if (!confirm('清空转码缓存？\n不影响曲库和任何人的数据，只是转过格式的歌下次要重新转，头一次播放会慢一点。')) return
  await attempt(async () => {
    const r = await api.clearCache()
    toast(`清掉了 ${num(r.files)} 个文件，腾出 ${bytes(r.freed)}`, 5000)
    st.value = await api.status()
  })
}
const used = computed(() => (st.value ? Math.min(100, Math.round((st.value.cache_bytes / Math.max(1, st.value.cache_max)) * 100)) : 0))
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>系统</h1>
      <div class="muted">改完点保存立即生效，不用重启服务</div>
    </div>

    <div class="cols">
      <section v-if="form" class="card" style="flex: 3 1 520px" aria-label="设置">
        <h2 class="group">听歌与扫描</h2>
        <div class="row opt" style="border-top: 0">
          <div class="txt">
            <b>有人听歌时，后台扫描先停</b>
            <div class="small muted">开着听歌不卡；关掉扫描更快，但磁盘或带宽较忙时听歌可能会受影响</div>
          </div>
          <button class="switch" role="switch" :aria-checked="form.scan_yield" aria-label="有人听歌时后台扫描先停" @click="form.scan_yield = !form.scan_yield"><i /></button>
        </div>
        <div class="row opt">
          <label class="txt" for="workers">
            <b>同时扫描几首</b>
            <div class="small muted">{{ libraryMode === 'local' ? '1 – 9，控制后台同时解析的音频文件数' : '1 – 9。115 每个账号大约只给 10 个下载连接' }}</div>
          </label>
          <input id="workers" v-model.number="form.scan_workers" class="input right" type="number" min="1" max="9" style="width: 120px" />
        </div>
        <div v-if="libraryMode === 'cd2'" class="row opt">
          <label class="txt" for="interval">
            <b>后台访问 115 的间隔</b>
            <div class="small muted">所有后台任务共用，最小 0.5 秒；调太小有被风控的风险</div>
          </label>
          <div class="unit">
            <input id="interval" v-model.number="form.cd2_interval" class="input right" type="number" min="0.5" max="30" step="0.1" style="width: 84px" /><span>秒</span>
          </div>
        </div>

        <h2 class="group line">注册与账号</h2>
        <div class="row opt" style="border-top: 0">
          <div class="txt">
            <b>只能用邀请码注册</b>
            <div class="small muted">关掉就是谁都能注册（同一个地址 15 分钟最多 3 个）</div>
          </div>
          <button class="switch" role="switch" :aria-checked="!form.open_signup" aria-label="只能用邀请码注册" @click="form.open_signup = !form.open_signup"><i /></button>
        </div>
        <div class="row opt">
          <label class="txt" for="life">
            <b>新账号默认有效期</b>
            <div class="small muted">邀请注册和批量建号都按这个算，之后可以单独改</div>
          </label>
          <select id="life" v-model.number="form.expiry_days" class="input" style="width: 120px">
            <option :value="0">永久</option>
            <option :value="30">1 个月</option>
            <option :value="90">3 个月</option>
            <option :value="180">半年</option>
            <option :value="365">1 年</option>
            <option :value="730">2 年</option>
            <option v-if="![0, 30, 90, 180, 365, 730].includes(form.expiry_days)" :value="form.expiry_days">{{ form.expiry_days }} 天</option>
          </select>
        </div>

        <h2 class="group line">缓存与在线元数据</h2>
        <div class="row opt" style="border-top: 0">
          <label class="txt" for="cache">
            <b>转码缓存上限</b>
            <div class="small muted">APE、整轨分轨等转好的歌放在这里，满了自动删最久没听的</div>
          </label>
          <div class="unit"><input id="cache" v-model.number="form.cache_max_gb" class="input right" type="number" min="1" max="4000" style="width: 84px" /><span>GB</span></div>
        </div>
        <div class="row opt">
          <div class="txt">
            <b>在线元数据（歌词 / 封面 / 艺人图 / 公开歌单）</b>
            <div class="small muted">
              {{ onlineMetadata ? '已开启：允许主动向第三方查询元数据；如需关闭请在 config.json 将 online_metadata 设为 false 后重启' : '已关闭：仅使用本地标签、同目录封面与 .lrc 歌词，不主动访问第三方元数据服务；如需开启请在 config.json 将 online_metadata 设为 true 后重启' }}
            </div>
          </div>
          <span class="tag" :class="onlineMetadata ? 'ok' : ''">{{ onlineMetadata ? '已开启' : '已关闭' }}</span>
        </div>
        <div class="row opt">
          <label class="txt" for="proxy">
            <b>网络代理</b>
            <div class="small muted">用于播客或海外元数据服务，留空就是直连</div>
          </label>
          <input id="proxy" v-model.trim="form.lyrics_proxy" class="input" placeholder="不用代理" autocapitalize="off" spellcheck="false" style="flex: 0 1 260px; font-weight: 500" />
        </div>

        <div class="fixed">
          <div class="small" style="font-weight: 600">只能在配置文件里改</div>
          <div class="grid small">
            <div v-for="[k, v] in fixed" :key="k">
              <span class="faint">{{ k }}</span> <code>{{ v || '—' }}</code>
            </div>
          </div>
          <div class="tiny faint" style="margin-top: 10px">
            开源协议：AGPL-3.0-only ·
            <a :href="st?.source_url || 'https://github.com/ggttol/smplayer-music-server'" target="_blank" rel="noopener noreferrer" style="text-decoration: underline">查看源代码</a>
          </div>
        </div>

        <div class="row save">
          <span class="grow small muted">{{ changes ? `有 ${changes} 项改动还没保存` : '没有改动' }}</span>
          <button class="btn big" :disabled="!changes || saving" @click="revert">还原</button>
          <button class="btn big dark" :disabled="!changes || saving" @click="save">{{ saving ? '正在保存…' : '保存' }}</button>
        </div>
      </section>
      <div v-else class="card empty" style="flex: 3 1 520px">正在读取…</div>

      <div style="flex: 2 1 340px; min-width: 0; display: flex; flex-direction: column; gap: 20px">
        <section class="card" aria-label="备份">
          <div class="card-head" style="align-items: center">
            <div>
              <h2>备份</h2>
              <div class="small muted">每天 04:17 自动备份，留 {{ backups?.keep ?? 14 }} 份</div>
            </div>
            <button class="btn big dark" :disabled="backing" @click="backupNow">{{ backing ? '正在备份…' : '现在备份' }}</button>
          </div>
          <div v-if="backups && !backups.items.length" class="row muted">还没有备份</div>
          <div class="blist">
            <div v-for="b in backups?.items ?? []" :key="b.name" class="row" style="flex-wrap: nowrap">
              <div class="grow">
                <div class="num" style="font-weight: 600">{{ stamp(b.at) }}</div>
                <div class="tiny faint num">{{ bytes(b.size) }}</div>
              </div>
              <a class="btn" :href="`/api/admin/backups/${b.name}`" :download="b.name">下载</a>
            </div>
          </div>
          <div class="row small muted">{{ libraryMode === 'local' ? '备份里有全部账号、歌单、收藏和播放记录，不含本地音乐目录里的音频文件。' : '备份里有全部账号、歌单、收藏和播放记录，不含音乐文件（它们在 115 网盘）。' }}</div>
        </section>

        <section class="card" aria-label="转码缓存">
          <div class="card-head"><h2>转码缓存</h2></div>
          <div v-if="st" style="padding: 0 20px 14px; display: flex; flex-direction: column; gap: 10px">
            <div style="display: flex; align-items: baseline; gap: 8px; flex-wrap: wrap">
              <span class="num" style="font-size: 26px; font-weight: 700">{{ bytes(st.cache_bytes) }}</span>
              <span class="muted">/ 上限 {{ bytes(st.cache_max) }} · {{ num(st.cache_files) }} 个文件</span>
            </div>
            <div class="bar" style="height: 8px"><i :style="{ width: used + '%' }" /></div>
          </div>
          <div class="row">
            <button class="btn big danger" @click="clearCache">清空缓存</button>
            <span class="small muted grow">不影响曲库，清完头一次播放会慢一点</span>
          </div>
        </section>
      </div>
    </div>
  </div>
</template>

<style scoped>
.group {
  font-size: 16px;
  font-weight: 700;
  padding: 18px 20px 4px;
}
.group.line {
  border-top: 1px solid var(--line);
}
.opt .txt {
  flex: 1 1 280px;
  min-width: 0;
}
.unit {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--ink-2);
}
.unit span {
  width: 28px;
}
.fixed {
  padding: 14px 20px;
  border-top: 1px solid var(--line);
  background: var(--side);
}
.fixed .grid {
  margin-top: 8px;
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 8px 20px;
}
code {
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
  color: var(--ink);
  overflow-wrap: anywhere;
}
.save {
  border-radius: 0 0 14px 14px;
}
.blist {
  max-height: 330px;
  overflow: auto;
}
.blist .row:first-child {
  border-top: 1px solid var(--line);
}
</style>
