import { afterEach, expect, it, vi } from 'vitest'
import { api, type Track } from '../src/lib/api'
import { session } from '../src/stores/session'
import { audioElement, current, forgetPlayer, jump, playList, player, restore } from '../src/stores/player'

afterEach(() => {
  forgetPlayer()
  session.me = null
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it('saves during continuous playback and restores the active occurrence in a long queue', async () => {
  vi.useFakeTimers()
  vi.spyOn(audioElement, 'play').mockResolvedValue(undefined)
  vi.spyOn(audioElement, 'pause').mockImplementation(() => {})
  vi.spyOn(audioElement, 'load').mockImplementation(() => {})
  const save = vi.spyOn(api, 'putPlayer').mockResolvedValue({})
  session.me = { id: 1, username: 'listener', display_name: '', is_admin: false, settings: {} }
  const tracks = Array.from({ length: 2001 }, (_, index) => ({
    id: index + 1, title: String(index), artist: '', artists: [], duration_ms: 60000, ext: 'mp3',
    size: 1, lossless: false, role: '', starred: false,
  } satisfies Track))
  tracks.push(tracks[10])
  playList(tracks, tracks.length - 1)
  for (let tick = 0; tick < 70; tick++) {
    await vi.advanceTimersByTimeAsync(250)
    audioElement.currentTime = tick / 4
    audioElement.dispatchEvent(new Event('timeupdate'))
  }
  expect(save).toHaveBeenCalled()
  const [snapshot] = save.mock.lastCall!
  expect(snapshot.ids).toHaveLength(2000)
  expect(snapshot.index).toBe(1999)
  expect(snapshot.ids[snapshot.index]).toBe(tracks[10].id)
  forgetPlayer()
  vi.spyOn(api, 'getPlayer').mockResolvedValue({ state: snapshot })
  vi.spyOn(api, 'tracks').mockImplementation(async (ids) => ids.map(id => tracks[id - 1]))
  await restore()
  expect(player.index).toBe(snapshot.index)
  expect(player.time).toBe(snapshot.position)
  expect(current.value?.id).toBe(tracks[10].id)
})

it('ignores a delayed media retry after a manual track change', async () => {
  vi.useFakeTimers()
  const play = vi.spyOn(audioElement, 'play').mockResolvedValue(undefined)
  vi.spyOn(audioElement, 'pause').mockImplementation(() => {})
  vi.spyOn(audioElement, 'load').mockImplementation(() => {})
  vi.spyOn(api, 'me').mockRejectedValue(new Error('offline'))
  const track: Track = { id: 1, title: 'one', artist: '', artists: [], duration_ms: 60000, ext: 'mp3', size: 1, lossless: false, role: '', starred: false }
  playList([track, { ...track, id: 2 }])
  audioElement.dispatchEvent(new Event('error'))
  jump(1)
  await vi.advanceTimersByTimeAsync(1600)
  expect(play).toHaveBeenCalledTimes(2)
  expect(current.value?.id).toBe(2)
})
