<script setup lang="ts">
import { signOut as logout } from '../stores/player'
import { computed, ref } from 'vue'
import { Copy, LogOut } from 'lucide-vue-next'
import { api, type Quality } from '../lib/api'
import { session, saveSettings } from '../stores/session'
import { reloadCurrent } from '../stores/player'
import { toast } from '../stores/ui'
import { eq } from '../stores/eq'

const s = computed(() => session.me?.settings ?? {})
const qualities: { k: Quality; n: string; d: string }[] = [
  { k: 'orig', n: '原始', d: '不转码，WAV 等整轨文件流量很大' },
  { k: 'lossless', n: '无损', d: 'FLAC，WAV 自动压缩为 FLAC（推荐）' },
  { k: 'high', n: '高品', d: 'MP3 320k，适合移动网络' },
  { k: 'low', n: '省流', d: 'MP3 128k' },
]
async function setQ(q: Quality) {
  await saveSettings({ quality: q })
  reloadCurrent()
  toast('音质已切换')
}

const server = location.origin
function copy(t: string) {
  if (!navigator.clipboard) {
    prompt('请复制服务器地址', t)
    return
  }
  navigator.clipboard.writeText(t).then(() => toast('已复制')).catch(() => prompt('请复制服务器地址', t))
}

const oldPw = ref('')
const newPw = ref('')
async function changePw() {
  try {
    await api.changePassword(oldPw.value, newPw.value)
    oldPw.value = newPw.value = ''
    toast('密码已修改')
  } catch (e) {
    toast((e as Error).message)
  }
}
const newName = ref('')
const namePw = ref('')
async function changeName() {
  try {
    const name = newName.value.trim()
    await api.changeUsername(name, namePw.value)
    if (session.me) {
      if (!session.me.display_name || session.me.display_name === session.me.username) session.me.display_name = name
      session.me.username = name
    }
    newName.value = namePw.value = ''
    toast('用户名已修改，App 里要用新用户名重新登录')
  } catch (e) {
    toast((e as Error).message)
  }
}
</script>

