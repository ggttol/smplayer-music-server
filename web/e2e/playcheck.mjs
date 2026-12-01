// Try playing given track ids in WebKit/Chrome and report media errors.
import { webkit, chromium, devices } from 'playwright'
const BASE = process.env.BASE ?? 'http://127.0.0.1:18100'
const ids = process.argv.slice(2)
const engine = process.env.ENGINE === 'chrome' ? chromium : webkit
const browser = await engine.launch(engine === chromium ? { channel: 'chrome' } : {})
const ctx = await browser.newContext(engine === webkit ? { ...devices['iPhone 15 Pro'] } : {})
const page = await ctx.newPage()
await page.goto(BASE + '/login')
await page.fill('input[autocomplete=username]', process.env.USER_NAME)
await page.fill('input[type=password]', process.env.PASS)
await page.click('button.primary')
await page.waitForURL(BASE + '/')
for (const id of ids) {
  const q = process.env.Q ?? 'lossless'
  const r = await page.evaluate(async ([id, q]) => {
    const a = new Audio(`/api/stream/${id}?q=${q}`)
    a.muted = true
    const t0 = performance.now()
    try { await a.play() } catch (e) { return { err: 'play(): ' + e.message, code: a.error?.code } }
    await new Promise((r) => setTimeout(r, 6000))
    const res = { t: a.currentTime.toFixed(1), dur: a.duration, err: a.error?.code, ms: Math.round(performance.now() - t0) }
    a.currentTime = 30
    await new Promise((r) => setTimeout(r, 4000))
    res.afterSeek = a.currentTime.toFixed(1)
    a.pause()
    return res
  }, [id, q])
  console.log(id, JSON.stringify(r))
}
await browser.close()
