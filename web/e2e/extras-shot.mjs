// 新页面截图：智能歌单、电台、播客、年度回顾、均衡器、我的（BASE、USER_NAME、PASS）
import { chromium } from "playwright"
const BASE = process.env.BASE ?? "http://127.0.0.1:18199"
const OUT = process.env.OUT ?? "/tmp/music-shots"
const browser = await chromium.launch({ channel: process.env.CHANNEL ?? "chrome" })
const errors = []
for (const [name, viewport] of Object.entries({ desktop: { width: 1440, height: 900 }, mobile: { width: 390, height: 844 } })) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: 2, isMobile: name === "mobile", hasTouch: name === "mobile" })
  const page = await ctx.newPage()
  page.on("pageerror", (e) => errors.push(`${name} pageerror: ${e.message}`))
  page.on("console", (m) => m.type() === "error" && !/Failed to load resource/.test(m.text()) && errors.push(`${name} console: ${m.text()}`))
  await page.goto(BASE + "/login")
  await page.fill("input[autocomplete=username]", process.env.USER_NAME)
  await page.fill("input[type=password]", process.env.PASS)
  await page.click("button.primary")
  await page.waitForURL(BASE + "/")
  for (const [shot, path] of [["smart", "/smart"], ["smart-detail", "/smart/starter-5"], ["radios", "/radios"], ["podcasts", "/podcasts"], ["podcast", "/podcast/1"], ["review", "/review"], ["equalizer", "/equalizer"], ["me", "/me"], ["settings", "/settings"]]) {
    await page.goto(BASE + path)
    await page.waitForTimeout(2200)
    await page.screenshot({ path: `${OUT}/x-${name}-${shot}.png` })
  }
  // 编辑器
  await page.goto(BASE + "/smart")
  await page.waitForTimeout(1500)
  await page.locator(".item .icon-btn[title=编辑]").first().click()
  await page.waitForTimeout(500)
  await page.screenshot({ path: `${OUT}/x-${name}-smart-edit.png` })
}
console.log(errors.length ? errors.join("\n") : "no page errors")
await browser.close()
