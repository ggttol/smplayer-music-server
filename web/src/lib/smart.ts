// 智能歌单：规则和 App 的 SmartPlaylist 一样（同一份 JSON 存在账号里），挑歌在服务器上做
import { reactive } from 'vue'
import type { Component } from 'vue'
import { Heart, Star, Sparkles, AudioWaveform, History, Undo2, Wand2 } from 'lucide-vue-next'
import { api, type SmartRule } from './api'

export const SOURCES: { k: SmartRule['source']; n: string }[] = [
  { k: 'library', n: '整个曲库（随机抽）' },
  { k: 'starred', n: '收藏的歌' },
  { k: 'newestAlbums', n: '最新入库的专辑' },
  { k: 'frequentAlbums', n: '最常听的专辑' },
  { k: 'recentAlbums', n: '最近播放的专辑' },
  { k: 'highestAlbums', n: '评分最高的专辑' },
]

export const ORDERS: { k: SmartRule['order']; n: string }[] = [
  { k: 'random', n: '随机' },
  { k: 'newest', n: '年份新的在前' },
  { k: 'oldest', n: '年份老的在前' },
  { k: 'mostPlayed', n: '播放多的在前' },
  { k: 'leastPlayed', n: '播放少的在前' },
  { k: 'title', n: '按歌名' },
]

// App 用 SF Symbols 的名字，网页对应成同样意思的图标
const ICONS: Record<string, Component> = {
  'heart.text.square': Heart,
  'star.fill': Star,
  sparkles: Sparkles,
  waveform: AudioWaveform,
  'clock.arrow.circlepath': History,
  'arrow.uturn.backward.circle': Undo2,
}
export const iconOf = (r: SmartRule): Component => ICONS[r.icon ?? ''] ?? Wand2

function uuid() {
  return crypto.randomUUID?.().toUpperCase() ?? Math.random().toString(36).slice(2)
}

export function newRule(): SmartRule {
  return { id: uuid(), name: '新的智能歌单', icon: 'wand.and.stars', source: 'library', minRating: 0, skipPlayedDays: 0, losslessOnly: false, hiResOnly: false, order: 'random', limit: 50 }
}

const r = (p: Partial<SmartRule> & { name: string; icon: string }): SmartRule => ({ ...newRule(), ...p })
/** 第一次打开时的几个（和 App 一样） */
export const STARTERS: SmartRule[] = [
  r({ id: 'starter-1', name: '好久没听的收藏', icon: 'heart.text.square', source: 'starred', skipPlayedDays: 30 }),
  r({ id: 'starter-2', name: '高分好歌', icon: 'star.fill', minRating: 4, limit: 100 }),
  r({ id: 'starter-3', name: '新歌速递', icon: 'sparkles', source: 'newestAlbums', order: 'newest', limit: 60 }),
  r({ id: 'starter-4', name: '无损随心', icon: 'waveform', losslessOnly: true }),
  r({ id: 'starter-5', name: '九十年代', icon: 'clock.arrow.circlepath', fromYear: 1990, toYear: 1999 }),
  r({ id: 'starter-6', name: '老歌新听', icon: 'arrow.uturn.backward.circle', source: 'frequentAlbums', skipPlayedDays: 60, order: 'leastPlayed' }),
]

export function summary(p: SmartRule): string {
  const parts = [SOURCES.find((s) => s.k === p.source)?.n ?? '']
  if (p.genre) parts.push(p.genre)
  if (p.fromYear && p.toYear) parts.push(`${p.fromYear}–${p.toYear}`)
  if (p.minRating > 0) parts.push(`${p.minRating} 星以上`)
  if (p.skipPlayedDays > 0) parts.push(`${p.skipPlayedDays} 天内没听过`)
  if (p.hiResOnly) parts.push('Hi-Res')
  else if (p.losslessOnly) parts.push('无损')
  return parts.join(' · ')
}

export const smart = reactive({ rules: null as SmartRule[] | null, saved: false })

export async function loadSmart(force = false) {
  if (smart.rules && !force) return smart.rules
  const r = await api.smartRules()
  smart.saved = !!r.value
  smart.rules = r.value ?? STARTERS.map((x) => ({ ...x }))
  return smart.rules
}

export async function saveSmart(rules: SmartRule[]) {
  smart.rules = rules
  smart.saved = true
  await api.saveSmartRules(rules)
}
