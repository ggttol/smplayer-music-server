// Screenshot the artist category page using an existing session cookie (COOKIE="name=value").
import { chromium } from 'playwright'
const BASE = process.env.BASE ?? 'http://127.0.0.1:18100'
const OUT = process.env.OUT ?? '/tmp/music-shots'
const [cname, cval] = process.env.COOKIE.split('=')
const browser = await chromium.launch({ channel: 'chrome' })
for (const [name, viewport] of Object.entries({ desktop: { width: 1440, height: 900 }, mobile: { width: 390, height: 844 } })) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: 2, isMobile: name === 'mobile', hasTouch: name === 'mobile' })
  await ctx.addCookies([{ name: cname, value: cval, url: BASE }])
  const page = await ctx.newPage()
  for (const [shot, path] of [['artists', '/artists'], ['artists-hk-f', '/artists?l=%E7%83%AD%E9%97%A8&region=%E5%8D%8E%E8%AF%AD&kind=%E5%A5%B3'], ['artists-z', '/artists?l=Z&region=%E5%8D%8E%E8%AF%AD&kind=%E7%94%B7']]) {
    await page.goto(BASE + path)
    await page.waitForTimeout(3000)
    await page.screenshot({ path: `${OUT}/${name}-${shot}.png` })
  }
}
await browser.close()
