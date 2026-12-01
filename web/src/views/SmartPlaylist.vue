<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Play, RefreshCw, Pencil, Shuffle } from 'lucide-vue-next'
import { api, type SmartRule, type Track } from '../lib/api'
import { iconOf, loadSmart, saveSmart, smart, summary } from '../lib/smart'
import { playList, player } from '../stores/player'
import { toast } from '../stores/ui'
import TrackList from '../components/TrackList.vue'
import SmartEditor from '../components/SmartEditor.vue'

const route = useRoute()
const router = useRouter()
const tracks = ref<Track[] | null>(null)
const editing = ref(false)
const rule = computed(() => smart.rules?.find((r) => r.id === route.params.id) ?? null)

async function generate() {
  if (!rule.value) return
  tracks.value = null
  tracks.value = await api.smartTracks(rule.value)
}
watch(
  () => route.params.id,
  async () => {
    await loadSmart().catch(() => {})
    if (!rule.value) return router.replace('/smart')
    generate()
  },
  { immediate: true },
)
async function onSave(r: SmartRule) {
  editing.value = false
  await saveSmart((smart.rules ?? []).map((x) => (x.id === r.id ? r : x)))
  toast('已保存')
  generate()
}
function shuffle() {
  if (!tracks.value?.length) return
  player.mode = 'shuffle'
  playList(tracks.value, -1)
}
</script>

<template>
  <div v-if="!rule" class="spinner" />
  <div v-else class="page">
    <div class="head">
      <span class="ic"><component :is="iconOf(rule)" :size="54" /></span>
      <div>
        <div class="kind">智能歌单</div>
        <h1>{{ rule.name }}</h1>
        <div class="muted">{{ summary(rule) }}<template v-if="tracks"> · {{ tracks.length }} 首</template></div>
        <div class="acts">
          <button class="btn primary" :disabled="!tracks?.length" @click="playList(tracks!, 0)"><Play :size="16" fill="currentColor" />播放全部</button>
          <button class="btn" :disabled="!tracks?.length" @click="shuffle"><Shuffle :size="16" />随机</button>
          <button class="btn" @click="generate"><RefreshCw :size="16" />换一批</button>
          <button class="btn" @click="editing = true"><Pencil :size="16" />编辑规则</button>
        </div>
      </div>
    </div>
    <div v-if="!tracks" class="spinner" />
    <div v-else-if="!tracks.length" class="empty">按这个规则没挑到歌。试试放宽条件，比如评分要求（在歌曲的“…”菜单里可以打分）。</div>
    <TrackList v-else :tracks="tracks" />
    <SmartEditor v-if="editing" :rule="rule" @save="onSave" @close="editing = false" />
  </div>
</template>

<style scoped>
.head {
  display: flex;
  gap: 26px;
  align-items: flex-end;
  margin: 10px 0 24px;
}
.ic {
  width: 160px;
  height: 160px;
  flex: none;
  border-radius: 18px;
  display: grid;
  place-items: center;
  color: #fff;
  background: linear-gradient(135deg, #5b5bf0, #9b51e0);
}
.kind {
  font-size: 12px;
  color: var(--text-3);
}
h1 {
  margin: 4px 0 8px;
  font-size: 32px;
}
.acts {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 16px;
}
@media (max-width: 860px) {
  .head {
    flex-direction: column;
    align-items: center;
    text-align: center;
  }
  .ic {
    width: 120px;
    height: 120px;
  }
  h1 {
    font-size: 24px;
  }
  .acts {
    justify-content: center;
  }
}
</style>
