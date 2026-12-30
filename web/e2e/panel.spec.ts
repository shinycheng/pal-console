import { test, expect, type Page, type Locator } from '@playwright/test'
import { mkdtempSync, rmSync, mkdirSync } from 'node:fs'
import { execFileSync, spawn, type ChildProcess } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'
import { createServer } from 'node:net'
import * as OTPAuth from 'otpauth'
const bin = resolve(process.env.PANEL_BIN || '../bin/pal-console')
let proc: ChildProcess, dir: string, env: NodeJS.ProcessEnv, url: string, password: string
const failures: string[] = []
test.beforeEach(async ({ page }) => {
  dir = mkdtempSync(join(tmpdir(), 'pce2e-'))
  const port = await new Promise<number>((resolve) => {
    const s = createServer().listen(0, '127.0.0.1', () => {
      const a = s.address() as any
      s.close(() => resolve(a.port))
    })
  })
  url = 'http://127.0.0.1:' + port + '/pal/'
  env = {
    ...process.env,
    PANEL_LISTEN: '127.0.0.1:' + port,
    PUBLIC_BASE_URL: url,
    PANEL_DATA: dir,
    PANEL_TRANSPORT: 'http',
    SIMULATION_ONLY: 'true',
    ENABLE_READ_API: 'true',
    CLIENT_CIDRS: '127.0.0.0/8',
  }
  password = randomBytes(20).toString('hex')
  proc = spawn(bin, [], { env, stdio: 'ignore' })
  await expect
    .poll(() =>
      fetch(url + 'app/bootstrap')
        .then((r) => r.status)
        .catch(() => 0),
    )
    .toBe(200)
  failures.length = 0
  page.on('pageerror', (e) => failures.push(e.message))
  page.on('response', (r) => {
    if (r.status() >= 400 && /\.(svg|css|js)(\?|$)/.test(r.url())) failures.push('static ' + r.status())
    if (r.status() >= 400)
      console.warn('HTTP', r.status(), new URL(r.url()).pathname.replace(/[a-f0-9]{20,}/g, '…'))
  })
})
test.afterEach(async ({ page }) => {
  await page.close()
  if (proc?.exitCode === null) {
    const exited = new Promise((r) => proc.once('exit', r))
    proc.kill('SIGTERM')
    await exited
  }
  if (dir?.includes('pce2e-')) rmSync(dir, { recursive: true, force: true })
  expect(failures).toEqual([])
})
const shot = async (page: Page, name: string) => {
  await page.waitForTimeout(150)
  if (process.env.PC_SHOTS) {
    mkdirSync(process.env.PC_SHOTS, { recursive: true })
    await page.screenshot({ path: join(process.env.PC_SHOTS, name + '.png'), fullPage: true })
  }
  const extra = await page.evaluate(() =>
    Math.max(
      document.documentElement.scrollWidth - innerWidth,
      ...Array.from(document.querySelectorAll('dialog')).map((d) => d.scrollWidth - d.clientWidth),
    ),
  )
  expect(extra, name + ' horizontal overflow').toBeLessThanOrEqual(1)
}
const button = (scope: Locator | Page, name: string) => scope.getByRole('button', { name, exact: true })
async function proof(page: Page) {
  const dialog = page.getByRole('dialog').last()
  await dialog.getByLabel('面板登录密码').fill(password)
  await button(dialog, '验证并继续').click()
  await expect(page.getByLabel('面板登录密码')).toHaveCount(0)
}
async function claim(page: Page) {
  await page.goto(url)
  await expect(page.getByRole('heading', { name: '认领你的管理台' })).toBeVisible()
  await shot(page, (page.viewportSize()?.width || 0) > 600 ? 'claim' : 'mobile-claim')
  const key = execFileSync(bin, ['claim'], { env, encoding: 'utf8' }).trim()
  await page.getByLabel('一次性认领码').fill(key)
  await page.getByLabel('面板账号').fill('服主')
  await page.getByPlaceholder('至少 12 个字符，与游戏密码分开').fill(password)
  await button(page, '设置动态验证').click()
  await expect(page.locator('.qr')).toBeVisible()
  const secret = await page.locator('button.code-copy code').innerText()
  const totp = new OTPAuth.TOTP({ secret: OTPAuth.Secret.fromBase32(secret.trim()) })
  await page.getByLabel('6 位动态码').fill(totp.generate())
  await button(page, '验证并完成绑定').click()
  await expect(page.locator('.rescue code')).toHaveCount(8)
  const recovery = await page.locator('.rescue code').first().innerText()
  await page.getByLabel('我已妥善保存恢复码').check()
  await button(page, '进入管理台').click()
  await button(page, '创建演练服').click()
  await proof(page)
  await expect(page.locator('.hero')).toBeVisible()
  return recovery
}
async function nav(page: Page, name: string) {
  if ((page.viewportSize()?.width || 0) < 961) await button(page, '打开菜单').click()
  await button(page.getByRole('navigation', { name: '主导航' }), name).click()
}
async function addMoney(page: Page) {
  await page.getByLabel('搜索目录').fill('金币')
  await page.locator('.item-main').filter({ hasText: 'Money' }).first().click()
  const d = page.getByRole('dialog').last()
  await d.getByLabel('每人数量').fill('25')
  await button(d, '加入清单').click()
  await expect(page.locator('.cart-line')).toContainText('每人 25')
}
async function grant(page: Page, name: string) {
  await button(page, '预览发放').click()
  const dialog = page.getByRole('dialog', { name: '核对发放明细' })
  await expect(dialog).toContainText('共 25')
  await shot(page, 'preview-' + name)
  await button(dialog, '确认发放').click()
  await proof(page)
  const result = page.getByRole('dialog', { name: '操作回执' })
  await expect(result).toContainText('上游已确认')
  await expect(result).toContainText('1235')
  await shot(page, 'receipt-' + name)
  await button(result, '关闭').click()
}
test('桌面首次认领、发放、账本、页面与恢复码登录', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 960 })
  const recovery = await claim(page)
  await shot(page, 'overview')
  await nav(page, '物资发放')
  await page.locator('.pick input').nth(1).check()
  await shot(page, 'grant')
  await addMoney(page)
  await grant(page, 'desktop')
  await nav(page, '玩家目录')
  await button(page, '查看栗子').nth(1).click()
  await button(page.getByRole('dialog'), '背包').click()
  await expect(page.getByRole('dialog')).toContainText('375')
  await button(page.getByRole('dialog'), '关闭').click()
  for (const [name, needle] of [
    ['公会与据点', '公会列表'],
    ['管理命令', '选择命令'],
    ['礼包与模板', '奖励礼包'],
    ['连接与权限', '连接诊断'],
    ['成员与令牌', '面板成员'],
    ['审计日志', '操作审计'],
    ['账号安全', '登录会话'],
  ]) {
    await nav(page, name)
    await expect(page.locator('.content')).toContainText(needle)
    await shot(page, name)
  }
  await button(page, '退出登录').click()
  await page.getByLabel('面板账号').fill('服主')
  await page.getByPlaceholder('输入面板密码').fill(password)
  await page.getByLabel('动态码或恢复码').fill(recovery)
  await button(page, '登录管理台').click()
  await expect(page.locator('.hero')).toBeVisible()
})
test('390 手机完整发放与站点切换', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await claim(page)
  await shot(page, 'mobile')
  await nav(page, '物资发放')
  await page.locator('.pick input').nth(1).check()
  await shot(page, 'mobile-grant')
  await addMoney(page)
  await grant(page, 'mobile')
  await nav(page, '连接与权限')
  await button(page.locator('.content'), '演练服').click()
  await proof(page)
  await expect(page.locator('.hero')).toBeVisible()
  await nav(page, '物资发放')
  await expect(page.locator('.pick input:checked')).toHaveCount(0)
  await expect(page.locator('.cart-line')).toHaveCount(0)
  for (const name of ['玩家目录', '连接与权限', '成员与令牌', '审计日志']) {
    await nav(page, name)
    await shot(page, 'mobile-' + name)
  }
})

