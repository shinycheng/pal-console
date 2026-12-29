// Disposable remote UI acceptance. Never run against an initialized or production instance.
// A short lived claim is read from stdin. No authentication material is printed or written.
import { chromium } from '@playwright/test'
import { randomBytes } from 'node:crypto'
import { TOTP, Secret } from 'otpauth'
import assert from 'node:assert/strict'
import { performance } from 'node:perf_hooks'
const raw = []
for await (const b of process.stdin) raw.push(b)
const [claim, pin = ''] = Buffer.concat(raw).toString().trim().split(/\s+/)
const url = new URL(process.argv[2])
if (!/^[A-Za-z0-9_-]{32}$/.test(claim) || url.username || url.password || !url.pathname.endsWith('/'))
  throw new Error('Require the exact browser URL and a one-time training claim')
const args = ['--no-proxy-server']
if (pin) {
  if (!/^[a-zA-Z0-9+/=]{44}$/.test(pin)) throw new Error('bad test public key')
  args.push('--ignore-certificate-errors-spki-list=' + pin)
}
const browser = await chromium.launch({
  channel: process.env.PLAYWRIGHT_CHANNEL || 'chrome',
  headless: true,
  args,
})
const page = await browser.newPage({ locale: 'zh-CN', viewport: { width: 1440, height: 940 } })
page.setDefaultTimeout(18000)
const errors = [],
  failures = []
