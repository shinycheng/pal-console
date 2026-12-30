<script setup lang="ts">
import { computed, ref, onMounted, watch } from 'vue'
import {
  Activity,
  RefreshCw,
  ShieldCheck,
  TimerReset,
  HardDrive,
  ArrowRight,
  Terminal,
  Logs,
  FileCog,
  Plus,
} from '@lucide/vue'
import { work, loading, site, players, playerHint, locked, verify, go, clipboard, can } from './api'
import { controls, type Job } from './advanced'
import { stamp } from './model'
import Preview from './Preview.vue'
interface Guard {
  state: string
  age: number
  online: number
  fps: number
  at: number
  started?: number
  misses?: number
  restarts?: number
  tempAge?: number
  history?: { at: number; event: string; state: string; age: number }[]
}
interface Command {
  key: string
  command: string
  title: string
  group: string
  target?: string
  query: boolean
  fields: { label: string; kind: string; optional?: boolean }[]
}
interface Doc {
  category: string
  name: string
  revision?: string
  changed?: number
  bytes?: number
  data?: unknown
}
interface LogSet {
  files: Doc[]
  name?: string
  category?: string
  lines: string[]
}
const { order, read, preview } = controls()
const hasGuard = computed(() => site.value?.has?.guard)
const section = ref('guard')
const tabs = [
  ['guard', '运行保护', Activity],
  ['commands', 'RCON', Terminal],
  ['documents', '插件配置', FileCog],
  ['logs', '日志', Logs],
] as const
const states: Record<string, string> = {
  ready: '正常',
  incomplete: '数据不完整',
  starting: '正在启动',
  'world-unloaded': '世界已关闭',
  'world-mismatch': '世界不匹配',
  'save-stalled': '存档停滞',
  'save-missing': '世界文件缺失',
  blocked: '已暂停恢复',
  offline: '已退出',
  stopping: '正在停止',
}
const events: Record<string, string> = {
  'process-start': '启动游戏',
  probe: '状态检查',
  'world-unloaded-no-save': '世界不可用，跳过保存',
  'requested-stop': '收到停服请求',
  'signal-stop': '已发送停止信号',
  'save-not-confirmed': '保存未确认',
  'save-files-updated': '存档文件已更新',
  'save-recovered': '存档恢复',
  'shutdown-accepted': '游戏已接受停服',
  'restart-circuit-open': '已达重启上限',
  'rate-limit': '自动恢复已限流',
  'launch-blocked': '启动条件不满足',
  'skip-save-unverified': '跳过未确认的保存',
  'save-commit-unverified': '存档更新待核对',
  'waiting-for-save': '等待存档写完',
  'stop-save-unverified': '未能确认写盘结束，检查存储状态',
  'recovery-deferred': '检测到写盘变化，暂缓恢复',
}
const guard = ref<Guard>(),
  commands = ref<Command[]>([]),
  support = ref<Record<string, number>>({})
const command = ref('version'),
  args = ref<string[]>([]),
  who = ref(''),
  response = ref(''),
  responseSearch = ref('')
const spec = computed(() => commands.value.find((s) => s.key === command.value))
const grouped = computed(() => Array.from(new Set(commands.value.map((s) => s.group))))
const eligible = computed(() =>
  players.value.filter(
    (p) => p.ref && (p.ready || (spec.value?.target === 'known' && p.state === 'offline')),
  ),
)
const options: Record<string, string[]> = {
  mode: ['set', 'add', 'sub'],
  basefilter: ['empty', 'inactive', 'unused', 'all'],
}
const hints: Record<string, string> = {
  coord: '地图坐标，例 135.5',
  amount: '正整数',
  symbol: '游戏内 ID 或键名',
  palfilter: '例 ID Anubis Level>10',
  filename: '例 event_v1.json',
  containers: 'items、armor、weapons、keyitems、food、dropslot、all',
  items: 'Wood:5 Money:10',
  delta: '例 5 或 -2',
  ip: '单个公网 IPv4',
  limit: '1 至 999',
}
const printed = computed(() =>
  response.value
    .split('\n')
    .filter((x) => x.toLowerCase().includes(responseSearch.value.toLowerCase()))
    .join('\n'),
)
const fileNames: Record<string, string> = {
  config: '插件与白名单',
  templates: '帕鲁模板',
  summons: '召唤活动',
  rules: '导入规则',
}
const logTypes: Record<string, string> = {
  main: '插件主日志',
  rest: '接口',
  cheats: '反作弊',
  damage: '伤害',
  summonDamage: '召唤统计',
  network: '网络',
}
const docs = ref<Doc[]>([]),
  doc = ref<Doc>(),
  raw = ref(''),
  rawOriginal = ref(''),
  simple = ref(true),
  search = ref('')
