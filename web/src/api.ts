import { computed, reactive, ref } from 'vue'
import type { Boot, Catalog, Entry, Line, Page, Player, Proof, Server, Servers, Status } from './model'
import { kinds, rewards, now, relicNames } from './model'

export const base = new URL('./', window.location.href)
export const boot = ref<Boot>()
export const user = computed(() => boot.value?.user)
export const owner = computed(() => user.value?.role === 'owner')
export const access = computed(() => {
  const u = user.value
  if (!u || !u.active) return 'observer'
  if (u.role === 'owner') return u.role
  const server = site.value
  return server?.world && u.sites?.[server.id] === server.world ? u.role : 'observer'
})
export const info = ref<Servers>()
export const sites = computed(() => info.value?.servers || [])
export const activeID = ref('')
export const site = computed(() => sites.value.find((x) => x.id === activeID.value))
export const report = ref<Status>()
export const snap = computed(() => report.value?.snapshot)
export const players = computed(() => snap.value?.players || [])
export const ready = computed(() => players.value.filter((p) => !!p.ref && p.ready))
export const page = ref<Page>('home')
export const error = ref('')
const tasks = new Set<() => Promise<unknown>>()
const inFlight = ref(0)
export const loading = computed(() => inFlight.value > 0)
export const initProblem = ref('')
let sessionEpoch = 0
let initAttempt = 0
let lastStatus = 0
export const live = ref(false)
export const dataError = ref('')
export const catalog = ref<Catalog>()
export const tick = ref(now())
export const tabsOpen = ref(false)
export const selectedFrom = ref<string[]>([])
export const orderID = ref('')
export const sitePath = (id = activeID.value) => 'app/servers/' + id
export const can = (kind: string) =>
  access.value !== 'observer' &&
  !!site.value?.scopes.includes(kind) &&
  (owner.value || !!user.value?.abilities?.includes(kind))
export const canRead = computed(() => owner.value || access.value === 'operator')
export const canGrant = computed(() => owner.value || access.value === 'distributor')
export const locked = (k: string) =>
  !can(k) ||
  !!dataError.value ||
  !['尚未试发', '已有成功回执', '模拟可用'].includes(report.value?.capabilities[k] || '')
