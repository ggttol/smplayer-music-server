<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Plus, Pencil, Trash2, Play } from 'lucide-vue-next'
import { api, type SmartRule } from '../lib/api'
import { iconOf, loadSmart, newRule, saveSmart, smart, summary } from '../lib/smart'
import { playList } from '../stores/player'
import { toast } from '../stores/ui'
import SmartEditor from '../components/SmartEditor.vue'

const router = useRouter()
const editing = ref<SmartRule | null>(null)
const busy = ref('')
onMounted(() => loadSmart(true).catch(() => toast('读取智能歌单失败')))

async function onSave(r: SmartRule) {
  const all = (smart.rules ?? []).slice()
  const i = all.findIndex((x) => x.id === r.id)
  if (i >= 0) all[i] = r
  else all.push(r)
  editing.value = null
  await saveSmart(all)
  toast('已保存，手机和 Mac 上也能看到')
}
async function remove(r: SmartRule) {
  if (!confirm(`删除智能歌单「${r.name}」？`)) return
  await saveSmart((smart.rules ?? []).filter((x) => x.id !== r.id))
}
async function play(r: SmartRule) {
  busy.value = r.id
  try {
    const ts = await api.smartTracks(r)
    if (!ts.length) toast('按这个规则没挑到歌')
    else playList(ts, 0)
  } finally {
    busy.value = ''
  }
}
</script>

<template>
  <div class="page">
    <div class="section-head">
      <h1 class="page-title">智能歌单</h1>
      <button class="btn primary" @click="editing = newRule()"><Plus :size="16" />新建</button>
    </div>
    <p class="muted intro">按规则从曲库里挑歌，每次打开都是新的一批。规则存在账号里，网页、手机、Mac 共用。</p>
    <div v-if="!smart.rules" class="spinner" />
    <div v-else-if="!smart.rules.length" class="empty">还没有智能歌单</div>
    <div v-else class="list">
      <div v-for="r in smart.rules" :key="r.id" class="item card" @click="router.push(`/smart/${r.id}`)">
        <span class="ic"><component :is="iconOf(r)" :size="22" /></span>
        <div class="txt">
          <div class="t ellipsis">{{ r.name }}</div>
          <div class="s faint ellipsis">{{ summary(r) }} · 最多 {{ r.limit }} 首</div>
        </div>
        <button class="icon-btn" title="播放" :disabled="busy === r.id" @click.stop="play(r)"><Play :size="18" fill="currentColor" /></button>
        <button class="icon-btn" title="编辑" @click.stop="editing = r"><Pencil :size="16" /></button>
        <button class="icon-btn" title="删除" @click.stop="remove(r)"><Trash2 :size="16" /></button>
      </div>
    </div>
    <SmartEditor v-if="editing" :rule="editing" @save="onSave" @close="editing = null" />
  </div>
</template>

<style scoped>
.intro {
  margin: -6px 0 18px;
}
.list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  gap: 12px;
}
.item {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px;
  cursor: pointer;
}
.item:hover {
  background: var(--bg-hover);
}
.ic {
  width: 44px;
  height: 44px;
  flex: none;
  border-radius: 12px;
  display: grid;
  place-items: center;
  color: #fff;
  background: linear-gradient(135deg, #5b5bf0, #9b51e0);
}
.txt {
  flex: 1;
  min-width: 0;
}
.t {
  font-weight: 600;
}
.s {
  font-size: 12px;
  margin-top: 2px;
}
@media (max-width: 860px) {
  .list {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