function usableNumber(value: number) {
  return Number.isFinite(value) && (!Number.isInteger(value) || Number.isSafeInteger(value))
}
const documentBody = computed<unknown>(() => {
  try {
    return JSON.parse(raw.value, (_key, value: unknown) => {
      if (typeof value === 'number' && !usableNumber(value)) throw new Error('数值超出可表示范围')
      return value
    })
  } catch {
    return undefined
  }
})
const settings = computed<Record<string, unknown>>(() => {
  const value = documentBody.value
  return value && typeof value === 'object' && !Array.isArray(value) ? (value as Record<string, unknown>) : {}
})
const missingNumbers = ref(new Set<string>())
// A number is edited as text. Reformatting a partial value such as "-0."
// during input can drop a sign, a decimal point or a significant zero.
const numberDrafts = ref(new Map<string, string>())
const decimalText = /^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/
function numberInput(key: string, event: Event) {
  const text = (event.target as HTMLInputElement).value
  numberDrafts.value.set(key, text)
  const n = Number(text)
  const underflow = n === 0 && /[1-9]/.test(text.split(/[eE]/)[0])
  if (!decimalText.test(text) || !usableNumber(n) || underflow) {
    missingNumbers.value.add(key)
    return
  }
  missingNumbers.value.delete(key)
  editSetting(key, n)
}
function finishNumber(key: string) {
  if (!missingNumbers.value.has(key)) numberDrafts.value.delete(key)
}
watch(simple, (show) => {
  if (!show) numberDrafts.value.clear()
})
const valid = computed(() => {
  if (doc.value?.category === 'config' && doc.value.name === 'WhiteList.json')
    return Array.isArray(documentBody.value)
  return Object.keys(settings.value).length > 0
})
const validName = computed(() => {
  const file = doc.value
  if (!file?.name.trim()) return false
  if (file.category === 'config') return file.name === 'Config.json' || file.name === 'WhiteList.json'
  return /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}\.json$/.test(file.name)
})
const dirty = computed(
  () => doc.value?.revision === 'new' || raw.value !== rawOriginal.value || missingNumbers.value.size > 0,
)
const keys = computed(() =>
  Object.keys(settings.value).filter((k) =>
    (k + ' ' + (zh[k] || '')).toLowerCase().includes(search.value.toLowerCase()),
  ),
)
const zh: Record<string, string> = {
  version: '插件版本',
  MOTD: '欢迎信息',
  useWhitelist: '启用入服白名单',
  logChat: '聊天日志',
  logRCON: '远程管理日志',
  logPlayerIP: '玩家来源日志',
  savePlayerIPs: '保存玩家地址',
  adminAutoLogin: '自动登录管理员',
  allowAdminCheats: '管理员特殊指令',
  useAdminWhitelist: '限制管理员来源',
  adminIPs: '允许的管理员来源',
  adminCheats: '管理员指令',
  staminaCheatDetectionEnabled: '耐力检测',
  damageCheatDetectionEnabled: '伤害检测',
  damageCheatDetectionTolerancePercent: '伤害容差',
  PalWebhooks: '消息推送',
  antiVacuumEnabled: '远程拾取防护',
  flyDetectionEnabled: '飞行检测',
  itemDupeDetectionEnabled: '复制物品检测',
  banlist: '封禁',
  shouldBanCheaters: '自动封禁',
  shouldWarnCheaters: '作弊警告',
  shouldKickCheaters: '自动踢出',
  shouldIPBanCheaters: '自动封禁来源 IP',
  bannedChatWords: '聊天过滤',
  bannedNames: '禁止名称',
  bannedTechnologies: '禁用科技',
  chatMessageMaxLen: '聊天字数',
  RCONbase64: 'RCON 编码',
  logPlayerLogins: '登录日志',
  logPlayerDeaths: '死亡日志',
  logPlayerDamage: '玩家伤害日志',
  logFleaMarket: '市场日志',
  logAllDamage: '全部伤害日志',
  logPlayerSummons: '召唤日志',
}
const log = ref<LogSet>(),
  filter = ref(''),
  warnings = ref(false)
