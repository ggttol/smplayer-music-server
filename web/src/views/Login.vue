<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, ApiError } from '../lib/api'
import { session, applyTheme } from '../stores/session'

const route = useRoute()
const router = useRouter()
const register = computed(() => !!route.meta.register)
const setupNeeded = ref(session.server.setup_needed)
const setupCode = ref('')
const username = ref('')
const password = ref('')
const confirmPassword = ref('')
const code = ref(typeof route.query.code === 'string' ? route.query.code : '')
const err = ref(session.message)
const busy = ref(false)
// 管理后台打开“谁都能注册”时，不带邀请码也能注册
const open = ref(false)
const sourceUrl = ref(session.server.source_url)

function refreshMode() {
  return api
    .authMode()
    .then((m) => {
      open.value = m.open_signup
      if (typeof m.setup_needed === 'boolean') {
        setupNeeded.value = m.setup_needed
        session.server.setup_needed = m.setup_needed
      }
      if (m.library_mode) session.server.library_mode = m.library_mode
      if (typeof m.online_metadata === 'boolean') session.server.online_metadata = m.online_metadata
      if (m.source_url) {
        session.server.source_url = m.source_url
        sourceUrl.value = m.source_url
      }
    })
    .catch(() => {})
}

onMounted(() => refreshMode())
const needCode = computed(() => register.value && (!open.value || !!code.value))

async function submit() {
  err.value = ''
  if (setupNeeded.value) {
    if (!setupCode.value.trim()) {
      err.value = '请输入设置码'
      return
    }
    if (password.value.length < 8) {
      err.value = '密码至少 8 位'
      return
    }
    if (password.value !== confirmPassword.value) {
      err.value = '两次输入的密码不一致'
      return
    }
  }
  busy.value = true
  try {
    if (setupNeeded.value) {
      session.me = await api.setup(setupCode.value.trim(), username.value.trim(), password.value)
      session.server.setup_needed = false
      setupNeeded.value = false
    } else {
      session.me = register.value ? await api.register(code.value.trim(), username.value, password.value) : await api.login(username.value, password.value)
    }
    session.message = ''
    applyTheme()
    const next = typeof route.query.next === 'string' && route.query.next.startsWith('/') ? route.query.next : '/'
    router.replace(next)
  } catch (e) {
    err.value = (e as Error).message
    if (setupNeeded.value && e instanceof ApiError && e.status === 409) {
      refreshMode()
    }
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="login">
    <div class="glow" />
    <form class="box" @submit.prevent="submit">
      <img src="/icon-192.png" class="logo" alt="" />
      <h1>SMPlayer</h1>
      <template v-if="setupNeeded">
        <p class="muted">首次设置 · 创建管理员账号</p>
        <div class="setup-tip">设置码见容器日志或 <code>data/setup-code.txt</code></div>
        <input
          v-model="setupCode"
          class="field code-field"
          placeholder="设置码"
          autocomplete="off"
          autocapitalize="characters"
          spellcheck="false"
          required
        />
        <input v-model="username" class="field" placeholder="管理员用户名（2–32 位）" autocomplete="username" required />
        <input v-model="password" class="field" type="password" placeholder="密码（至少 8 位）" autocomplete="new-password" required />
        <input v-model="confirmPassword" class="field" type="password" placeholder="确认密码" autocomplete="new-password" required />
        <div v-if="err" class="err" role="alert">{{ err }}</div>
        <button class="btn primary big" :disabled="busy">{{ busy ? '正在设置…' : '完成设置并登录' }}</button>
      </template>
      <template v-else>
        <p class="muted">{{ register ? (needCode ? '使用邀请码注册' : '注册账号') : '私人无损音乐库' }}</p>
        <input v-if="needCode" v-model="code" class="field" placeholder="邀请码" autocomplete="off" required />
        <input v-model="username" class="field" placeholder="用户名" autocomplete="username" required />
        <input v-model="password" class="field" type="password" :placeholder="register ? '密码（至少 8 位）' : '密码'" :autocomplete="register ? 'new-password' : 'current-password'" required />
        <div v-if="err" class="err" role="alert">{{ err }}</div>
        <button class="btn primary big" :disabled="busy">{{ register ? '注册并登录' : '登录' }}</button>
        <RouterLink v-if="!register" to="/register" class="alt muted">{{ open ? '没有账号？注册' : '有邀请码？注册账号' }}</RouterLink>
        <RouterLink v-else to="/login" class="alt muted">已有账号，去登录</RouterLink>
      </template>
      <a :href="sourceUrl" target="_blank" rel="noopener noreferrer" class="src faint">源代码 (AGPL-3.0)</a>
    </form>
  </div>
</template>

<style scoped>
.login {
  min-height: 100vh;
  min-height: 100dvh;
  display: grid;
  place-items: center;
  padding: 20px;
  position: relative;
  overflow: hidden;
}
.glow {
  position: absolute;
  width: 900px;
  height: 900px;
  border-radius: 50%;
  background: radial-gradient(circle, rgba(255, 77, 94, 0.22), transparent 60%);
  top: -300px;
  right: -300px;
}
.box {
  position: relative;
  width: min(360px, 100%);
  display: flex;
  flex-direction: column;
  gap: 12px;
  text-align: center;
}
.logo {
  width: 72px;
  margin: 0 auto;
}
h1 {
  margin: 4px 0 0;
  font-size: 30px;
  color: var(--text);
}
p {
  margin: 0 0 10px;
}
.setup-tip {
  padding: 9px 12px;
  border-radius: 10px;
  background: var(--accent-soft);
  color: var(--text);
  font-size: 13px;
  line-height: 1.5;
  text-align: center;
}
.setup-tip code {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  color: var(--text);
  padding: 1px 5px;
  border-radius: 5px;
  background: var(--bg-elev2);
  word-break: break-all;
}
.code-field {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  letter-spacing: 0.06em;
}
.big {
  height: 44px;
  justify-content: center;
  font-size: 15px;
}
.err {
  color: var(--accent);
  font-size: 13px;
}
.alt {
  font-size: 13px;
}
.src {
  margin-top: 6px;
  font-size: 12px;
}
.src:hover {
  text-decoration: underline;
  text-underline-offset: 3px;
}
</style>
