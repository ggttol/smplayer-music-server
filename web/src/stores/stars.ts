// Optimistic favourite toggling shared by all views.
import { api } from '../lib/api'
import { toast } from './ui'

type Starrable = { id: number; starred: boolean }

export async function toggleStar(kind: 'track' | 'album' | 'artist', item: Starrable) {
  const on = !item.starred
  item.starred = on
  try {
    await api.star(kind, item.id, on)
    toast(on ? '已添加到我喜欢' : '已取消喜欢')
  } catch {
    item.starred = !on
    toast('操作失败')
  }
}
