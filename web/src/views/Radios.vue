<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { Plus, Radio, Pencil, Trash2, ExternalLink } from 'lucide-vue-next'
import { api, radioTrack, type RadioStation } from '../lib/api'
import { current, player, playList } from '../stores/player'
import { toast } from '../stores/ui'

const list = ref<RadioStation[] | null>(null)
const form = reactive({ open: false, id: 0, name: '', stream_url: '', home_url: '' })
async function load() {
  list.value = await api.radios()
}
onMounted(load)

function edit(st?: RadioStation) {
  Object.assign(form, { open: true, id: st?.id ?? 0, name: st?.name ?? '', stream_url: st?.stream_url ?? '', home_url: st?.home_url ?? '' })
}
async function save() {
  try {
    await api.saveRadio({ id: form.id || undefined, name: form.name, stream_url: form.stream_url, home_url: form.home_url })
    form.open = false
    toast('已保存，手机和 Mac 上也能听')
    load()
  } catch (e) {
    toast((e as Error).message)
  }
}
async function remove(st: RadioStation) {
  if (!confirm(`删除电台「${st.name}」？`)) return
  await api.deleteRadio(st.id)
  load()
}
function play(i: number) {
  playList(list.value!.map(radioTrack), i)
}
const playing = (st: RadioStation) => current.value?.id === radioTrack(st).id && player.playing
const host = (u: string) => {
  try {
    return new URL(u).host
  } catch {
    return u
  }
}
</script>

<template>
  <div class="page">
    <div class="section-head">
      <h1 class="page-title">网络电台</h1>
      <button class="btn primary" @click="edit()"><Plus :size="16" />添加电台</button>
    </div>
    <p class="muted intro">填电台的直播流地址（MP3 / AAC，一般以 .mp3、.aac 或 /stream 结尾）。电台存在账号里，网页、手机、Mac 共用。</p>
    <form v-if="form.open" class="card form" @submit.prevent="save">
      <input v-model="form.name" class="field" placeholder="名称（可不填）" />
      <input v-model="form.stream_url" class="field" placeholder="直播流地址 http(s)://…" required />
      <input v-model="form.home_url" class="field" placeholder="主页（可不填）" />
      <div class="ft">
        <button type="button" class="btn" @click="form.open = false">取消</button>
        <button class="btn primary" :disabled="!form.stream_url.trim()">保存</button>
      </div>
    </form>
    <div v-if="!list" class="spinner" />
    <div v-else-if="!list.length && !form.open" class="empty">还没有电台，点右上角“添加电台”。</div>
    <div v-else class="list">
      <div v-for="(st, i) in list" :key="st.id" class="item card" :class="{ on: playing(st) }" @click="play(i)">
        <span class="ic"><Radio :size="22" /></span>
        <div class="txt">
          <div class="t ellipsis">{{ st.name }}</div>
          <div class="s faint ellipsis">{{ host(st.stream_url) }}<template v-if="playing(st)"> · 正在播放</template></div>
        </div>
        <a v-if="st.home_url" class="icon-btn" :href="st.home_url" target="_blank" rel="noopener" title="主页" @click.stop><ExternalLink :size="16" /></a>
        <button class="icon-btn" title="编辑" @click.stop="edit(st)"><Pencil :size="16" /></button>
        <button class="icon-btn" title="删除" @click.stop="remove(st)"><Trash2 :size="16" /></button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.intro {
  margin: -6px 0 18px;
}
.form {
  display: grid;
  gap: 10px;
  max-width: 560px;
  margin-bottom: 18px;
}
.ft {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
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
.item.on .t {
  color: var(--accent);
}
.ic {
  width: 44px;
  height: 44px;
  flex: none;
  border-radius: 12px;
  display: grid;
  place-items: center;
  color: #fff;
  background: linear-gradient(135deg, #14a38b, #2fc4b2);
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
