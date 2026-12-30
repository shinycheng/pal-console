<script setup lang="ts">
import { computed, ref, reactive, watch } from 'vue'
import { ArrowRight, ShieldAlert, RefreshCw, Check, Search } from '@lucide/vue'
import {
  site,
  api,
  ready,
  auth,
  cancelAuth,
  playerHint,
  locked,
  catalog,
  sitePath,
  work,
  loading,
  report,
  go,
} from './api'
import { type Resource, type Line, type Guild, kinds, stamp } from './model'
import { controls } from './advanced'
import Preview from './Preview.vue'
const { order, preview } = controls()
const tabs = [
  ['科技', ['learntech', 'forgettech']],
  ['召唤', ['summonPal', 'summonNPC']],
  ['消息', ['message', 'broadcast', 'alert']],
  ['据点', ['deletebase']],
  ['IP 处置', ['banip', 'unbanip']],
  ['重载', ['reload']],
] as const
const tab = ref(0)
const kind = ref<string>('learntech')
const label = () => kinds[kind.value] || kind.value
const choices = computed(() => tabs[tab.value][1])
const ids = ref(''),
  all = ref(false),
  target = ref(''),
  selected = ref<string[]>([]),
  text = ref(''),
  channel = ref('PlayerChat')
const channels: Record<string, string> = {
  PlayerChat: '玩家聊天',
  PlayerGlobalChat: '全局频道',
  PlayerGuildChat: '公会频道',
  PlayerLogNormal: '普通通知',
  PlayerLogImportant: '重要通知',
  PlayerLogVeryImportant: '紧急通知',
}
const coords = reactive({
  x: 0,
  y: 0,
  z: 0,
  uncapturable: false,
  disableAI: false,
  disableDamageMeter: false,
})
const template = ref(false),
  file = ref(''),
  level = ref(1),
  statuses = ref(''),
  npc = ref(''),
  species = ref('SheepBall')
const library = ref<Resource[]>([])
const pals = computed(() => catalog.value?.entries?.filter((p) => p.type === 'pal') || [])
const templates = computed(() => library.value.filter((f) => f.enabled && f.kind === 'template'))
const ip = ref('')
const groups = ref<Guild[]>([]),
  camp = ref('')
const camps = computed(() =>
  groups.value.flatMap((g) =>
    (g.guild.camps || []).filter((c) => !!c.id).map((c) => ({ ...c, guild: g.guild.name })),
  ),
)
const base = computed(() => camps.value.find((c) => c.id === camp.value))
const needsOne = computed(() => ['learntech', 'forgettech'].includes(kind.value))
const needsMany = computed(() => kind.value === 'message')
const spawn = computed(() => ['summonPal', 'summonNPC'].includes(kind.value))
const isPal = computed(() => kind.value === 'summonPal')
const isIP = computed(() => ['banip', 'unbanip'].includes(kind.value))
const techList = computed(() => ids.value.split(/[,，\s]+/).filter(Boolean))
const validInput = computed(() => {
  if (needsOne.value) return !!target.value && (all.value || techList.value.length > 0)
  if (tab.value === 2) return !!text.value.trim() && (!needsMany.value || !!selected.value.length)
  if (isIP.value) return !!text.value.trim() && !!ip.value.trim()
  if (isPal.value && template.value) return !locked('template') && !!file.value
  if (kind.value === 'summonNPC') return !!npc.value.trim()
  return kind.value !== 'deletebase' || !!base.value
})
const canSend = computed(
  () => !locked(kind.value) && !!site.value?.paired && !loading.value && validInput.value,
)
const lostTargets = ref(false)
watch(ready, (players) => {
  const online = new Set(players.map((p) => p.ref))
  const next = selected.value.filter((ref) => online.has(ref))
  if ((!target.value || online.has(target.value)) && next.length === selected.value.length) return
  if (!online.has(target.value)) target.value = ''
  selected.value = next
  lostTargets.value = true
  if (order.value && !auth.busy) {
    order.value = undefined
    cancelAuth()
  }
})
const status = computed(() => report.value?.capabilities[kind.value] || '请先测试连接')
interface Ban {
  type: string
  active: boolean
  at: number
  until: number
  hint: string
  issuer: string
  platform: string
  reason: string
  revoked: string
}
const history = ref<Ban[]>(),
  query = reactive<Record<string, string>>({
    q: '',
    active: '',
    entryType: '',
    ip: '',
    userId: '',
    reason: '',
    issuerType: '',
    issuerIP: '',
    issuerName: '',
  })
