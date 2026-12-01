// LRC parsing: multiple timestamps per line, [offset:], and plain text.

export interface LrcLine {
  t: number // seconds
  text: string
  sub?: string // translation or Jyutping: the next line at the same time
}

export interface Lyrics {
  synced: boolean
  lines: LrcLine[]
}

const TIME = /\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]/g
const META = /^\[(ti|ar|al|by|offset|re|ve|length|au|id|la|kana|tool|#):?([^\]]*)\]$/i

export function parseLrc(src: string): Lyrics {
  let offset = 0
  const lines: LrcLine[] = []
  const plain: LrcLine[] = []
  for (const raw of src.replace(/\r/g, '').split('\n')) {
    const line = raw.trim()
    if (!line) continue
    const meta = line.match(META)
    if (meta) {
      if (meta[1].toLowerCase() === 'offset') offset = (parseInt(meta[2], 10) || 0) / 1000
      continue
    }
    const stamps = [...line.matchAll(TIME)]
    const text = line.replace(TIME, '').trim()
    if (!stamps.length) {
      plain.push({ t: 0, text: line })
      continue
    }
    for (const m of stamps) {
      const frac = m[3] ? parseInt(m[3].padEnd(3, '0').slice(0, 3), 10) / 1000 : 0
      lines.push({ t: parseInt(m[1], 10) * 60 + parseInt(m[2], 10) + frac, text })
    }
  }
  if (!lines.length) return { synced: false, lines: plain }
  lines.sort((a, b) => a.t - b.t)
  const merged: LrcLine[] = []
  for (const l of lines) {
    const last = merged[merged.length - 1]
    if (last && last.t === l.t && last.text && l.text && l.text !== last.text) last.sub = last.sub ? last.sub + '\n' + l.text : l.text
    else merged.push({ ...l })
  }
  // offset > 0 shows lyrics earlier
  const out = merged.map((l) => ({ ...l, t: Math.max(0, l.t - offset) }))
  // drop credit-like empty duplicates at the very top
  return { synced: true, lines: out.filter((l, i) => l.text || (i > 0 && out[i - 1].text)) }
}

/** index of the line active at time t (seconds), -1 before the first line */
export function activeLine(lines: LrcLine[], t: number): number {
  let lo = 0
  let hi = lines.length - 1
  let ans = -1
  while (lo <= hi) {
    const mid = (lo + hi) >> 1
    if (lines[mid].t <= t) {
      ans = mid
      lo = mid + 1
    } else hi = mid - 1
  }
  return ans
}
