import { reactive } from 'vue'
import type { Track } from '../lib/api'

export const ui = reactive({
  toasts: [] as { id: number; text: string }[],
  addToPlaylist: null as Track[] | null,
  menu: null as { x: number; y: number; tracks: Track[]; context?: { playlistId?: number; index?: number } } | null,
  video: null as { fid: string; title: string; artist: string } | null,
  playlistsVersion: 0,
  menuVersion: 0,
})

let seq = 0
export function toast(text: string, ms = 2600) {
  const id = ++seq
  ui.toasts.push({ id, text })
  setTimeout(() => {
    const i = ui.toasts.findIndex((t) => t.id === id)
    if (i >= 0) ui.toasts.splice(i, 1)
  }, ms)
}

export function openTrackMenu(e: MouseEvent, tracks: Track[], context?: { playlistId?: number; index?: number }) {
  e.preventDefault()
  e.stopPropagation()
  const x = Math.max(8, Math.min(e.clientX, window.innerWidth - 220))
  const y = Math.max(8, Math.min(e.clientY, window.innerHeight - 410))
  ui.menu = { x, y, tracks, context }
  ui.menuVersion++
}
