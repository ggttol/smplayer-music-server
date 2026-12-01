<script setup lang="ts">
import { signOut } from '../stores/player'
import { computed, onMounted, ref } from 'vue'
import { CalendarDays, History, BarChart3, ListMusic, Settings, LogOut, ChevronRight, Heart, Wand2, RadioTower, Podcast, Sparkles, SlidersHorizontal } from 'lucide-vue-next'
import { api } from '../lib/api'
import { session } from '../stores/session'

defineOptions({ name: 'Me' })
const st = ref<{ plays: number; ms: number } | null>(null)
onMounted(async () => {
  try {
    const s = await api.stats(30)
    st.value = { plays: s.plays, ms: s.ms_played }
  } catch {
    /* stats are decoration here */
  }
})
const initial = computed(() => (session.me?.display_name || session.me?.username || '?').slice(0, 1).toUpperCase())

async function logout() {
  if (!confirm('退出登录？')) return
  await signOut()
}
</script>

<template>
  <div class="page me">
    <div class="who">
      <div class="avatar">{{ initial }}</div>
      <div>
        <div class="name">{{ session.me?.display_name || session.me?.username }}</div>
        <div v-if="st" class="faint">近 30 天听了 {{ st.plays }} 首 · {{ Math.round(st.ms / 60000) }} 分钟</div>
      </div>
    </div>

    <div v-if="session.me?.expires" class="list">
      <div class="li" style="height: auto; padding-top: 12px; padding-bottom: 12px">
        <CalendarDays :size="19" /><span>账号有效期到 {{ session.me.expires }}<small class="faint" style="display: block">还有 {{ session.me.days_left }} 天，到期前请联系管理员续期</small></span>
      </div>
    </div>

    <div class="list">
      <RouterLink to="/likes" class="li"><Heart :size="19" /><span>我喜欢</span><ChevronRight :size="16" class="go" /></RouterLink>
      <RouterLink to="/history" class="li"><History :size="19" /><span>最近播放</span><ChevronRight :size="16" class="go" /></RouterLink>
      <RouterLink to="/playlists" class="li"><ListMusic :size="19" /><span>我的歌单</span><ChevronRight :size="16" class="go" /></RouterLink>
      <RouterLink to="/stats" class="li"><BarChart3 :size="19" /><span>听歌统计</span><ChevronRight :size="16" class="go" /></RouterLink>
    </div>
    <div class="group">更多</div>
    <div class="list">
      <RouterLink to="/smart" class="li"><Wand2 :size="19" /><span>智能歌单</span><ChevronRight :size="16" class="go" /></RouterLink>
      <RouterLink to="/radios" class="li"><RadioTower :size="19" /><span>网络电台</span><ChevronRight :size="16" class="go" /></RouterLink>
      <RouterLink to="/podcasts" class="li"><Podcast :size="19" /><span>播客</span><ChevronRight :size="16" class="go" /></RouterLink>
      <RouterLink to="/review" class="li"><Sparkles :size="19" /><span>年度回顾</span><ChevronRight :size="16" class="go" /></RouterLink>
      <RouterLink to="/equalizer" class="li"><SlidersHorizontal :size="19" /><span>均衡器</span><ChevronRight :size="16" class="go" /></RouterLink>
    </div>
    <div class="list">
      <RouterLink to="/settings" class="li"><Settings :size="19" /><span>设置</span><ChevronRight :size="16" class="go" /></RouterLink>
      <button class="li danger" @click="logout"><LogOut :size="19" /><span>退出登录</span></button>
    </div>
  </div>
</template>

<style scoped>
.me {
  max-width: 640px;
}
.who {
  display: flex;
  align-items: center;
  gap: 14px;
  margin: 6px 0 20px;
}
.avatar {
  width: 56px;
  height: 56px;
  border-radius: 50%;
  background: var(--grad);
  color: #fff;
  font-size: 22px;
  font-weight: 800;
  display: grid;
  place-items: center;
}
.name {
  font-size: 20px;
  font-weight: 700;
}
.who .faint {
  font-size: 13px;
  margin-top: 2px;
}
.group {
  margin: 18px 4px 8px;
  font-size: 13px;
  color: var(--text-3);
}
.list {
  background: var(--bg-elev);
  border: 1px solid var(--line);
  border-radius: 14px;
  margin-bottom: 12px;
  overflow: hidden;
}
.li {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  height: 52px;
  padding: 0 16px;
  font-size: 15px;
  text-align: left;
}
.li + .li {
  border-top: 1px solid var(--line);
}
.li svg:first-child {
  color: var(--text-2);
}
.li:active {
  background: var(--bg-hover);
}
.go {
  margin-left: auto;
  color: var(--text-3);
}
.danger,
.danger svg:first-child {
  color: var(--accent) !important;
}
</style>