test('目录加载故障重试、慢请求切站、登出与子路径资源', async ({ page }) => {
  await claim(page)
  await nav(page, '连接与权限')
  await button(page.locator('.content'), '演练服').click()
  await proof(page)
  await expect(page.locator('.hero')).toBeVisible()
  await page.route('**/app/catalog', (r) => r.fulfill({ status: 503, json: { error: '演练目录暂不可用' } }), {
    times: 1,
  })
  await page.reload()
  await expect(button(page, '重试')).toBeVisible()
  await button(page, '重试').click()
  await expect(page.locator('.hero')).toBeVisible()
  const id = await page.getByLabel('当前站点').inputValue()
  const id2 = await page.getByLabel('当前站点').locator('option').nth(1).getAttribute('value')
  expect(id2).not.toEqual(id)
  let release!: () => void
  const gate = new Promise<void>((res) => (release = res))
  const filter = '**/app/servers/*/test'
  await page.route(
    filter,
    async (r) => {
      await gate
      await r.continue()
    },
    { times: 1 },
  )
  const delayed = page.waitForRequest(filter)
  await button(page, '刷新数据').click()
  await delayed
  await page.getByLabel('当前站点').selectOption(id2!)
  await expect(page.getByLabel('当前站点')).toHaveValue(id2!)
  await expect(page.locator('.hero')).toBeVisible()
  await nav(page, '物资发放')
  await page.locator('.pick input').first().check()
  release()
  await addMoney(page)
  const sent = page.waitForRequest('**/app/grants/preview')
  await button(page, '预览发放').click()
  expect((await sent).postDataJSON().site).toBe(id2)
  await button(page, '返回修改').click()
  let releaseLogout!: () => void
  const slow = new Promise<void>((res) => (releaseLogout = res))
  await page.route(
    filter,
    async (r) => {
      await slow
      await r.continue().catch(() => {})
    },
    { times: 1 },
  )
  const logoutRequest = page.waitForRequest(filter)
  await button(page, '刷新数据').click()
  await logoutRequest
  await button(page, '退出登录').click()
  await expect(button(page, '登录管理台')).toBeVisible()
  releaseLogout()
  await page.goto(url.slice(0, -1))
  expect(page.url()).toBe(url)
  await page.goto(url + 'status/?site=' + id2)
  expect(page.url()).toBe(url + 'status?site=' + id2)
  await expect(page.getByText('状态页未开放或暂时不可用')).toBeVisible()
})
test('已选角色离线、单独移除、待核实与人工对账', async ({ page }) => {
  await claim(page)
  await nav(page, '物资发放')
  await page.locator('.pick input').nth(1).check()
  await addMoney(page)
  await page.getByLabel('演练场景').selectOption('offline')
  await expect(button(page, '预览发放')).toBeDisabled()
  await page.getByRole('button', { name: /移除 栗子/ }).click()
  await expect(page.locator('.pick input:checked')).toHaveCount(0)
  await page.getByLabel('演练场景').selectOption('lost')
  await expect(page.locator('.pick input')).toHaveCount(5)
  await page.locator('.pick input').first().check()
  await button(page, '预览发放').click()
  await button(page, '确认发放').click()
  await proof(page)
  const dlg = page.getByRole('dialog', { name: '操作回执' })
  await expect(dlg).toContainText('待核实明细不会自动重发')
  await button(dlg, '人工核实').click()
  await dlg.getByLabel('结论').selectOption('ok')
  await dlg.getByLabel('核对依据').fill('隔离模拟环境核实到账')
  await button(dlg, '提交核实').click()
  await proof(page)
  await expect(dlg).toContainText('服主人工核实')
  await button(dlg, '关闭').click()
  await button(page, '刷新数据').click()
  await expect(page.getByRole('navigation', { name: '主导航' }).locator('.counter')).toHaveCount(0)
})
test('有版本的模板、礼包和收藏最近使用', async ({ page }) => {
  await claim(page)
  await nav(page, '礼包与模板')
  await button(page, '帕鲁模板').click()
  await button(page, '创建模板草稿').click()
  const draft = page.getByRole('dialog', { name: '帕鲁模板草稿' })
  const file = draft.getByLabel('游戏侧文件名')
  await file.fill('../not-a-template.json')
  expect(await file.evaluate((i: HTMLInputElement) => i.checkValidity())).toBe(false)
  await file.fill('starter_v1.json')
  expect(await file.evaluate((i: HTMLInputElement) => i.checkValidity())).toBe(true)
  await draft.getByLabel('启用此版本').check()
  await draft.getByLabel(/我已核对游戏侧存在同名文件/).check()
  await button(draft, '保存 v1').click()
  await proof(page)
  await expect(page.locator('.resource')).toContainText('starter_v1.json')
  await nav(page, '物资发放')
  await page.locator('.pick input').nth(1).check()
  await button(page, '收藏金币').first().click()
  await button(page, '仅看收藏').click()
  await expect(page.locator('.item-main')).toHaveCount(1)
  await addMoney(page)
  await button(page, '另存为礼包').click()
  const pack = page.getByRole('dialog', { name: '将当前清单保存为礼包' })
  await pack.getByLabel('名称').fill('营地欢迎礼包')
  await button(pack, '保存并启用').click()
  await proof(page)
  await button(page, '清空').click()
  await button(page, '礼包').click()
  await button(page, '选择').click()
  await grant(page, 'bundle')
  await nav(page, '物资发放')
  await button(page, '最近使用').click()
  await expect(page.locator('.item-main')).toContainText('Money')
})
test('邀请观察员、切换角色、撤销旧会话', async ({ page, browser }) => {
  await claim(page)
  await nav(page, '成员与令牌')
  await button(page, '邀请成员').click()
  const dlg = page.getByRole('dialog', { name: '邀请新成员' })
  await dlg.getByLabel('面板账号').fill('读者甲')
  await dlg.getByLabel(/风栖岛/).check()
  await button(dlg, '生成邀请').click()
  await proof(page)
  const reveal = page.getByRole('dialog', { name: /邀请凭证/ })
  const code = await reveal.locator('code').innerText()
  await button(reveal, '已保存').click()
  const reader = await browser.newPage()
  await reader.goto(url)
  await button(reader, '使用邀请或主机恢复凭证').click()
  await reader.getByLabel('邀请或主机恢复凭证').fill(code)
  await reader.getByLabel('面板账号').fill('读者甲')
  await reader.getByPlaceholder('至少 12 个字符，与游戏密码分开').fill(password)
  await button(reader, '设置动态验证').click()
  await reader.locator('.qr').waitFor()
  const key = await reader.locator('.code-copy code').innerText()
  await reader
    .getByLabel('6 位动态码')
    .fill(new OTPAuth.TOTP({ secret: OTPAuth.Secret.fromBase32(key.trim()) }).generate())
  await button(reader, '验证并完成绑定').click()
  await reader.getByLabel('我已妥善保存恢复码').check()
  await button(reader, '进入管理台').click()
  await expect(reader.locator('.hero')).toBeVisible()
  await expect(button(reader, '物资发放')).toHaveCount(0)
  await expect(reader.getByText('栗子')).toHaveCount(0)
  await nav(page, '总览')
  await nav(page, '成员与令牌')
  await button(page, '修改成员').click()
  const edit = page.getByRole('dialog', { name: '编辑成员' })
  await edit.getByLabel('角色').selectOption('distributor')
  await edit.getByLabel('物品', { exact: true }).check()
  await button(edit, '更新授权').click()
  await proof(page)
  await button(reader, '刷新数据').click()
  await expect(button(reader, '登录管理台')).toBeVisible()
  await reader.close()
})