async function lookup() {
  const result = await api<Ban[]>(sitePath() + '/ban-history', { world: site.value?.world, filters: query })
  history.value = result
}
async function loadCamps() {
  const gs = await api<{ list: Guild[] }>(sitePath() + '/guilds')
  groups.value = gs.list
  camp.value = ''
}
watch(tab, (t) => {
  kind.value = tabs[t][1][0]
  selected.value = []
  target.value = ''
  text.value = ''
  ip.value = ''
  ids.value = ''
  all.value = false
  if (t === 1)
    void work(async () => {
      library.value = await api<Resource[]>(sitePath() + '/library')
    })
  if (t === 3) void work(loadCamps)
  if (t === 4) void work(lookup)
})
watch(kind, () => {
  lostTargets.value = false
  all.value = false
  selected.value = []
  target.value = ''
  text.value = ''
  template.value = false
  ip.value = ''
  file.value = ''
  statuses.value = ''
  coords.disableDamageMeter = false
})
async function submit() {
  if (!validInput.value || locked(kind.value)) throw new Error('请先核对权限、在线角色和必填内容')
  const line: Line = { kind: kind.value, amount: 1 }
  const refs = needsOne.value ? [target.value] : needsMany.value ? [...selected.value] : []
  if (needsOne.value) {
    const list = techList.value
    if (!all.value && list.some((v) => v.toLowerCase() === 'all'))
      throw new Error('如要处理全部科技，请单独勾选全部')
    line.id = all.value ? 'All' : [...new Set(list)].join(',')
  } else if (spawn.value) {
    if (isPal.value && template.value) {
      line.file = file.value
    } else {
      line.id = isPal.value ? species.value : npc.value.trim()
      line.level = level.value
    }
    line.pos = { ...coords, disableStatuses: statuses.value.split(/[,，\s]+/).filter(Boolean) }
  } else if (kind.value === 'deletebase') {
    line.id = base.value?.id
    line.text = base.value?.guild
  } else if (kind.value !== 'reload') {
    line.text = text.value.trim()
    if (needsMany.value) line.id = channel.value
  }
  await preview(line, refs, isIP.value ? { address: ip.value.trim() } : undefined)
}
</script>
<template>
  <div class="stack roomy">
    <div class="heading">
      <div>
        <h2>插件操作</h2>
        <p class="text-sm muted">在当前世界执行 PalDefender 命令。每次提交前都会先显示预览。</p>
      </div>
      <button @click="go('servers')">
        连接与权限
        <ArrowRight />
      </button>
    </div>
    <nav class="pc-switches" aria-label="插件功能">
      <button v-for="(entry, i) in tabs" :key="entry[0]" :class="{ selected: tab === i }" @click="tab = i">
        {{ entry[0] }}
      </button>
    </nav>
    <div class="columns">
      <form class="card pad stack" @submit.prevent="work(submit)">
        <div class="heading">
          <h2>{{ label() }}</h2>
          <span class="pill" :class="locked(kind) ? 'warn' : 'good'">
            {{ status === '尚未试发' ? '已配置，待验证' : status }}
          </span>
        </div>
        <div v-if="choices.length > 1" class="chips">
          <button
            type="button"
            class="chip"
            :class="{ active: kind === v }"
            v-for="v in choices"
            :key="v"
            @click="kind = v"
          >
            {{ kinds[v] }}
          </button>
        </div>
        <small class="callout warn" v-if="lostTargets && (needsOne || needsMany)">
          在线名单已变化，已移除不可用的角色，请重新核对。
        </small>
        <template v-if="needsOne">
          <label>
            选择在线角色
            <select v-model="target" required>
              <option value="">请选择</option>
              <option v-for="p in ready" :key="p.ref" :value="p.ref">
                {{ p.name }} · {{ playerHint(p) }}
              </option>
            </select>
          </label>
          <label v-if="!all">
            科技 ID
            <textarea
              v-model.trim="ids"
              required
              rows="3"
              placeholder="例如 Technology_ElecBaton，多个 ID 用逗号分隔"
            ></textarea>
          </label>
          <label class="check">
            <input type="checkbox" v-model="all" />
            处理全部科技
          </label>
          <p v-if="all || kind === 'forgettech'" class="callout warn">
            <ShieldAlert />
            {{ all ? '将处理目标玩家的全部科技。' : '' }}遗忘科技不会自动返还点数，请核对范围。
          </p>
          <small v-else>可以在「守护与配置 → RCON」查询可用的科技 ID。发放科技点请到「物资发放」。</small>
        </template>
        <template v-if="spawn">
          <label class="check" v-if="isPal">
            <input type="checkbox" v-model="template" :disabled="locked('template') && !template" />
            使用已批准的帕鲁模板
          </label>
          <small v-if="isPal && locked('template')">模板召唤还需要开通帕鲁模板权限。仍可按种类召唤。</small>
          <small v-else-if="isPal && template">本次将同时占用召唤和模板额度。</small>
          <label v-if="isPal && template">
            批准的模板
            <select required v-model="file">
              <option value="">请选择已安装的模板</option>
              <option v-for="t in templates" :key="t.label" :value="t.label">{{ t.label }}</option>
            </select>
          </label>
          <label v-else-if="isPal">
            帕鲁种类
            <select required v-model="species">
              <option v-for="e in pals" :key="e.id" :value="e.id">{{ e.name }} · {{ e.id }}</option>
            </select>
          </label>
          <label v-else>
            NPC ID
            <input
              required
              v-model.trim="npc"
              placeholder="游戏内 NPC 或角色 ID"
              maxlength="96"
              pattern="[A-Za-z0-9_\-]+"
            />
          </label>
          <label v-if="!(isPal && template)">
            等级
            <input type="number" min="1" max="65" required v-model.number="level" />
          </label>
          <div class="pc-coords">
            <label v-for="axis in ['x', 'y', 'z'] as const" :key="axis">
              地图 {{ axis.toUpperCase() }}
              <input
                type="number"
                required
                min="-1000000"
                max="1000000"
                step="any"
                v-model.number="coords[axis]"
              />
            </label>
          </div>
          <label class="check">
            <input type="checkbox" v-model="coords.uncapturable" />
            不可捕捉
          </label>
          <label class="check">
            <input type="checkbox" v-model="coords.disableAI" />
            停用 AI
          </label>
          <template v-if="isPal">
            <label class="check">
              <input type="checkbox" v-model="coords.disableDamageMeter" />
              隐藏伤害统计
            </label>
            <label>
              禁用的状态（可选）
              <input v-model="statuses" placeholder="多个状态 ID 用逗号分隔" />
            </label>
          </template>
          <small>召唤会在地图指定位置生成实体。要直接送给玩家，请在物资发放中操作。</small>
        </template>
        <template v-if="tab === 2">
          <template v-if="needsMany">
            <label>
              发送方式
              <select v-model="channel">
                <option v-for="(nm, k) in channels" :key="k" :value="k">{{ nm }}</option>
              </select>
            </label>
            <div class="pc-scroll">
              <label class="check" v-for="p in ready" :key="p.ref">
                <input type="checkbox" v-model="selected" :value="p.ref" />
                {{ p.name }} · {{ playerHint(p) }}
              </label>
              <p class="muted text-sm" v-if="!ready.length">暂无可选在线角色</p>
            </div>
          </template>
          <label>
            消息内容
            <textarea
              rows="4"
              maxlength="200"
              required
              v-model.trim="text"
              placeholder="最多 200 字"
            ></textarea>
          </label>
          <p class="text-sm muted">
            {{ needsMany ? '仅发送给已勾选的角色，逐人记录回执。' : '所有在线玩家都会收到本次消息。' }}
          </p>
        </template>
        <template v-if="tab === 3">
          <label>
            选择当前世界的据点
            <select required v-model="camp">
              <option value="">请核对公会、位置和据点编号</option>
              <option v-for="c in camps" :key="c.id" :value="c.id">
                {{ c.guild }} · Lv.{{ c.level }} · {{ c.map_pos?.x }}, {{ c.map_pos?.y }} ·
                {{ c.id?.slice(-6) }}
              </option>
            </select>
          </label>
          <code v-if="base" class="wrap">{{ base.id }}</code>
          <p v-if="!camps.length" class="muted">没有能从插件核实编号的据点。</p>
          <button type="button" @click="work(loadCamps)">
            <RefreshCw />
            重新读取据点
          </button>
          <p class="callout warn">
            <ShieldAlert />
            会清理据点、相关帕鲁及仓储数据，无法在面板内撤销。
          </p>
        </template>
        <template v-if="isIP">
          <label>
            目标 IPv4
            <input v-model.trim="ip" autocomplete="off" required placeholder="单个 IPv4 地址" />
          </label>
          <label>
            操作原因
            <input required maxlength="160" v-model.trim="text" />
          </label>
          <p class="callout warn">
            共享出口可能影响多名玩家。不能封禁私网、回环或网桥地址，解封必须能匹配当前记录。
          </p>
        </template>
        <p v-if="kind === 'reload'" class="callout warn">
          <ShieldAlert />
          应用游戏端已有的配置、名单和令牌。更换监听地址仍可能需要重启服务。
        </p>
        <button class="primary" :disabled="!canSend">
          预览操作
          <ArrowRight />
        </button>
      </form>
      <aside class="stack">
        <section class="card pad stack">
          <h2>核对范围</h2>
          <div class="kv">
            <span>站点</span>
            <b class="wrap">{{ site?.name }}</b>
            <span>世界</span>
            <code>{{ site?.world?.slice(0, 12) || '未绑定' }}</code>
            <span>在线可选</span>
            <b>{{ ready.length }} 人</b>
            <span>操作</span>
            <b>{{ label() }}</b>
            <span>执行对象</span>
            <b>
              {{
                needsOne
                  ? target
                    ? '已选 1 人'
                    : '未选择'
                  : needsMany
                    ? '已选 ' + selected.length + ' 人'
                    : isIP
                      ? '指定地址'
                      : tab === 3
                        ? '指定据点'
                        : '当前服务器'
              }}
            </b>
          </div>
          <p class="text-sm muted">只想检查权限时，在预览页选择「返回修改」。</p>
          <button @click="go('history')">
            操作记录
            <ArrowRight />
          </button>
        </section>
        <section class="card pad stack" v-if="!isIP">
          <h2>可用功能</h2>
          <div class="split-line" v-for="v in choices" :key="v">
            {{ kinds[v] }}
            <span class="pill" :class="locked(v) ? 'neutral' : 'good'">
              <Check v-if="!locked(v)" />
              {{ locked(v) ? report?.capabilities[v] || '待连接' : '可预览' }}
            </span>
          </div>
        </section>
      </aside>
    </div>
    <section class="card pad stack" v-if="isIP">
      <div class="heading">
        <h2>封禁历史</h2>
        <small>账号与地址只显示尾号</small>
      </div>
      <form class="stack" @submit.prevent="work(lookup)">
        <div class="row">
          <input class="grow" v-model.trim="query.q" placeholder="搜索封禁记录" aria-label="搜索封禁记录" />
          <select aria-label="状态" v-model="query.active">
            <option value="">所有状态</option>
            <option value="true">仍有效</option>
            <option value="false">已解除</option>
          </select>
          <button type="submit">
            <Search />
            查询
          </button>
        </div>
        <details>
          <summary>更多筛选</summary>
          <div class="form-grid">
            <label
              v-for="(key, n) in {
                entryType: '记录类型',
                userId: '玩家账号 ID',
                ip: 'IP 地址',
                issuerName: '签发者',
                issuerType: '签发类型',
                issuerIP: '签发来源地址',
                reason: '原因',
              }"
              :key="n"
            >
              {{ key }}
              <input autocomplete="off" v-model.trim="query[n]" maxlength="120" />
            </label>
          </div>
        </details>
      </form>
      <div v-for="(r, i) in history" :key="i" class="split-line">
        <div class="grow wrap">
          <b>{{ r.platform }} {{ r.hint }}</b>
          <small>{{ stamp(r.at, true) }} · {{ r.issuer }} {{ r.reason }}</small>
          <small v-if="!r.active">解除于 {{ stamp(r.until, true) }} · {{ r.revoked }}</small>
        </div>
        <span class="pill" :class="r.active ? 'warn' : 'neutral'">{{ r.active ? '封禁中' : '已解除' }}</span>
      </div>
      <p v-if="history?.length === 0" class="muted">没有匹配的封禁记录</p>
    </section>
    <Preview v-if="order" :order="order" @close="order = undefined" />
  </div>
</template>
