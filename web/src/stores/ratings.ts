// 评分（1–5 星）：存在服务器账号里，网页、手机、Mac 共用；智能歌单的“几星以上”按它挑
import { reactive } from 'vue'
import { api } from '../lib/api'
import { toast } from './ui'

type Kind = 'track' | 'album' | 'artist'
export const ratings = reactive<Record<Kind, Record<string, number>>>({ track: {}, album: {}, artist: {} })
let loaded = false

export async function loadRatings(force = false) {
  if (loaded && !force) return
  loaded = true
  try {
    Object.assign(ratings, await api.ratings())
  } catch {
    loaded = false
  }
}

export function ratingOf(kind: Kind, id: number) {
  return ratings[kind][String(id)] ?? 0
}

export async function rate(kind: Kind, id: number, v: number) {
  const old = ratingOf(kind, id)
  if (v === old) v = 0 // 再点一次同样的星 = 清除
  if (v) ratings[kind][String(id)] = v
  else delete ratings[kind][String(id)]
  try {
    await api.setRating(kind, id, v)
    toast(v ? `已评 ${v} 星` : '已清除评分')
  } catch {
    if (old) ratings[kind][String(id)] = old
    else delete ratings[kind][String(id)]
    toast('评分失败')
  }
}
