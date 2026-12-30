export type Role = 'owner' | 'observer' | 'operator' | 'distributor'
export interface User {
  name: string
  role: Role
  active: boolean
  revision: number
  sites: Record<string, string>
  abilities: string[]
}
export interface Session {
  id: string
  csrf: string
  created: number
  expires: number
  recent: number
}
export interface Boot {
  user?: User
  session?: Session
  initialized: boolean
  version: string
  mode: string
  publicHTTP: boolean
  readAPI: boolean
  simulationOnly: boolean
}
export interface Proof {
  password: string
  code: string
}
export interface Limit {
  once: number
  player: number
  actor: number
  site: number
  item: number
}
export interface Server {
  id: string
  revision: number
  name: string
  demo: boolean
  active: boolean
  game: string
  plugin: string
  origin: string
  private: boolean
  world: string
  paired: boolean
  has: Record<string, boolean>
  scopes: string[]
  limits: Record<string, Limit>
  public: boolean
  bulletin: string
}
export interface Servers {
  servers: Server[]
  limits: Server['limits']
  permissions: Record<string, string>
  guardGame?: string
  channels?: string[]
  relics?: string[]
  details: Record<string, string>
  catalog: string
  gameVersion: string
  pluginVersion: string
}
export interface Player {
  ref?: string
  name: string
  platform: string
  hint?: string
  guild?: string
  state: string
  ready: boolean
  level: number
  ping: number
  seen: number
}
export interface Metrics {
  currentplayernum: number | null
  maxplayernum: number | null
  serverfps: number | null
  serverfpsaverage: number
  serverframetime: number
  days: number
  uptime: number
  basecampnum: number
}
export interface Snapshot {
  at: number
  revision: number
  world: string
  name: string
  game: string
  plugin: string
  metrics: Metrics
  codes: Record<string, string>
  checks: Record<string, string>
  success: Record<string, number>
  players: Player[]
  count: number | null
  pluginOnline: number | null
  disagree: boolean
  gameSupported: boolean
  pluginSupported: boolean
}
export interface Status {
  snapshot: Snapshot
  scenario?: string
  drift: boolean
  series: { at: number; online: number; fps: number; frame: number }[]
  capabilities: Record<string, string>
  unresolved: number
}
export interface Entry {
  type: string
  id: string
  name: string
  category: string
  alias: string
}
export interface Catalog {
  entries: Entry[]
  version: string
  favorites: string[]
  recent: string[]
}
export interface Line {
  pos?: {
    x: number
    y: number
    z: number
    uncapturable?: boolean
    disableAI?: boolean
    disableDamageMeter?: boolean
    disableStatuses?: string[]
  }
  kind: string
  id?: string
  amount: number
  level?: number
  species?: string
  file?: string
  text?: string
}
export interface PalDraft {
  PalID: string
  Level: number
  Gender: string
  Nickname: string
  Shiny: boolean
  Passives: string[]
  PartnerSkillLevel: number
}
export interface Resource {
  kind: 'template' | 'bundle'
  label: string
  desc: string
  version: number
  enabled: boolean
  lines?: Line[]
  draft?: PalDraft
  created: number
}
export interface Target {
  ref: string
  name: string
  hint: string
  skip: boolean
}
export interface Payload {
  siteName: string
  targets: Target[]
  lines: Line[]
  totals: number[]
  templates: Record<string, number>
  bundle?: string
  version?: number
  catalog: string
  repeat: boolean
  mode: string
  demo: boolean
}
export interface Receipt {
  id: string
  ref: string
  line: Line
  state: string
  reason: string
  sent: number
  completed: number
  evidence?: string
}
export interface Order {
  id: string
  site: string
  world: string
  actor: string
  business: string
  payload: Payload
  created: number
  expires: number
  confirmed: number
  state: string
  result: string
  receipts?: Receipt[]
  counts: Record<string, number>
  revision: number
  fingerprint: string
}
export interface Draft {
  refs: string[]
  lines: Line[]
  bundle?: string
  version?: number
}
export type Pos = { x: number; y: number }
export interface Row {
  group: string
  name: string
  id?: string
  count?: number
  note?: string
  attributes?: Record<string, string>
}
export interface Detail {
  data?: {
    rows: Row[]
    sections?: Record<string, Record<string, string> | null>
    values?: Record<string, number>
    position?: Pos
  }
  timeline?: { at: number; event: string }[]
  at?: number
  stale?: boolean
  error?: string
  permission?: string
  expired?: boolean
}
export interface Guild {
  ref: string
  guild: {
    name: string
    level: number
    member_count: number
    admin: { name: string }
    camps: { id?: string; map_pos: Pos; level: number; state?: string; pals?: Row[]; buildings?: string }[]
    items?: Record<string, string>
    expeditions?: Record<string, string>
    laboratory?: Record<string, string>
    members?: { player_name: string; status: string }[]
  }
}
export interface Block {
  ref: string
  platform: string
  hint: string
  at: number
}
export interface Plan {
  id: string
  kind: string
  text: string
  zone: string
  clock: string
  until: number
  next: number
  enabled: boolean
  last: string
}
export type Page =
  | 'home'
  | 'players'
  | 'grant'
  | 'history'
  | 'assets'
  | 'guilds'
  | 'operations'
  | 'plugin'
  | 'system'
  | 'servers'
  | 'users'
  | 'audit'
  | 'profile'