test('确认开着时世界变更，已显示的二次验证自动失效', async ({ page }) => {
  await claim(page)
  await nav(page, '物资发放')
  await page.locator('.pick input').nth(1).check()
  await addMoney(page)
  await button(page, '预览发放').click()
  await button(page, '确认发放').click()
  await expect(page.getByLabel('面板登录密码')).toBeVisible()
  const changed = await page.evaluate(async () => {
    const csrf = (await fetch('./app/bootstrap').then((r) => r.json())).session.csrf
    const s = (await fetch('./app/servers').then((r) => r.json())).servers[0]
    const r = await fetch('./app/servers/' + s.id + '/simulate', {
      method: 'POST',
      headers: { 'content-type': 'application/json', 'x-csrf-token': csrf },
      body: JSON.stringify({ scenario: 'otherworld' }),
    })
    return (await r.json()).drift
  })
  expect(changed).toBe(true)
  await expect(page.getByLabel('面板登录密码')).toHaveCount(0, { timeout: 24000 })
  await expect(button(page, '确认发放')).toBeDisabled()
  await button(page, '返回修改').click()
  await nav(page, '操作记录')
  await expect(page.getByText('还没有匹配的操作')).toBeVisible()
})
test('管理命令、计划预览及暂停', async ({ page }) => {
  await claim(page)
  await nav(page, '管理命令')
  await page.getByLabel('公告内容').fill('联调公告')
  await button(page, '预览命令').click()
  await button(page, '确认执行').click()
  await proof(page)
  await expect(page.getByRole('dialog', { name: '操作回执' })).toContainText('原版接口已接受请求')
  await button(page, '关闭').click()
  await nav(page, '管理命令')
  await button(page, '每日计划').click()
  await page.getByLabel('公告内容').fill('每日公告')
  await page.locator('input[type=time]').fill('22:18')
  await button(page, '计算下次执行时间').click()
  await button(page, '确认启用').click()
  await proof(page)
  await button(page, '暂停').click()
  await proof(page)
  await expect(button(page, '重新启用')).toBeVisible()
})