<template>
  <div class="page narrow">
    <h1 class="page-title">设置</h1>

    <section class="card">
      <h3>播放音质</h3>
      <div class="opts">
        <button v-for="q in qualities" :key="q.k" class="opt" :class="{ on: (s.quality ?? 'lossless') === q.k }" @click="setQ(q.k)">
          <b>{{ q.n }}</b><span class="faint">{{ q.d }}</span>
        </button>
      </div>
      <p class="faint note">APE、DSD、DTS 和 CUE 整轨会在服务器上实时转码，第一次播放可能要等 1–2 秒，之后走缓存。</p>
      <div class="line">
        <span>音量均衡<br /><small class="faint">偏响的歌自动调小，听起来一样响。听过、收藏过的歌会在后台测量响度；iPhone 浏览器不支持</small></span>
        <label class="switch"><input type="checkbox" :checked="s.normalize !== false" @change="saveSettings({ normalize: ($event.target as HTMLInputElement).checked })" /><i /></label>
      </div>
    </section>

    <section class="card">
      <h3>均衡器</h3>
      <div class="line">
        <span>10 段均衡器和预设（只在这台设备上生效）<br /><small class="faint">{{ eq.enabled ? '已开启：' + eq.preset : '未开启' }}</small></span>
        <RouterLink to="/equalizer" class="btn">调节</RouterLink>
      </div>
    </section>

    <section class="card">
      <h3>外观与歌词</h3>
      <div class="line">
        <span>主题</span>
        <div class="chips">
          <button class="chip" :class="{ on: (s.theme ?? 'dark') === 'dark' }" @click="saveSettings({ theme: 'dark' })">深色</button>
          <button class="chip" :class="{ on: s.theme === 'light' }" @click="saveSettings({ theme: 'light' })">浅色</button>
          <button class="chip" :class="{ on: s.theme === 'auto' }" @click="saveSettings({ theme: 'auto' })">跟随系统</button>
        </div>
      </div>
      <div class="line">
        <span>
          没有本地歌词时在线搜索<br />
          <small v-if="session.server.online_metadata" class="faint">服务器已开启在线元数据：LRCLIB、网易云音乐、QQ 音乐、酷狗</small>
          <small v-else class="faint">服务器已关闭在线元数据，当前仅使用本地 .lrc 与内嵌歌词</small>
        </span>
        <label class="switch">
          <input
            type="checkbox"
            :checked="session.server.online_metadata && s.online_lyrics !== false"
            :disabled="!session.server.online_metadata"
            @change="saveSettings({ online_lyrics: ($event.target as HTMLInputElement).checked })"
          />
          <i />
        </label>
      </div>
    </section>

    <section class="card">
      <h3>在其他 App 中收听（Subsonic）</h3>
      <p class="muted">Amplayer、JTplayer、Feishin、Symfonium、音流等支持 Subsonic 的 App 都可以直接连接曲库。用户名和密码就是网页的登录账号。</p>
      <div class="kv"><span>服务器</span><code>{{ server }}</code><button class="icon-btn" @click="copy(server)"><Copy :size="15" /></button></div>
      <div class="kv"><span>用户名</span><code>{{ session.me?.username }}</code></div>
    </section>

    <section class="card">
      <h3>修改登录密码</h3>
      <form class="pw" @submit.prevent="changePw">
        <input v-model="oldPw" class="field" type="password" placeholder="原密码" autocomplete="current-password" />
        <input v-model="newPw" class="field" type="password" placeholder="新密码（至少 8 位）" autocomplete="new-password" />
        <button class="btn primary" :disabled="!oldPw || newPw.length < 8">修改</button>
      </form>
    </section>

    <section class="card">
      <h3>修改用户名</h3>
      <p class="muted">现在是 <code>{{ session.me?.username }}</code>。改完后网页不用重新登录；手机、电脑上的 App 要用新用户名重新登录。</p>
      <form class="pw" @submit.prevent="changeName">
        <input v-model="newName" class="field" placeholder="新用户名" title="2–32 位字母、数字、下划线或中文" maxlength="32" autocomplete="username" />
        <input v-model="namePw" class="field" type="password" placeholder="当前密码" autocomplete="current-password" />
        <button class="btn primary" :disabled="!newName.trim() || newName.trim() === session.me?.username || !namePw">修改</button>
      </form>
    </section>

    <section class="card m-only">
      <button class="btn" @click="logout"><LogOut :size="16" />退出登录</button>
    </section>

    <p class="about-src faint">
      SMPlayer 服务器基于 AGPL-3.0-only 开源 ·
      <a :href="session.server.source_url" target="_blank" rel="noopener noreferrer">源代码</a>
    </p>
  </div>
</template>

<style scoped>
.narrow {
  max-width: 820px;
}
.card {
  margin-bottom: 16px;
}
h3 {
  margin: 0 0 12px;
  font-size: 16px;
}
.opts {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 10px;
}
.opt {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 12px;
  border-radius: 12px;
  border: 1px solid var(--line);
  text-align: left;
}
.opt span {
  font-size: 12px;
}
.opt.on {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.opt.on b {
  color: var(--accent);
}
.note {
  font-size: 12px;
  margin: 12px 0 0;
}
.line {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 10px 0;
  border-top: 1px solid var(--line);
}
.line:first-of-type {
  border-top: 0;
}
.chips {
  display: flex;
  gap: 6px;
}
.kv {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 0;
}
.kv > span:first-child {
  width: 70px;
  color: var(--text-2);
  flex: none;
}
code {
  background: var(--bg-elev2);
  padding: 4px 10px;
  border-radius: 6px;
  font-size: 13px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}
.kv .btn {
  margin-left: auto;
}
.pw {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}
.pw .field {
  flex: 1 1 200px;
}
.m-only {
  display: none;
}
.about-src {
  margin: 4px 2px 12px;
  font-size: 12px;
  text-align: center;
}
.about-src a {
  text-decoration: underline;
  text-underline-offset: 3px;
}
@media (max-width: 860px) {
  .opts {
    grid-template-columns: 1fr 1fr;
  }
  .pw {
    flex-direction: column;
  }
  .pw .btn {
    justify-content: center;
    height: 40px;
  }
  .kv {
    gap: 6px;
  }
  .kv > span:first-child {
    width: 62px;
  }
  .kv .icon-btn {
    width: 30px;
    flex: none;
  }
  .kv .btn {
    flex: none;
  }
  .m-only {
    display: block;
  }
}
</style>
