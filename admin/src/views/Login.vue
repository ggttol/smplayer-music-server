<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, ApiError } from '../api'
import { session } from '../ui'

const router = useRouter()
const setupNeeded = ref(session.setupNeeded)
const setupCode = ref('')
const username = ref('')
const password = ref('')
const confirmPassword = ref('')
const error = ref('')
const busy = ref(false)
const sourceUrl = ref('https://github.com/ggttol/smplayer-music-server')
// signed in to the player with an account that is not an administrator
const notAdmin = ref(!!session.me && !session.me.is_admin)

function refreshMode() {
  return api
    .authMode()
    .then((m) => {
      if (m.source_url) sourceUrl.value = m.source_url
      if (typeof m.setup_needed === 'boolean') {
        setupNeeded.value = m.setup_needed
        session.setupNeeded = m.setup_needed
      }
    })
    .catch(() => {})
}

onMounted(() => refreshMode())

async function submit() {
  error.value = ''
  if (setupNeeded.value) {
    if (!setupCode.value.trim()) {
      error.value = '请输入设置码'
      return
    }
    if (password.value.length < 8) {
      error.value = '密码至少 8 位'
      return
    }
    if (password.value !== confirmPassword.value) {
      error.value = '两次输入的密码不一致'
      return
    }
  }
  busy.value = true
  try {
    if (setupNeeded.value) {
      const me = await api.setup(setupCode.value.trim(), username.value.trim(), password.value)
      session.me = me
      session.setupNeeded = false
      setupNeeded.value = false
      router.replace({ name: 'overview' })
      return
    }
    const me = await api.login(username.value.trim(), password.value)
    session.me = me
    if (!me.is_admin) {
      notAdmin.value = true
      error.value = '这个账号不是管理员'
      return
    }
    router.replace({ name: 'overview' })
  } catch (e) {
    error.value = (e as Error).message
    if (setupNeeded.value && e instanceof ApiError && e.status === 409) {
      refreshMode()
    }
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="wrap">
    <form class="box" @submit.prevent="submit">
      <div class="brand">
        <img class="logo" src="/icon-192.png" alt="" />
        <div>
          <h1>SMPlayer 管理后台</h1>
          <div class="muted small">{{ setupNeeded ? '首次设置 · 创建管理员账号' : '用管理员账号登录' }}</div>
        </div>
      </div>
      <template v-if="setupNeeded">
        <div class="setup-tip">设置码见容器日志或 <code>data/setup-code.txt</code></div>
        <label class="label">
          <span>设置码</span>
          <input
            v-model="setupCode"
            class="input code-input"
            autocomplete="off"
            autocapitalize="characters"
            spellcheck="false"
            required
          />
        </label>
        <label class="label">
          <span>管理员用户名</span>
          <input v-model="username" class="input" placeholder="2–32 位字母、数字、下划线或中文" autocomplete="username" autocapitalize="off" required />
        </label>
        <label class="label">
          <span>密码</span>
          <input v-model="password" class="input" type="password" placeholder="至少 8 位" autocomplete="new-password" required />
        </label>
        <label class="label">
          <span>确认密码</span>
          <input v-model="confirmPassword" class="input" type="password" autocomplete="new-password" required />
        </label>
        <div v-if="error" class="err" role="alert">{{ error }}</div>
        <button class="btn dark big block" :disabled="busy">{{ busy ? '正在设置…' : '完成设置并进入后台' }}</button>
        <a href="/" class="back small muted">前往播放器首页</a>
      </template>
      <template v-else>
        <label class="label"><span>用户名</span><input v-model="username" class="input" autocomplete="username" autocapitalize="off" required /></label>
        <label class="label"><span>密码</span><input v-model="password" class="input" type="password" autocomplete="current-password" required /></label>
        <div v-if="error" class="err" role="alert">{{ error }}</div>
        <button class="btn dark big block" :disabled="busy">{{ busy ? '正在登录…' : '登录' }}</button>
        <a href="/" class="back small muted">{{ notAdmin ? '回到播放器' : '不是管理员？去播放器' }}</a>
      </template>
      <a :href="sourceUrl" target="_blank" rel="noopener noreferrer" class="src tiny muted">源代码 (AGPL-3.0)</a>
    </form>
  </div>
</template>

<style scoped>
.wrap {
  min-height: 100vh;
  min-height: 100dvh;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
  background: var(--side);
}
.box {
  width: 100%;
  max-width: 380px;
  padding: 28px;
  border-radius: 20px;
  background: var(--card);
  border: 1px solid var(--line);
  box-shadow: var(--shadow);
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.brand {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 4px;
}
.logo {
  width: 40px;
  height: 40px;
}
h1 {
  font-size: 18px;
}
.setup-tip {
  padding: 9px 12px;
  border-radius: 10px;
  background: var(--accent-soft);
  color: var(--ink);
  font-size: 13px;
  line-height: 1.5;
  text-align: center;
}
.setup-tip code {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  color: var(--ink);
  padding: 1px 5px;
  border-radius: 5px;
  background: var(--card);
  word-break: break-all;
}
.input::placeholder {
  font-weight: 400;
  color: var(--ink-3);
}
.code-input {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  letter-spacing: 0.06em;
}
.err {
  color: var(--bad);
  background: var(--bad-bg);
  padding: 8px 12px;
  border-radius: 10px;
  font-size: 13px;
}
.back {
  align-self: center;
  padding: 6px;
  text-decoration: underline;
  text-underline-offset: 3px;
}
.src {
  align-self: center;
  margin-top: -8px;
}
.src:hover {
  text-decoration: underline;
  text-underline-offset: 3px;
}
@media (max-width: 420px) {
  .box {
    padding: 20px;
  }
}
</style>
