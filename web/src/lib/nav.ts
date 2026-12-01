// The player has three places: 首页, 曲库 and 我的 (the same on the web, iPhone,
// iPad and Mac). Every page belongs to one of them.

export const libraryTabs = [
  { to: '/artists', label: '歌手', names: ['artists', 'artist'] },
  { to: '/albums', label: '专辑', names: ['albums', 'album'] },
  { to: '/playlists', label: '歌单', names: ['playlists', 'playlist', 'mix'] },
  { to: '/videos', label: 'MV', names: ['videos'] },
]

const mine = ['me', 'likes', 'history', 'stats', 'smart', 'smartPlaylist', 'radios', 'podcasts', 'podcast', 'review', 'equalizer', 'settings']

export type Section = 'home' | 'library' | 'me'

export function sectionOf(name: unknown): Section {
  const n = String(name)
  if (libraryTabs.some((t) => t.names.includes(n))) return 'library'
  if (mine.includes(n)) return 'me'
  return 'home'
}

/** the row of tabs under 曲库 shows on its four list pages only */
export const showsLibraryTabs = (name: unknown) => ['artists', 'albums', 'playlists', 'videos'].includes(String(name))
