// Mobile tour in WebKit (iPhone) against a running Music.
import { webkit, devices } from 'playwright'

const BASE = process.env.BASE ?? 'http://127.0.0.1:18100'
const OUT = process.env.OUT ?? '/tmp/music-m'
const browser = await webkit.launch()
const ctx = await browser.newContext({ ...devices['iPhone 15 Pro'] })
const page = await ctx.newPage()
const errors = []
page.on('pageerror', (e) => errors.push('pageerror: ' + e.message))
const shot = async (n) => {
  await page.waitForTimeout(1800)
  await page.screenshot({ path: `${OUT}/${n}.png` })
}
await page.goto(BASE + '/login')
await page.fill('input[autocomplete=username]', process.env.USER_NAME)
await page.fill('input[type=password]', process.env.PASS)
await page.click('button.primary')
await page.waitForURL(BASE + '/')
await shot('01-home')
await page.evaluate(() => document.querySelector('.shell-view').scrollTo(0, 900))
await shot('02-home-scrolled')
for (const [n, p] of [['03-daily', '/daily'], ['04-artists', '/artists'], ['06-albums', '/albums'], ['10-likes', '/likes'], ['11-playlists', '/playlists'], ['12-history', '/history'], ['13-stats', '/stats'], ['14-settings', '/settings'], ['15-admin', '/admin'], ['16-videos', '/videos']]) {
  await page.goto(BASE + p)
  await shot(n)
}
await page.goto(BASE + '/search?q=zjl')
await shot('07-search')
await page.locator('a[href^="/artist/"]').first().click()
await shot('05-artist')
await page.locator('.tabs button', { hasText: '专辑' }).click()
await shot('05b-artist-albums')
await page.locator('a[href^="/album/"]').first().click()
await shot('08-album')
await page.locator('.tr .title').first().click()
await page.waitForTimeout(3000)
await shot('09-album-playing')
await page.locator('.tr .icon-btn').nth(1).click()
await shot('09b-track-menu')
await page.mouse.click(5, 5)
await page.locator('footer.bar .meta').click()
await shot('17-nowplaying')
await page.locator('.mtabs button', { hasText: '歌词' }).click()
await shot('18-nowplaying-lyrics')
await page.locator('.foot .icon-btn[title=播放列表]').click()
await shot('19-queue')
await page.goto(BASE + '/')
await page.locator('.top input').fill('周')
await shot('20-suggest')
console.log(errors.length ? errors.join('\n') : 'no page errors')
await browser.close()