test('只读详情：背包、帕鲁、科技、成长、公会和故障时的快照', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 960 })
  const writes: string[] = []
  page.on('request', (r) => {
    const pathname = new URL(r.url()).pathname
    if (r.method() === 'POST' && /(grants|plans|give|commands)/.test(pathname)) writes.push(pathname)
  })
  await claim(page)
  await nav(page, '玩家目录')
  const open = async () => {
    await button(page, '查看栗子').nth(1).click()
    const box = page.getByRole('dialog', { name: '栗子 · 角色详情' })
    await expect(box).toContainText('1235')
    return box
  }
  const d = await open()
  await expect(d).toContainText('采集时地图坐标')
  for (const [tab, kind, markers] of [
    ['背包', 'items', ['Money', '350', 'PalSphere', 'Wood']],
    ['帕鲁', 'pals', ['SheepBall', '棉悠悠', '雪球', 'Lv.', '10']],
    ['科技', 'techs', ['已学习', 'PalSphere', 'NewRecipe', '未收录']],
    ['进度', 'progression', ['等级', '39', '经验', '24710', '科技点', '古代科技点', '剩余属性点']],
  ] as const) {
    const res = page.waitForResponse(
      (r) => r.request().method() === 'GET' && new URL(r.url()).pathname.endsWith('/' + kind),
    )
    await button(d, tab).click()
    const response = await res
    expect(response.ok()).toBe(true)
    const detail = await response.json()
    expect(detail.data).toBeTruthy()
    expect(detail.stale).toBeFalsy()
    for (const marker of markers) await expect(d).toContainText(marker)
    if (kind === 'progression')
      expect(detail.data.values).toMatchObject({
        等级: 39,
        经验: 24710,
        科技点: 11,
        古代科技点: 3,
        剩余属性点: 2,
      })
    await shot(page, 'read-' + kind)
  }
  await button(d, '关闭').click()
  await nav(page, '公会与据点')
  const guild = page.getByRole('button', { name: /风铃营地/ })
  await expect(guild).toContainText('8 名成员')
  await expect(guild).toContainText('5 个据点')
  await guild.click()
  const card = page.getByRole('dialog', { name: '风铃营地' })
  await expect(card).toContainText('会长 · 山野旅人')
  await expect(card).toContainText('据点 5')
  await expect(card.locator('.split-line')).toHaveCount(13)
  await button(card, '关闭').click()
  await shot(page, 'read-guilds')
  await nav(page, '管理命令')
  await button(page, '账号封禁').click()
  await expect(page.getByText('没有有效的账号封禁')).toBeVisible()
  await nav(page, '玩家目录')
  const changed = page.waitForResponse((r) => r.url().endsWith('/simulate'))
  await page.getByLabel('演练场景').selectOption('denied')
  expect((await (await changed).json()).scenario).toBe('denied')
  const previous = await open()
  await button(previous, '背包').click()
  await button(previous, '刷新详情').click()
  await expect(previous).toContainText('显示最近完整快照')
  await expect(previous).toContainText('REST.Items.Read')
  await expect(previous).toContainText('350')
  await button(previous, '关闭').click()
  expect(writes).toEqual([])
})

