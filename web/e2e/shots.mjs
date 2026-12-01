// Screenshot tour against a running Music (BASE, USER, PASS env vars).
import { chromium, webkit } from 'playwright'

const BASE = process.env.BASE ?? 'http://127.0.0.1:18100'
const OUT = process.env.OUT ?? '/tmp/music-shots'
const engine = process.env.ENGINE === 'webkit' ? webkit : chromium
const sizes = { desktop: { width: 1440, height: 900 }, mobile: { width: 390, height: 844 } }

const browser = await engine.launch(engine === chromium ? { channel: process.env.CHANNEL ?? 'chrome' } : {})
const errors = []
for (const [name, viewport] of Object.entries(sizes)) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: 2, isMobile: name === 'mobile' && engine === chromium, hasTouch: name === 'mobile' })
  const page = await ctx.newPage()
  page.on('pageerror', (e) => errors.push(`${name} pageerror: ${e.message}`))
  page.on('console', (m) => m.type() === 'error' && errors.push(`${name} console: ${m.text()}`))
  await page.goto(BASE + '/login')
  await page.screenshot({ path: `${OUT}/${name}-login.png` })
  await page.fill('input[autocomplete=username]', process.env.USER_NAME)
  await page.fill('input[type=password]', process.env.PASS)
  await page.click('button.primary')
  await page.waitForURL(BASE + '/')
  await page.waitForTimeout(2500)
  await page.screenshot({ path: `${OUT}/${name}-home.png` })
  for (const [shot, path] of [['artists', '/artists'], ['albums', '/albums'], ['search', '/search?q=%E5%91%A8%E6%9D%B0%E4%BC%A6'], ['settings', '/settings'], ['admin', '/admin']]) {
    await page.goto(BASE + path)
    await page.waitForTimeout(2500)
    await page.screenshot({ path: `${OUT}/${name}-${shot}.png` })
  }
  // artist page of 周杰伦 and an album
  await page.goto(BASE + '/search?q=%E5%91%A8%E6%9D%B0%E4%BC%A6')
  await page.waitForTimeout(1500)
  await page.locator('a[href^="/artist/"]').first().click()
  await page.waitForTimeout(2500)
  await page.screenshot({ path: `${OUT}/${name}-artist.png` })
  // play the first top song and open now playing
  await page.locator('.tr .title').first().click()
  await page.waitForTimeout(4000)
  await page.screenshot({ path: `${OUT}/${name}-playing.png` })
  await page.locator('footer.bar .cv, footer.bar .meta').first().click()
  await page.waitForTimeout(3500)
  await page.screenshot({ path: `${OUT}/${name}-nowplaying.png` })
  const t = await page.evaluate(() => document.querySelector('.np .time')?.textContent)
  console.log(name, 'now-playing time', t)
  await ctx.close()
}
await browser.close()
console.log(errors.length ? errors.join('\n') : 'no page errors')
