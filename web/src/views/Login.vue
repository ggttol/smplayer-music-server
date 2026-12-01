<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../lib/api'
import { session, applyTheme } from '../stores/session'

const route = useRoute()
const router = useRouter()
const register = computed(() => !!route.meta.register)
const username = ref('')
const password = ref('')
const code = ref(typeof route.query.code === 'string' ? route.query.code : '')
const err = ref(session.message)
const busy = ref(false)
// 管理后台打开“谁都能注册”时，不带邀请码也能注册
const open = ref(false)
const sourceUrl = ref(session.server.source_url)
onMounted(() =>
  api
    .authMode()
    .then((m) => {
      open.value = m.open_signup
      if (m.library_mode) session.server.library_mode = m.library_mode
      if (typeof m.online_metadata === 'boolean') session.server.online_metadata = m.online_metadata
      if (m.source_url) {
        session.server.source_url = m.source_url
        sourceUrl.value = m.source_url
      }
    })
    .catch(() => {}),
)
const needCode = computed(() => register.value && (!open.value || !!code.value))

async function submit() {
  err.value = ''
  busy.value = true
  try {
    session.me = register.value ? await api.register(code.value.trim(), username.value, password.value) : await api.login(username.value, password.value)
    session.message = ''
    applyTheme()
    const next = typeof route.query.next === 'string' && route.query.next.startsWith('/') ? route.query.next : '/'
    router.replace(next)
  } catch (e) {
    err.value = (e as Error).message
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
      <p class="muted">{{ register ? (needCode ? '使用邀请码注册' : '注册账号') : '私人无损音乐库' }}</p>
      <input v-if="needCode" v-model="code" class="field" placeholder="邀请码" autocomplete="off" required />
      <input v-model="username" class="field" placeholder="用户名" autocomplete="username" required />
      <input v-model="password" class="field" type="password" :placeholder="register ? '密码（至少 8 位）' : '密码'" :autocomplete="register ? 'new-password' : 'current-password'" required />
      <div v-if="err" class="err">{{ err }}</div>
      <button class="btn primary big" :disabled="busy">{{ register ? '注册并登录' : '登录' }}</button>
      <RouterLink v-if="!register" to="/register" class="alt muted">{{ open ? '没有账号？注册' : '有邀请码？注册账号' }}</RouterLink>
      <RouterLink v-else to="/login" class="alt muted">已有账号，去登录</RouterLink>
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