test('服主开通新操作、演练守护和 RCON、文档、回执与遗物点', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await claim(page)
  await nav(page, '插件操作')
  const pick = page.getByLabel('选择在线角色')
  await pick.selectOption({ index: 2 })
  await page.getByLabel('科技 ID').fill('Technology_ElecBaton')
  await shot(page, 'plugin-tech')
  await button(page, '预览操作').click()
  let d = page.getByRole('dialog', { name: '核对管理命令' })
  await expect(d).toContainText('Technology_ElecBaton')
  await button(d, '确认执行').click()
  await proof(page)
  const receipt = page.getByRole('dialog', { name: '操作回执' })
  await expect(receipt).toContainText('科技变更 1 项')
  await button(receipt, '关闭').click()
  await nav(page, '插件操作')
  for (const [menu, needle] of [
    ['召唤', '帕鲁种类'],
    ['消息', '发送方式'],
    ['据点', '选择当前世界的据点'],
    ['IP 处置', '封禁历史'],
    ['重载', '重载插件配置'],
  ]) {
    await button(page, menu).click()
    await expect(page.locator('.content')).toContainText(needle)
    if (menu === '据点') {
      await page.getByLabel('选择当前世界的据点').selectOption({ index: 1 })
      await button(page, '预览操作').click()
      await expect(button(d, '确认执行')).toBeDisabled()
      await d.getByRole('checkbox').check()
      await expect(button(d, '确认执行')).toBeDisabled()
      await d.getByPlaceholder('请完整输入站点名称').fill('风栖岛 · 演练服')
      await expect(button(d, '确认执行')).toBeEnabled()
      await button(d, '返回修改').click()
    }
    await shot(page, 'plugin-' + menu)
  }
  await nav(page, '守护与配置')
  await expect(page.locator('.content')).toContainText('状态检查')
  await shot(page, 'guard')
  await button(page, 'RCON').click()
  await button(page, '执行查询').click()
  await expect(page.locator('pre')).toContainText('模拟结果')
  await page.getByLabel('选择操作').selectOption('settime')
  await page.getByLabel('小时 0–23 或 day、night').fill('day')
  await button(page, '预览命令').click()
  await expect(d).toContainText('day')
  await button(d, '返回修改').click()
  await shot(page, 'commands')
  await button(page, '插件配置').click()
  await page.getByLabel('logChat').check()
  await shot(page, 'configuration')
  await button(page, '预览保存').click()
  await expect(d).toContainText('Config.json')
  await d.getByRole('checkbox').check()
  await d.getByPlaceholder('请完整输入站点名称').fill('风栖岛 · 演练服')
  await button(d, '确认执行').click()
  await proof(page)
  await expect(receipt).toContainText('已保存演练文档')
  await button(receipt, '关闭').click()
  await nav(page, '守护与配置')
  await button(page, '插件配置').click()
  await expect(page.getByLabel('logChat')).toBeChecked()
  await button(page, '日志').click()
  await expect(page.locator('pre')).toContainText('演练日志')
  await shot(page, 'server-log')
  await nav(page, '物资发放')
  await page.locator('.pick input').nth(1).check()
  await button(page, '成长点数').click()
  await page.getByLabel('成长类型').selectOption('relic')
  await page.getByLabel('遗物类型').selectOption('MoveSpeed')
  await page.getByLabel('每人增加值').fill('2')
  await button(page, '加入清单').click()
  await button(page, '预览发放').click()
  d = page.getByRole('dialog', { name: '核对发放明细' })
  await expect(d).toContainText('移动速度')
  await button(d, '确认发放').click()
  await proof(page)
  await expect(receipt).toContainText('上游已确认')
})
test('手机新增页面和凭据权限自动勾选', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await claim(page)
  await nav(page, '插件操作')
  for (const tab of ['科技', '召唤', '消息', '据点', 'IP 处置', '重载']) {
    await button(page, tab).click()
    await shot(page, 'mobile-op-' + tab)
  }
  await nav(page, '守护与配置')
  for (const tab of ['运行保护', 'RCON', '插件配置', '日志']) {
    await button(page, tab).click()
    await shot(page, 'mobile-sys-' + tab)
  }
  await nav(page, '连接与权限')
  await button(page, '新建站点').click()
  await page.getByLabel('站点名称').fill('预览测试')
  await page.getByLabel('原版 REST 地址').fill('http://testgame:8212')
  await page.getByLabel('PalDefender REST 地址').fill('http://testgame:17993')
  await page.getByLabel('游戏管理员密码').fill('simulation-game')
  await page.getByLabel('插件读取令牌').fill('simulation-read')
  await expect(page.locator('.limits input:checked')).toHaveCount(2)
  await page.getByLabel('独立发放令牌').fill('simulation-grant')
  await expect(page.locator('.limits input:checked')).toHaveCount(10)
  await page.getByLabel('运营与处置令牌').fill('simulation-mod')
  await expect(page.locator('.limits input:checked')).toHaveCount(24)
  await shot(page, 'auto-owner')
  if (process.env.PC_SHOTS) {
    await page.setViewportSize({ width: 1250, height: 950 })
    await page
      .locator('section')
      .filter({ hasText: '连接凭据' })
      .screenshot({ path: join(process.env.PC_SHOTS, 'owner-access.png'), animations: 'disabled' })
    await page.setViewportSize({ width: 390, height: 844 })
  }
  await page.getByLabel('按凭据自动开通服主权限').uncheck()
  await button(page, '清空操作').click()
  await expect(page.locator('.limits input:checked')).toHaveCount(0)
})