const visibleLines = computed(() =>
  (log.value?.lines || []).filter(
    (l) =>
      (!warnings.value || /warn|error|fail|critical|exception|fatal/i.test(l)) &&
      l.toLowerCase().includes(filter.value.toLowerCase()),
  ),
)
const currentLog = computed(() => (log.value?.name ? log.value.category + '/' + log.value.name : ''))
let seq = 0
let editEpoch = 0
function recordEdit() {
  editEpoch++
}
function clearResponse() {
  response.value = ''
  responseSearch.value = ''
}
function clearOutput() {
  args.value = (spec.value?.fields || []).map((f) => options[f.kind]?.[0] ?? '')
  who.value = ''
  clearResponse()
}
watch(command, clearOutput)
watch(who, clearResponse)
watch(eligible, (list) => {
  if (who.value && !list.some((p) => p.ref === who.value)) who.value = ''
})
async function refresh() {
  if (!hasGuard.value) return
  const key = section.value
  const run = ++seq
  const version = editEpoch
  if (key === 'guard') {
    const data = await read<Guard>({ action: 'status' })
    if (run === seq) guard.value = data
  }
  if (key === 'commands') {
    const data = await read<{ commands: Command[]; supported: Record<string, number> }>({
      action: 'commands',
    })
    if (run !== seq) return
    commands.value = data.commands
    support.value = data.supported
    if (!spec.value) command.value = data.commands[0]?.key || ''
    clearOutput()
  }
  if (key === 'documents') {
    const data = await read<Doc[]>({ action: 'documents' })
    if (run !== seq) return
    docs.value = data
    if (dirty.value || version !== editEpoch) return
    const previous = doc.value
    const current = docs.value.find((f) => f.category === previous?.category && f.name === previous.name)
    const first = current || docs.value.find((f) => f.name === 'Config.json' && f.category === 'config')
    if (first) await open(first)
    else doc.value = undefined
  }
  if (key === 'logs') await getLog(currentLog.value || 'main/')
}
function choose(k: string) {
  if (section.value === k) return
  section.value = k
  clearResponse()
  void work(refresh)
}
async function execute() {
  const current = spec.value
  if (!current) return
  const ref = who.value
  clearResponse()
  const job = { action: 'rcon', name: current.key, args: [...args.value] }
  if (!current.query) {
    await preview({ kind: 'rcon', amount: 1 }, ref ? [ref] : [], { job })
    return
  }
  async function fetchIt(proof?: unknown) {
    const data = await read<{ output: string }>(job, ref, proof)
    if (command.value === job.name && ref === who.value && section.value === 'commands')
      response.value = data.output
  }
  if (job.name === 'getip') verify('查看玩家来源', '仅供服主核对当前会话中的连接来源，请勿公开。', fetchIt)
  else await fetchIt()
}
function editSetting(key: string, value: unknown) {
  raw.value = JSON.stringify({ ...settings.value, [key]: value }, null, 2)
}
function fieldInput(key: string, evt: Event) {
  const input = evt.target as HTMLInputElement
  if (input.type === 'checkbox') editSetting(key, input.checked)
  else editSetting(key, input.value)
}
function confirmLeave() {
  return !dirty.value || window.confirm('当前修改还没有提交，确定放弃修改吗？')
}
async function open(f: Doc) {
  if (!confirmLeave()) return
  const token = ++seq
  const before = editEpoch
  const current = await read<Doc>({ action: 'document', category: f.category, name: f.name })
  if (token !== seq || editEpoch !== before) return
  missingNumbers.value.clear()
  numberDrafts.value.clear()
  doc.value = current
  raw.value = rawOriginal.value = JSON.stringify(current.data, null, 2)
  simple.value = current.category === 'config' && current.name === 'Config.json'
  search.value = ''
}
function create() {
  if (!confirmLeave()) return
  ++seq
  missingNumbers.value.clear()
  numberDrafts.value.clear()
  doc.value = { name: '', category: 'templates', revision: 'new' }
  rawOriginal.value = ''
  raw.value = '{}'
  simple.value = false
}
async function save() {
  if (
    !doc.value ||
    !validName.value ||
    !valid.value ||
    missingNumbers.value.size ||
    !dirty.value ||
    locked('config')
  )
    return
  const c = doc.value
  const job: Job = {
    action: 'write',
    category: c.category,
    name: c.name,
    revision: c.revision,
    data: documentBody.value,
  }
  await preview({ kind: 'config', amount: 1 }, [], { job })
}
async function getLog(path: string) {
  const [category, name] = path.split('/')
  const token = ++seq
  const data = await read<LogSet>({ action: 'logs', category: category || 'main', name: name || '' })
  if (token === seq) log.value = data
}
onMounted(() => void work(refresh))
</script>
<template>
  <div class="stack roomy">
    <div class="heading">
      <div>
        <h2>守护与配置</h2>
        <small>{{ site?.name }} · 仅服主可见</small>
      </div>
      <button v-if="hasGuard" :disabled="loading" @click="work(refresh)">
        <RefreshCw :class="{ spin: loading }" />
        刷新本页
      </button>
    </div>
    <div v-if="!hasGuard" class="card pad stack">
      <h2>未连接本机守护程序</h2>
      <p>
        在游戏主机启用 Pal Guard 并共享专用管理套接字后，才能查看运行事件、执行受控 RCON 命令和管理插件文件。
      </p>
      <button @click="go('servers')">
        查看站点
        <ArrowRight />
      </button>
    </div>
    <template v-else>
      <nav class="pc-switches" aria-label="主机管理">
        <button
          v-for="[key, title, icon] in tabs"
          :key="key"
          :class="{ selected: section === key }"
          :disabled="
            key === 'commands' ? !can('rcon') : ['documents', 'logs'].includes(key) && !can('config')
          "
          @click="choose(key)"
        >
          <component :is="icon" />
          {{ title }}
        </button>
      </nav>
      <template v-if="section === 'guard'">
        <div class="stats" v-if="guard">
          <section class="card metric">
            <div>
              游戏世界
              <ShieldCheck />
            </div>
            <strong class="pc-word">{{ states[guard.state] || guard.state }}</strong>
            <small>检查于 {{ stamp(guard.at) }}</small>
          </section>
          <section class="card metric">
            <div>
              上次保存
              <HardDrive />
            </div>
            <strong>
              {{ guard.age }}
              <em>秒</em>
            </strong>
            <small>检测时距上次完整写入</small>
          </section>
          <section class="card metric">
            <div>
              服务器帧率
              <Activity />
            </div>
            <strong>
              {{ guard.fps || '—' }}
              <em>FPS</em>
            </strong>
            <small>连续异常 {{ guard.misses || 0 }} 次</small>
          </section>
          <section class="card metric">
            <div>
              自动恢复
              <TimerReset />
            </div>
            <strong>
              {{ guard.restarts || 0 }}
              <em>次</em>
            </strong>
            <small>本次守护进程运行期间</small>
          </section>
        </div>
        <section class="card pad stack">
          <div class="heading">
            <h2>运行事件</h2>
            <span class="muted text-sm">最近 96 条</span>
          </div>
          <p v-if="!guard" class="muted">{{ loading ? '正在读取…' : '请刷新重试' }}</p>
          <div class="split-line" v-for="(h, i) in (guard?.history || []).slice().reverse()" :key="i">
            <div class="grow wrap">
              <b>{{ events[h.event] || h.event }}</b>
              <small>{{ stamp(h.at, true) }} · 存档间隔 {{ h.age }} 秒</small>
            </div>
            <span class="pill" :class="h.state === 'ready' ? 'good' : 'neutral'">
              {{ states[h.state] || h.state }}
            </span>
          </div>
        </section>
        <p class="muted text-sm">
          每 30
          秒检查一次，前两分钟为启动宽限期。连续三次确认世界关闭、没有玩家且存档停止更新时，跳过保存并恢复游戏。30
          分钟最多自动重启两次。接口偶发超时不触发重启。
        </p>
      </template>
      <template v-if="section === 'commands'">
        <div class="columns">
          <form class="card pad stack" @submit.prevent="work(execute)">
            <div class="heading">
              <h2>受控 RCON</h2>
              <small>{{ commands.length }} 个操作表单</small>
            </div>
            <label>
              选择操作
              <select v-model="command" required>
                <optgroup v-for="group in grouped" :key="group" :label="group">
                  <option v-for="x in commands.filter((c) => c.group === group)" :value="x.key" :key="x.key">
                    {{ x.title }} · {{ x.command }}
                  </option>
                </optgroup>
              </select>
            </label>
            <template v-if="spec">
              <label v-if="spec.target">
                目标角色
                <select required v-model="who">
                  <option value="">请选择</option>
                  <option v-for="p in eligible" :key="p.ref" :value="p.ref">
                    {{ p.name }} · {{ playerHint(p) }}
                  </option>
                </select>
              </label>
              <label v-for="(f, i) in spec.fields" :key="spec.key + i">
                {{ f.label }}{{ f.optional ? '（可选）' : '' }}
                <select v-if="options[f.kind]" v-model="args[i]">
                  <option v-for="o in options[f.kind]" :key="o" :value="o">{{ o }}</option>
                </select>
                <input
                  v-else
                  v-model.trim="args[i]"
                  maxlength="440"
                  :required="!f.optional"
                  :placeholder="hints[f.kind] || f.label"
                  autocomplete="off"
                />
              </label>
              <p v-if="!spec.query" class="callout warn">
                此命令将修改当前游戏或写入游戏端文件。执行后需核对实际结果，不能自动撤销。
              </p>
              <button class="primary" :disabled="loading || (!spec.query && locked('rcon'))">
                {{ spec.query ? '执行查询' : '预览命令' }}
                <ArrowRight />
              </button>
            </template>
          </form>
          <div class="stack">
            <section class="card pad stack">
              <h2>命令说明</h2>
              <b>{{ spec?.title }}</b>
              <code>{{ spec?.command }}</code>
              <small>
                根据当前插件实际提供的命令生成表单。物资、封禁、消息等功能使用对应的专用页面。需要操作者角色的指令仍需在游戏内执行。
              </small>
              <button @click="go('plugin')">
                插件操作
                <ArrowRight />
              </button>
              <button @click="go('grant')">
                物资发放
                <ArrowRight />
              </button>
            </section>
          </div>
        </div>
        <section class="card pad stack" v-if="response">
          <div class="heading">
            <h2>本次查询结果</h2>
            <button @click="clearResponse">清除</button>
          </div>
          <input
            aria-label="筛选查询结果"
            v-if="response.length > 500"
            v-model="responseSearch"
            placeholder="筛选结果"
          />
          <pre class="pc-log">{{ printed }}</pre>
        </section>
        <details class="card pad">
          <summary>服务器报告的命令（{{ Object.keys(support).length }}）</summary>
          <div class="chips">
            <code class="pill neutral" v-for="k in Object.keys(support)" :key="k">{{ k }}</code>
          </div>
        </details>
      </template>
      <template v-if="section === 'documents'">
        <div class="pc-files">
          <section class="card pad stack">
            <div class="heading">
              <h2>游戏端文件</h2>
              <button @click="create">
                <Plus />
                新建
              </button>
            </div>
            <div class="stack tight" v-for="(label, k) in fileNames" :key="k">
              <small>{{ label }}</small>
              <button
                class="pc-file"
                v-for="d in docs.filter((c) => c.category === k)"
                :key="d.name"
                :class="{ selected: doc?.category === k && doc?.name === d.name }"
                @click="work(() => open(d))"
              >
                {{ d.name }}
              </button>
            </div>
            <p class="muted text-sm">令牌和服务端密码不在此处显示。白名单为空时不能开启白名单入服。</p>
          </section>
          <form
            v-if="doc"
            class="card pad stack"
            @input.capture="recordEdit"
            @change.capture="recordEdit"
            @submit.prevent="work(save)"
          >
            <div class="heading">
              <h2 class="wrap">{{ doc.name || '新建插件文档' }}</h2>
              <button
                type="button"
                v-if="doc.category === 'config' && doc.name === 'Config.json'"
                :disabled="!!missingNumbers.size || (!simple && !valid)"
                @click="simple = !simple"
              >
                {{ simple ? '编辑 JSON' : '表单模式' }}
              </button>
            </div>
            <template v-if="doc.revision === 'new' && doc.category !== 'config'">
              <label>
                文件类型
                <select v-model="doc.category">
                  <option value="templates">帕鲁模板</option>
                  <option value="summons">召唤活动</option>
                  <option value="rules">导入规则</option>
                </select>
              </label>
              <label>
                新文件名
                <input v-model.trim="doc.name" required maxlength="69" placeholder="starter_v1.json" />
                <small v-if="!validName">
                  请以字母或数字开头，仅用英文字母、数字、下划线或连字符，文件名以 .json 结尾。
                </small>
              </label>
            </template>
            <template v-if="simple && valid">
              <input v-model="search" placeholder="搜索中文名或配置键" aria-label="筛选插件设置" />
              <div class="pc-config">
                <div class="pc-field" v-for="k in keys" :key="k">
                  <div>
                    <b>{{ zh[k] || k }}</b>
                    <small v-if="zh[k]">{{ k }}</small>
                  </div>
                  <input
                    v-if="typeof settings[k] === 'boolean'"
                    type="checkbox"
                    :aria-label="k"
                    :checked="Boolean(settings[k])"
                    @input="fieldInput(k, $event)"
                  />
                  <input
                    v-else-if="typeof settings[k] === 'number'"
                    :aria-label="k"
                    type="text"
                    inputmode="decimal"
                    autocomplete="off"
                    spellcheck="false"
                    required
                    :aria-invalid="missingNumbers.has(k)"
                    :value="numberDrafts.get(k) ?? settings[k]"
                    @input="numberInput(k, $event)"
                    @blur="finishNumber(k)"
                  />
                  <input
                    v-else-if="typeof settings[k] === 'string'"
                    :aria-label="k"
                    :disabled="k === 'version'"
                    :value="settings[k]"
                    @input="fieldInput(k, $event)"
                  />
                  <button v-else type="button" :disabled="!!missingNumbers.size" @click="simple = false">
                    在 JSON 中编辑
                  </button>
                </div>
              </div>
            </template>
            <label v-else>
              JSON 内容
              <textarea
                class="pc-code"
                aria-label="配置 JSON"
                v-model="raw"
                spellcheck="false"
                rows="22"
                required
              />
            </label>
            <small>
              保存前将核对文件版本。带有 __PAL_KEEP_PRIVATE__
              的值在保存时保留原值。保存配置或白名单后，可到「插件操作」重载。
            </small>
            <p class="callout warn" v-if="!valid">
              请检查 JSON 语法和数值范围。入服白名单需为数组，其他文档需为非空对象。
            </p>
            <p class="callout warn" v-if="missingNumbers.size">
              数值不能为空或无效，请检查 {{ [...missingNumbers].join('、') }}。
            </p>
            <div class="row">
              <button type="button" @click="go('plugin')">插件操作</button>
              <button
                class="primary"
                :disabled="
                  !validName || !valid || !dirty || !!missingNumbers.size || locked('config') || loading
                "
              >
                预览保存
                <ArrowRight />
              </button>
            </div>
          </form>
        </div>
      </template>
      <section v-if="section === 'logs'" class="card pad stack">
        <div class="heading">
          <h2>PalDefender 日志</h2>
          <small>最近 240 行，已过滤敏感字段</small>
        </div>
        <label>
          选择日志
          <select
            :value="currentLog"
            @change="work(() => getLog(($event.target as HTMLSelectElement).value))"
          >
            <option v-for="d in log?.files" :key="d.category + d.name" :value="d.category + '/' + d.name">
              {{ logTypes[d.category] || d.category }} · {{ d.name }}
            </option>
          </select>
        </label>
        <div class="row">
          <input class="grow" aria-label="筛选日志" v-model="filter" placeholder="输入关键词" />
          <label class="check">
            <input type="checkbox" v-model="warnings" />
            仅警告和错误
          </label>
        </div>
        <pre class="pc-log">{{ visibleLines.join('\n') || '没有匹配的日志' }}</pre>
        <button type="button" v-if="visibleLines.length" @click="clipboard(visibleLines.join('\n'))">
          复制筛选结果
        </button>
      </section>
      <Preview v-if="order" :order="order" @close="order = undefined" />
    </template>
  </div>
</template>