page.on('pageerror', () => errors.push('page'))
page.on('response', (r) => {
  if (r.status() >= 400 && !r.url().includes('/healthz')) failures.push(r.status())
})
const button = (root, label) => root.getByRole('button', { name: label, exact: true })
const pwd = randomBytes(22).toString('hex')
const name = 'qa_' + randomBytes(5).toString('hex')
const protocol = url.protocol.slice(0, -1)
let stage = 'initial'
const record = (check, result) => console.log(JSON.stringify({ protocol, check, result }))
function ok(value, label) {
  if (!value) throw new Error(label)
}
async function prove() {
  const dialog = page.getByRole('dialog').last()
  await dialog.getByLabel('面板登录密码').fill(pwd)
  await button(dialog, '验证并继续').click()
  await page.getByLabel('面板登录密码').waitFor({ state: 'detached' })
}
async function menu(label) {
  const nav = page.getByRole('navigation', { name: '主导航' })
  await nav.getByRole('button', { name: new RegExp('^' + label + '(?: *[0-9]+)?$') }).click()
}
async function bootstrap() {
  return await page.evaluate(
    async () => await fetch('./app/bootstrap', { cache: 'no-store' }).then((r) => r.json()),
  )
}
async function login(recovery) {
  await page.getByLabel('面板账号').fill(name)
  await page.getByPlaceholder('输入面板密码').fill(pwd)
  await page.getByLabel('动态码或恢复码').fill(recovery)
  await button(page, '登录管理台').click()
  await page.locator('.hero').waitFor()
}
try {
  const response = await page.goto(url.href)
  ok(response.status() === 200 && page.url() === url.href, 'unexpected entry URL or refusal')
  const boot = await bootstrap()
  ok(boot.simulationOnly === true && !boot.initialized, 'not a fresh training instance')
  ok(protocol === 'https' || boot.mode === 'http', 'protocol mismatch')
  record('entry', {
    transport: boot.mode,
    publicHTTP: boot.publicHTTP,
    version: boot.version,
    simulationOnly: true,
    redirect: false,
  })
  stage = 'enroll'
  await page.getByLabel('一次性认领码').fill(claim)
  await page.getByLabel('面板账号').fill(name)
  await page.getByPlaceholder('至少 12 个字符，与游戏密码分开').fill(pwd)
  await button(page, '设置动态验证').click()
  await page.locator('.qr').waitFor()
  const secret = await page.locator('.code-copy code').innerText()
  const otp = new TOTP({ secret: Secret.fromBase32(secret.trim()) })
  await page.getByLabel('6 位动态码').fill(otp.generate())
  await button(page, '验证并完成绑定').click()
  const recovery = await page.locator('.rescue code').first().innerText()
  const second = await page.locator('.rescue code').nth(1).innerText()
  await page.getByLabel('我已妥善保存恢复码').check()
  await button(page, '进入管理台').click()
  await button(page, '创建演练服').click()
  await prove()
  await page.locator('.hero').waitFor()
  const cookies = await page.context().cookies()
  const session = cookies.find((c) => c.name.includes('pc_'))
  ok(
    session?.httpOnly &&
      session?.sameSite === 'Strict' &&
      session.secure === (protocol === 'https') &&
      session.expires < 0,
    'cookie policy',
  )
  record('bind-and-MFA', { secure: session.secure, sameSite: session.sameSite, sessionOnly: true })
  stage = 'login'
  await button(page, '退出登录').click()
  await login(recovery)
  record('login', true)
  stage = 'connection'
  await menu('连接与权限')
  const [probe] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/test') && r.request().method() === 'POST'),
    button(page, '测试连接').click(),
  ])
  ok(probe.ok(), 'connection response')
  const d = await page.evaluate(async () => {
    const site = (await fetch('./app/servers').then((r) => r.json())).servers[0]
    const url = './app/servers/' + site.id + '/status'
    const check = await fetch(url).then((r) => r.json())
    const durations = []
    for (let i = 0; i < 24; i++) {
      const start = performance.now()
      const r = await fetch(url)
      if (!r.ok) throw new Error('status')
      await r.json()
      durations.push(performance.now() - start)
    }
    return {
      isDemo: site.demo,
      online: check.snapshot.count,
      codes: check.snapshot.codes,
      game: check.snapshot.game,
      p95ms: Math.round(durations.sort((a, b) => a - b)[22]),
      n: durations.length,
    }
  })
  ok(
    d.isDemo &&
      d.online === 5 &&
      Object.values(d.codes).every((v) => v === 'ok') &&
      d.game === 'v1.1.1.106792',
    'demo status',
  )
  record('status', d)
  stage = 'grants'
  await menu('物资发放')
  await page.locator('.pick input').nth(1).check()
  await page.getByLabel('搜索目录').fill('金币')
  await page.locator('.item-main').filter({ hasText: 'Money' }).first().click()
  const dialog = page.getByRole('dialog').last()
  await dialog.getByLabel('每人数量').fill('25')
  await button(dialog, '加入清单').click()
  await button(page, '预览发放').click()
  const preview = page.getByRole('dialog', { name: '核对发放明细' })
  await preview.getByText('共 25').waitFor()
  ok((await preview.innerText()).includes('1235'), 'target selection')
  await button(preview, '确认发放').click()
  await prove()
  const receipt = page.getByRole('dialog', { name: '操作回执' })
  await receipt.getByText(/上游已确认/).waitFor()
  await button(receipt, '关闭').click()
  await menu('玩家目录')
  for (const i of [1, 0]) {
    await button(page, '查看栗子').nth(i).click()
    const detail = page.getByRole('dialog')
    await button(detail, '背包').click()
    await detail.getByText('Money', { exact: false }).waitFor()
    ok((await detail.innerText()).includes(i ? '375' : '250'), 'incorrect inventory')
    await button(detail, '关闭').click()
  }
  record('grant', { sameNames: 2, target: '350+25=375', other: '250 unchanged', playersAffected: 1 })
  stage = 'uncertain'
  const [switched] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/simulate') && r.request().method() === 'POST'),
    page.getByLabel('演练场景').selectOption('lost'),
  ])
  ok(switched.ok() && (await switched.json()).scenario === 'lost', 'simulation response')
  await page.waitForFunction(() => document.querySelector('select[aria-label="演练场景"]')?.value === 'lost')
  stage = 'uncertain-preview'
  await menu('物资发放')
  await page.locator('.pick input').first().check()
  await page.getByLabel('搜索目录').fill('Sword')
  await page.locator('.item-main').filter({ hasText: 'Sword' }).first().click()
  await button(dialog, '加入清单').click()
  await button(page, '预览发放').click()
  await button(preview, '确认发放').click()
  await prove()
  stage = 'uncertain-receipt'
  await receipt.getByText(/待核实明细不会自动重发/).waitFor()
  await button(receipt, '关闭').click()
  record('uncertain', 'held')
  stage = 'isolation'
  const check = await page.evaluate(async () => {
    const result = await fetch('./app/servers', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: '{}',
    })
    const data = await fetch('./app/servers').then((r) => r.json())
    const history = await fetch('./app/grants?site=' + data.servers[0].id).then((r) => r.json())
    return {
      missingCSRF: result.status,
      sites: data.servers.length,
      records: history.map((o) => o.result).sort(),
    }
  })
  assert.deepEqual(check, { missingCSRF: 403, sites: 1, records: ['ok', 'unknown'] })
  record('history-and-CSRF', check)
  if (process.env.EXPECT_REBUILD === '1') {
    stage = 'rebuild'
    record('rebuild', 'READY')
    const start = performance.now()
    let expired = false
    while (performance.now() - start < 180000) {
      await page.waitForTimeout(1500)
      try {
        const state = await bootstrap()
        if (state.initialized && !state.user) {
          expired = true
          break
        }
      } catch {}
    }
    ok(expired, 'waiting for external container recreation')
    await page.reload()
    stage = 'rebuild-login'
    await login(second)
    stage = 'rebuild-history-navigation'
    await menu('操作记录')
    stage = 'rebuild-history-list'
    await page.locator('.receipt-row').first().waitFor()
    const records = await page.locator('.receipt-row').allInnerTexts()
    ok(
      records.length === 2 &&
        records.some((t) => t.includes('待核实')) &&
        records.some((t) => t.includes('已确认')),
      'lost records',
    )
    record('rebuild', { sessionRevoked: true, sites: 1, orders: records.length, unknownPreserved: true })
  }
  ok(errors.length === 0, 'page errors')
  record('browser', { jsErrors: errors.length, complete: true })
} catch (e) {
  console.error(
    JSON.stringify({
      failure: stage,
      code: e.name,
      reason: e.name === 'TimeoutError' ? 'wait timed out' : e.message?.split('\n')[0]?.slice(0, 100),
      http: failures.slice(-8),
      js: errors.length,
    }),
  )
  process.exitCode = 1
} finally {
  await browser.close()
}