export const activeWorld = computed(() => site.value?.world || '')
export const categoryName = (e: Entry) => e?.category || '材料与其他'
export const entryMap = computed(() => new Map(catalog.value?.entries.map((e) => [e.type + '/' + e.id, e])))
export function nameFor(t: string, id?: string) {
  return entryMap.value.get(t + '/' + id)?.name || id || '未收录'
}
export function lineName(l: Line) {
  if (l.kind === 'relic') return '遗物点 · ' + (relicNames[l.id || ''] || l.id)
  if (!rewards.includes(l.kind)) return kinds[l.kind] || l.kind
  if (l.kind === 'egg') return nameFor('egg', l.id) + ' · ' + (l.file || nameFor('pal', l.species))
  if (l.kind === 'template') return l.file || kinds.template
  return l.id ? nameFor(l.kind, l.id) : kinds[l.kind] || l.kind
}
export function lineNote(l: Line) {
  const p = l.pos
  const extra = p
    ? [
        `坐标 (${p.x}, ${p.y}, ${p.z})`,
        p.uncapturable ? '不可捕捉' : '可捕捉',
        p.disableAI ? '停用 AI' : '',
        p.disableDamageMeter ? '隐藏伤害统计' : '',
        p.disableStatuses?.join('、'),
      ]
        .filter(Boolean)
        .join(' · ')
    : ''
  return [
    l.id,
    l.kind === 'summonPal' ? l.file : '',
    extra,
    l.level ? 'Lv.' + l.level : '',
    l.text,
    l.kind === 'egg' ? l.species : '',
  ]
    .filter(Boolean)
    .join(' · ')
}
export function playerHint(p: Player) {
  return [p.platform, p.hint, p.ref ? '#' + p.ref.slice(-6) : ''].filter(Boolean).join(' ')
}
export const flash = ref('')
let timer = 0
export function say(msg: string) {
  flash.value = msg
  window.clearTimeout(timer)
  timer = window.setTimeout(() => (flash.value = ''), 3800)
}
export function message(e: unknown): string {
  return e instanceof Error ? e.message : '请求未完成'
}
export class ApiError extends Error {
  constructor(
    public status: number,
    msg: string,
  ) {
    super(msg)
  }
}
export async function api<T = any>(path: string, body?: unknown): Promise<T> {
  const initialEpoch = sessionEpoch
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
    headers['X-CSRF-Token'] = boot.value?.session?.csrf || ''
  }
  const res = await fetch(new URL(path, base), {
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    method: body === undefined ? 'GET' : 'POST',
    credentials: 'same-origin',
    cache: 'no-store',
    redirect: 'error',
    signal: AbortSignal.timeout(28000),
  })
  if (initialEpoch !== sessionEpoch) throw new ApiError(401, '登录会话已变化')
  const recent = Number(res.headers.get('X-Verified-At'))
  if (recent && boot.value?.session) boot.value.session.recent = recent
  const data = await res.json().catch(() => {
    throw new ApiError(502, '响应无法解析，请检查面板地址')
  })
  if (initialEpoch !== sessionEpoch) throw new ApiError(401, '登录会话已变化')
  if (!res.ok) {
    if (res.status === 401 && user.value) clearSession()
    if (res.status === 428) auth.askCode = true
    throw new ApiError(res.status, data.error || '请求失败')
  }
  return data as T
}
export async function work(fn: () => Promise<unknown>) {
  if (tasks.has(fn)) return
  const epoch = generation
  tasks.add(fn)
  inFlight.value++
  error.value = ''
  try {
    await fn()
  } catch (e) {
    if (epoch === generation) {
      error.value = message(e)
      say(message(e))
    }
  } finally {
    tasks.delete(fn)
    inFlight.value--
  }
}
export async function init() {
  const attempt = ++initAttempt
  const epoch = sessionEpoch
  const previous = activeID.value
  try {
    const b = await api<Boot>('app/bootstrap')
    if (epoch !== sessionEpoch || attempt !== initAttempt) return
    if (!b.user) {
      if (user.value) clearSession()
      boot.value = b
      initProblem.value = ''
      return
    }
    const [list, dictionary] = await Promise.all([
      api<Servers>('app/servers'),
      b.user.role !== 'observer' ? api<Catalog>('app/catalog') : Promise.resolve(undefined),
    ])
    if (epoch !== sessionEpoch || attempt !== initAttempt) return
    boot.value = b
    info.value = list
    error.value = ''
    catalog.value = dictionary
    initProblem.value = ''
    const next =
      list.servers.find((s) => s.id === (activeID.value || previous)) ||
      list.servers.find((s) => s.active) ||
      list.servers[0]
    await choose(next?.id || '', false)
  } catch (e) {
    if (epoch === sessionEpoch && attempt === initAttempt) {
      initProblem.value = message(e)
      disconnect()
    }
  }
}
export async function loadCatalog() {
  const c = await api<Catalog>('app/catalog')
  if (user.value && access.value !== 'observer') catalog.value = c
}
export function go(p: Page) {
  page.value = p
  tabsOpen.value = false
  error.value = ''
  if (p !== 'grant') selectedFrom.value = []
  if (p !== 'history') orderID.value = ''
  window.scrollTo({ top: 0 })
}
export function toGrant(refs: string[]) {
  selectedFrom.value = refs
  go('grant')
}
export function toOrder(id: string) {
  orderID.value = id
  go('history')
}
export function clearSession() {
  sessionEpoch++
  initAttempt++
  initProblem.value = ''
  flash.value = ''
  disconnect()
  boot.value = boot.value ? { ...boot.value, user: undefined, session: undefined } : undefined
  info.value = undefined
  activeID.value = ''
  report.value = undefined
  catalog.value = undefined
  error.value = ''
  dataError.value = ''
  go('home')
  cancelAuth()
}
let stream: EventSource | undefined,
  fallback = 0,
  generation = 0,
  pending = 0