export const roles: Record<Role, string> = {
  owner: '服主',
  observer: '观察员',
  operator: '受托管理员',
  distributor: '发放员',
}
export const kinds: Record<string, string> = {
  item: '物品',
  pal: '普通帕鲁',
  template: '模板帕鲁',
  egg: '帕鲁蛋',
  exp: '经验值',
  tech: '科技点',
  ancient: '古代科技点',
  announce: '发送公告',
  save: '保存世界',
  kick: '踢出玩家',
  ban: '封禁账号',
  unban: '解除封禁',
  relic: '遗物点',
  learntech: '学习科技',
  forgettech: '遗忘科技',
  summonPal: '召唤帕鲁',
  summonNPC: '召唤 NPC',
  deletebase: '删除据点',
  banip: '封禁 IP',
  unbanip: '解除 IP 封禁',
  message: '定向消息',
  broadcast: '插件广播',
  alert: '全服警报',
  reload: '重载插件配置',
  rcon: '受控 RCON',
  config: '插件配置与日志',
}
export const rewards = ['item', 'pal', 'template', 'egg', 'exp', 'tech', 'ancient', 'relic']
export const relicNames: Record<string, string> = {
  CapturePower: '捕捉力',
  HungerReduction: '饥饿减缓',
  SwimSpeed: '游泳速度',
  FoodDecayReduction: '食物腐败减缓',
  JumpPower: '跳跃力',
  GliderSpeed: '滑翔速度',
  ClimbSpeed: '攀爬速度',
  StatusAilmentResist: '异常状态抗性',
  StaminaReduction: '耐力消耗降低',
  SphereHoming: '帕鲁球追踪',
  ExpBonus: '经验加成',
  RainbowPassiveRate: '彩色被动出现率',
  MoveSpeed: '移动速度',
}
export const danger = ['deletebase', 'forgettech', 'banip', 'unbanip', 'reload', 'config', 'rcon']
export const states: Record<string, string> = {
  preview: '待确认',
  expired: '已过期',
  queued: '等待中',
  running: '执行中',
  paused: '已暂停',
  closed: '已结束',
  sending: '发送中',
  ok: '已确认',
  unknown: '待核实',
  skipped: '已跳过',
  rejected: '已拒绝',
  partial: '部分完成',
}
export const presence: Record<string, string> = {
  online: '在线',
  offline: '离线',
  pending: '未就绪',
  ambiguous: '身份冲突',
  unknown: '状态未知',
}
export const scenarios: Record<string, string> = {
  normal: '正常 · 5 人在线',
  empty: '空服',
  offline: '同名玩家离线',
  join: '新玩家加入',
  unready: '角色未就绪',
  wrongid: '身份不符',
  badgame: '原版不可用',
  badplugin: '插件不可用',
  denied: '写入权限不足',
  origin: '来源被拒',
  badversion: '未知插件版本',
  partial: '第二位玩家容量不足',
  capacity: '库存不足',
  lost: '回执丢失',
  badcount: '回执数量不符',
  disconnect: '两端断线',
  otherworld: '世界变化',
}
export function stamp(t?: number, full = false) {
  if (!t) return '—'
  return new Date(t * 1000).toLocaleString('zh-CN', {
    year: full ? 'numeric' : undefined,
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  })
}
export const clock = (t?: number) =>
  t ? new Date(t * 1000).toLocaleTimeString('zh-CN', { hour12: false }) : '—'
export function duration(t: number) {
  return t
    ? (t >= 86400 ? Math.floor(t / 86400) + ' 天 ' : '') +
        Math.floor((t % 86400) / 3600) +
        ' 时 ' +
        Math.floor((t % 3600) / 60) +
        ' 分'
    : '—'
}
export function tone(k: string) {
  return (
    (
      {
        ok: 'good',
        online: 'good',
        rejected: 'bad',
        unknown: 'warn',
        running: 'info',
        partial: 'warn',
        ambiguous: 'bad',
        paused: 'warn',
        pending: 'warn',
      } as Record<string, string>
    )[k] || 'neutral'
  )
}
export const copy = <T>(v: T): T => JSON.parse(JSON.stringify(v))
export function randomID() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (v) => v.toString(16).padStart(2, '0')).join(
    '',
  )
}
export function fmt(n?: number | null) {
  return n == null ? '—' : n.toLocaleString('zh-CN')
}
export const now = () => Math.floor(Date.now() / 1000)
