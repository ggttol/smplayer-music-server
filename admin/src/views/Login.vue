<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'
import { session } from '../ui'

const router = useRouter()
const username = ref('')
const password = ref('')
const error = ref('')
const busy = ref(false)
const sourceUrl = ref('https://github.com/ggttol/smplayer-music-server')
// signed in to the player with an account that is not an administrator
const notAdmin = ref(!!session.me && !session.me.is_admin)
onMounted(() => {
  api.authMode().then((m) => {
    if (m.source_url) sourceUrl.value = m.source_url
  }).catch(() => {})
})

async function submit() {
  busy.value = true
  error.value = ''
  try {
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
          <div class="muted small">用管理员账号登录</div>
        </div>
      </div>
      <label class="label"><span>用户名</span><input v-model="username" class="input" autocomplete="username" autocapitalize="off" required /></label>
      <label class="label"><span>密码</span><input v-model="password" class="input" type="password" autocomplete="current-password" required /></label>
      <div v-if="error" class="err" role="alert">{{ error }}</div>
      <button class="btn dark big block" :disabled="busy">{{ busy ? '正在登录…' : '登录' }}</button>
      <a href="/" class="back small muted">{{ notAdmin ? '回到播放器' : '不是管理员？去播放器' }}</a>
      <a :href="sourceUrl" target="_blank" rel="noopener noreferrer" class="src tiny muted">源代码 (AGPL-3.0)</a>
    </form>
  </div>
</template>

<style scoped>
.wrap {
  min-height: 100vh;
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
</style>
