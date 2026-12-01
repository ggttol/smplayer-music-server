// 精选歌单截图：歌单页的分类横排、歌单详情、来源歌单（BASE, USER_NAME, PASS 环境变量）
import { chromium } from 'playwright'

const BASE = process.env.BASE ?? 'http://127.0.0.1:18100'
const OUT = process.env.OUT ?? '/tmp/music-shots'
const sizes = { desktop: { width: 1440, height: 900 }, mobile: { width: 390, height: 844 } }

const browser = await chromium.launch({ channel: process.env.CHANNEL ?? 'chrome' })
const errors = []
for (const [name, viewport] of Object.entries(sizes)) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: 2, isMobile: name === 'mobile', hasTouch: name === 'mobile' })
  const page = await ctx.newPage()
  page.on('pageerror', (e) => errors.push(`${name} pageerror: ${e.message}`))
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', process.env.USER_NAME)
  await page.fill('input[type=password]', process.env.PASS)
  await page.click('button.primary')
  await page.waitForURL(BASE + '/')
  await page.goto(BASE + '/playlists')
  await page.waitForSelector('.mc')
  await page.waitForTimeout(800)
  await page.screenshot({ path: `${OUT}/${name}-mixes.png` })
  await page.click('.mc')
  await page.waitForSelector('.head h1')
  await page.waitForTimeout(800)
  await page.screenshot({ path: `${OUT}/${name}-mix.png` })
  await page.click('button:has-text("来源歌单")')
  await page.waitForSelector('.src')
  await page.screenshot({ path: `${OUT}/${name}-mix-sources.png` })
  await ctx.close()
}
await browser.close()
if (errors.length) {
  console.log(errors.join('\n'))
  process.exit(1)
}