function disconnect() {
  generation++
  stream?.close()
  stream = undefined
  window.clearInterval(fallback)
  live.value = false
}
export async function loadSites(preferred = activeID.value) {
  const epoch = generation
  const list = await api<Servers>('app/servers')
  if (epoch !== generation || !user.value) return
  info.value = list
  const next =
    list.servers.find((s) => s.id === preferred) || list.servers.find((s) => s.active) || list.servers[0]
  await choose(next?.id || '', false)
}
export async function choose(id: string, resetPage = true) {
  disconnect()
  cancelAuth()
  orderID.value = ''
  selectedFrom.value = []
  report.value = undefined
  dataError.value = ''
  lastStatus = 0
  activeID.value = id
  if (resetPage) go('home')
  if (!site.value?.active) return
  const epoch = generation
  await refresh()
  if (epoch !== generation || !user.value) return
  stream = new EventSource(new URL(sitePath(id) + '/events', base))
  stream.onmessage = (e) => {
    if (epoch !== generation) return
    live.value = true
    if (Number(e.data) !== snap.value?.at || dataError.value) void refresh()
  }
  stream.onerror = () => {
    if (epoch === generation) live.value = false
  }
  stream.addEventListener('reset', () => {
    if (epoch === generation) {
      stream?.close()
      void init()
    }
  })
  fallback = window.setInterval(() => {
    if (!live.value || now() - lastStatus > 32) void refresh()
  }, 20000)
}
export async function refresh(force = false) {
  const epoch = generation,
    id = activeID.value,
    n = ++pending
  if (!id || !site.value?.active) return
  try {
    const res = await api<Status>(sitePath(id) + (force ? '/test' : '/status'), force ? {} : undefined)
    if (epoch !== generation || n !== pending) return
    report.value = res
    lastStatus = now()
    dataError.value = ''
    if (force) say('连接检查已完成')
  } catch (e) {
    if (epoch === generation && n === pending) dataError.value = message(e)
  }
}
export async function simulate(scenario: string) {
  const id = activeID.value,
    epoch = generation,
    n = ++pending
  const res = await api<Status>(sitePath(id) + '/simulate', { scenario })
  if (activeID.value === id && epoch === generation && n === pending) {
    report.value = res
    lastStatus = now()
    dataError.value = ''
    say('已切换演练场景')
  }
}
export async function signOut() {
  try {
    await api('app/logout', {})
  } catch {
    clearSession()
    error.value = '未确认服务端退出，请重新登录并撤销其他会话'
    return
  }
  clearSession()
}
export const auth = reactive({ open: false, askCode: false, title: '', message: '', error: '', busy: false })
let authFn: ((p: Proof) => Promise<void>) | undefined
export function verify(title: string, description: string, fn: (proof: Proof) => Promise<void>) {
  auth.title = title
  auth.message = description
  auth.error = ''
  auth.askCode = (boot.value?.session?.recent || 0) + 290 <= now()
  const currentSite = activeID.value,
    currentWorld = activeWorld.value,
    revision = site.value?.revision
  const currentSession = boot.value?.session?.id
  authFn = async (proof) => {
    if (
      currentSite !== activeID.value ||
      currentWorld !== activeWorld.value ||
      revision !== site.value?.revision ||
      currentSession !== boot.value?.session?.id
    )
      throw new Error('操作上下文已变化，请返回重新确认')
    await fn(proof)
  }
  auth.open = true
}
export function cancelAuth() {
  auth.open = false
  authFn = undefined
  auth.error = ''
}
export async function submitAuth(proof: Proof) {
  if (!authFn || auth.busy) return
  auth.busy = true
  auth.error = ''
  const fn = authFn
  try {
    await fn(proof)
    if (authFn === fn) cancelAuth()
  } catch (e) {
    auth.error = message(e)
  } finally {
    auth.busy = false
  }
}
export function emptySite(demo = false): Server {
  return {
    id: '',
    name: demo ? '风栖岛 · 演练服' : '',
    revision: 0,
    active: true,
    world: '',
    demo,
    paired: false,
    game: '',
    plugin: '',
    origin: '',
    private: false,
    has: {},
    limits: JSON.parse(JSON.stringify(info.value?.limits || {})),
    scopes: [],
    public: false,
    bulletin: '',
  }
}
export function startDemo() {
  verify('创建演练服', '使用内存中的虚拟玩家演练发放，所有请求都留在本面板。', async (proof) => {
    const created = await api<Server>('app/servers', { server: emptySite(true), proof })
    await loadSites(created.id)
    go('home')
  })
}
export const allowedTypes = computed(() => rewards.filter(can))
export function clipboard(text: string) {
  if (navigator.clipboard?.writeText)
    return navigator.clipboard
      .writeText(text)
      .then(() => say('已复制'))
      .catch(() => say('请选中文字手动复制'))
  const el = document.createElement('textarea')
  el.value = text
  const parent = document.querySelector('dialog[open]:last-of-type') || document.body
  el.style.position = 'fixed'
  el.style.opacity = '0'
  parent.appendChild(el)
  el.select()
  try {
    say(document.execCommand('copy') ? '已复制' : '请手动复制')
  } finally {
    el.remove()
  }
}
