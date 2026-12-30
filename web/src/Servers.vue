<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import {
  Plus,
  Server as ServerIcon,
  FlaskConical,
  Pencil,
  RefreshCw,
  Link,
  Save,
  TriangleAlert,
  Copy,
  Globe,
} from '@lucide/vue'
import {
  api,
  activeID,
  site,
  sites,
  info,
  snap,
  report,
  boot,
  ready,
  refresh,
  work,
  loading,
  emptySite,
  startDemo,
  verify,
  loadSites,
  choose,
  say,
  playerHint,
  sitePath,
  base,
  clipboard,
} from './api'
import { type Server, type Limit, copy, kinds, stamp } from './model'
const editing = ref(!site.value)
const form = ref<Server>(site.value ? copy(site.value) : emptySite())
const binding = ref('')
const creds = reactive<Record<string, string>>({ game: '', read: '', grant: '', mod: '' })
const remove = ref<string[]>([])
const keys: Record<string, string> = {
  game: '游戏管理员密码',
  read: '插件读取令牌',
  grant: '独立发放令牌',
  mod: '运营与处置令牌',
}
const limitKeys: Record<keyof Limit, string> = {
  once: '单次',
  player: '每人 / 日',
  actor: '操作人 / 日',
  item: '单品 / 日',
  site: '全站 / 日',
}
const checks: Record<string, string> = {
  info: '原版 · 版本和世界',
  metrics: '原版 · 运行指标',
  players: '原版 · 在线玩家',
  version: '插件 · 版本',
  roster: '插件 · 角色名单',
}
const scopeList = computed(() => Object.keys(info.value?.permissions || {}))
const automatic = ref(!site.value)
function available(k: string) {
  const f = form.value
  if (f.demo) return true
  const p = info.value?.permissions[k] || ''
  const key = p.startsWith('Pocketpair') ? 'game' : p.endsWith('.Give') ? 'grant' : 'mod'
  if (k === 'rcon' || k === 'config')
    return !!info.value?.guardGame && normalized(f.game, '/v1/api') === info.value.guardGame && !!f.plugin
  return (
    !!(key === 'game' ? f.game : f.plugin) &&
    !!(creds[key] || (preserved(key) && !remove.value.includes(key)))
  )
}
function applyScopes() {
  const pending = remove.value.filter((key) => !creds[key] && preserved(key))
  if (pending.length !== remove.value.length) remove.value = pending
  if (automatic.value) form.value.scopes = scopeList.value.filter(available)
}
const current = computed(() => sites.value.find((s) => s.id === form.value.id))
const normalized = (raw: string, end: string) => {
  const v = raw.trim().replace(/\/+$/, '')
  return v ? v + (v.endsWith(end) ? '' : end) : ''
}
const publicLink = computed(() => new URL('status?site=' + activeID.value, base).href)
watch(
  [
    creds,
    remove,
    () => form.value.game,
    () => form.value.plugin,
    () => form.value.demo,
    automatic,
    scopeList,
  ],
  applyScopes,
  {
    deep: true,
    immediate: true,
  },
)
function edit(s?: Server) {
  automatic.value = !s
  editing.value = true
  form.value = s ? copy(s) : emptySite()
  if (info.value) for (const k of scopeList.value) form.value.limits[k] ??= copy(info.value.limits[k])
  for (const key in creds) creds[key] = ''
  remove.value = []
  window.scrollTo({ top: 0 })
}
function save() {
  applyScopes()
  const data = copy(form.value)
  const credentials = { ...creds }
  const deletions = remove.value.filter((key) => !credentials[key] && preserved(key))
  const auto = automatic.value
  verify(
    data.id ? '保存站点设置' : '创建站点',
    data.name + ' · 配置更新会让待确认预览失效。新站点须先核对世界，才能办理真实操作。',
    async (proof) => {
      const res = await api<Server>('app/servers', {
        server: data,
        auto,
        credentials,
        remove: deletions,
        proof,
      })
      for (const key in creds) creds[key] = ''
      await loadSites(res.id)
      editing.value = false
      say('站点已保存')
    },
  )
}
function bind() {
  const s = site.value!,
    world = snap.value?.world,
    ref = binding.value
  verify(
    '核对世界与角色',
    s.name +
      ' · ' +
      world +
      (ref ? '。我已核对角色，确认两个接口来自同一服务器。' : '。仅绑定原版，插件发放保持锁定。'),
    async (proof) => {
      await api(sitePath(s.id) + '/bind', { revision: s.revision, world, ref, proof })
      await loadSites(s.id)
      binding.value = ''
      say('世界绑定已更新')
    },
  )
}
function preserved(key: string) {
  return (
    current.value?.has?.[key] &&
    (key === 'game' ? current.value.game === form.value.game : current.value.plugin === form.value.plugin)
  )
}
</script>
<template>
  <div class="stack roomy">
    <div class="heading" v-if="!editing">
      <div>
        <h2>服务器连接</h2>
        <p class="muted">管理独立站点、世界绑定与每项权限。</p>
      </div>
      <div class="row">
        <button @click="startDemo">
          <FlaskConical />
          演练服
        </button>
        <button class="primary" @click="edit()">
          <Plus />
          新建站点
        </button>
      </div>
    </div>
    <form v-if="editing" class="stack roomy" @submit.prevent="save" autocomplete="off">
      <section class="card pad stack">
        <div class="heading">
          <h2>{{ form.id ? '编辑站点' : '连接已有服务器' }}</h2>
          <button v-if="sites.length" type="button" @click="editing = false">取消</button>
        </div>
        <p v-if="boot?.simulationOnly && !form.demo" class="callout warn">
          当前仅允许模拟站点。
          <button type="button" @click="startDemo">创建演练服</button>
        </p>
        <label>
          站点名称
          <input v-model.trim="form.name" maxlength="48" required placeholder="例如　好友服" />
        </label>
        <label class="check" v-if="form.id">
          <input type="checkbox" v-model="form.active" />
          启用站点和数据采集
        </label>
        <template v-if="!form.demo">
          <div class="form-grid">
            <label>
              原版 REST 地址
              <input v-model.trim="form.game" type="url" placeholder="http://palworld-server:8212" />
              <small class="wrap">
                {{
                  normalized(form.game, '/v1/api')
                    ? normalized(form.game, '/v1/api') + '/info'
                    : '填写服务地址，可包含 /v1/api'
                }}
              </small>
            </label>
            <label>
              PalDefender REST 地址
              <input v-model.trim="form.plugin" type="url" placeholder="http://palworld-server:17993" />
              <small class="wrap">
                {{
                  normalized(form.plugin, '/v1/pdapi')
                    ? normalized(form.plugin, '/v1/pdapi') + '/version'
                    : '填写插件地址，可包含 /v1/pdapi'
                }}
              </small>
            </label>
          </div>
          <p v-if="!form.game && form.plugin" class="callout warn">
            只接插件时，服主可查看版本和角色名单。缺少原版世界标识，无法绑定、授权成员、开启公开页或发放。
          </p>
          <label>
            插件 Origin（可选）
            <input v-model.trim="form.origin" type="url" placeholder="http://127.0.0.1:17993" />
            <small>按插件允许的来源填写。连接地址和 Origin 可以不同。</small>
          </label>
          <label class="check">
            <input type="checkbox" v-model="form.private" />
            允许此站点连接登记地址解析到的私网 IP，包括同一 Docker 网络
          </label>
          <p
            class="callout warn"
            v-if="
              form.plugin.startsWith('http://') || form.game.startsWith('http://') || boot?.mode === 'http'
            "
          >
            <TriangleAlert />
            HTTP 链路未加密，凭据可能被读取。请在受信网络中配置，公网优先使用 HTTPS。
          </p>
          <details>
            <summary>插件仅监听 127.0.0.1 时如何接入</summary>
            <div class="stack text-sm">
              <p>
                若面板与游戏在不同容器，先由服主确认插件已绑定受控容器网卡，再让面板加入其网络。原始管理端口无需发布到公网。仅在隔离的游戏网络中可将
                REST 监听设为 0.0.0.0。
              </p>
              <p>
                填写从面板可达的服务名或受保护的网关地址。不要改管理员自动登录白名单，也不要把 0.0.0.0
                当成目标地址。
              </p>
            </div>
          </details>
        </template>
      </section>
      <section v-if="!form.demo" class="card pad stack">
        <h2>连接凭据</h2>
        <p class="text-sm muted">
          原版使用 admin 和游戏管理员密码。插件读取至少需要 REST.Version.Read 与
          REST.Players.Read。更换地址后需重新填写该端凭据。
        </p>
        <div class="form-grid">
          <label v-for="(name, key) in keys" :key="key">
            {{ name }}
            <input
              v-model="creds[key]"
              :aria-label="name"
              type="password"
              autocomplete="new-password"
              :placeholder="
                remove.includes(key)
                  ? '将移除 · 填新值可替换'
                  : preserved(key)
                    ? '已保存 · 留空保留'
                    : '填写' + name
              "
            />
            <span class="check" v-if="preserved(key) && ['grant', 'mod'].includes(key)">
              <input
                type="checkbox"
                :value="key"
                v-model="remove"
                :aria-label="'移除' + name"
                :disabled="!!creds[key]"
              />
              移除此令牌
            </span>
          </label>
        </div>
      </section>
      <section class="card pad stack">
        <div class="heading">
          <h2>操作权限与额度</h2>
          <b class="pill neutral">{{ form.scopes.length }} / {{ scopeList.length }}</b>
        </div>
        <label class="check">
          <input type="checkbox" v-model="automatic" />
          按凭据自动开通服主权限
        </label>
        <p class="callout text-sm">
          新站点默认开启。登录服主可使用所填凭据对应的操作，其他成员需另行授权。仅查询时可取消自动选择并清空操作。插件仍会校验每项权限。
        </p>
        <div class="row" v-if="!automatic">
          <button type="button" @click="form.scopes = scopeList.filter(available)">选中可用权限</button>
          <button type="button" @click="form.scopes = []">清空操作</button>
        </div>
        <p class="text-sm muted">
          勾选后还需满足上游权限和角色范围。每项独立计量，日额度按 UTC
          零点重置，待核实项目继续占用。单次上限按每名玩家的同一物品合计。
        </p>
        <div class="limits" v-for="k in scopeList" :key="k">
          <label class="check">
            <input
              type="checkbox"
              v-model="form.scopes"
              :disabled="automatic || (!available(k) && !form.scopes.includes(k))"
              :value="k"
            />
            <b>{{ kinds[k] }}</b>
            <small>{{ info?.permissions[k] }}</small>
          </label>
          <details v-if="form.scopes.includes(k) && form.limits[k]">
            <summary class="text-sm muted">
              单次 {{ form.limits[k].once }} · 全站每日 {{ form.limits[k].site }} · 修改额度
            </summary>
            <div class="limits-row">
              <label v-for="(label, field) in limitKeys" :key="field">
                {{ label }}
                <input
                  type="number"
                  required
                  min="1"
                  max="100000000"
                  v-model.number="form.limits[k][field]"
                />
              </label>
            </div>
          </details>
        </div>
      </section>
      <section class="card pad stack">
        <label class="check">
          <input type="checkbox" v-model="form.public" />
          开启匿名状态页
        </label>
        <label v-if="form.public">
          公开公告
          <input
            v-model.trim="form.bulletin"
            maxlength="180"
            placeholder="仅显示站点名、人数、时间和此公告"
          />
        </label>
        <div class="actions">
          <button type="button" v-if="sites.length" @click="editing = false">取消</button>
          <button class="primary" :disabled="!form.demo && boot?.simulationOnly">
            <Save />
            保存站点
          </button>
        </div>
      </section>
    </form>
    <template v-else>
      <div class="card">
        <div v-for="s in sites" :key="s.id" class="player-line divided">
          <span class="tile">
            <FlaskConical v-if="s.demo" />
            <ServerIcon v-else />
          </span>
          <div class="grow">
            <b>{{ s.name }}</b>
            <small>
              {{ !s.active ? '已停用' : s.demo ? '隔离演练' : s.paired ? '世界已配对' : '待核对' }}
            </small>
          </div>
          <button v-if="s.id !== activeID" @click="work(() => choose(s.id, false))">切换</button>
          <span v-else class="pill good">当前</span>
          <button class="icon" :aria-label="'编辑' + s.name" @click="edit(s)"><Pencil /></button>
        </div>
      </div>
      <section class="card pad stack" v-if="site?.active">
        <div class="heading">
          <div>
            <h2>{{ site.name }} · 连接诊断</h2>
            <p class="muted text-sm">只读检查，不会试发物品或执行处置。</p>
          </div>
          <button :disabled="loading" @click="work(() => refresh(true))">
            <RefreshCw :class="{ spin: loading }" />
            测试连接
          </button>
        </div>
        <template v-if="!site.demo">
          <div class="kv">
            <span>游戏接口</span>
            <code>{{ site.game || '未配置' }}</code>
            <span>插件接口</span>
            <code>{{ site.plugin || '未配置' }}</code>
            <span>插件 Origin</span>
            <code>{{ site.origin || '未指定' }}</code>
          </div>
          <p v-if="site.plugin.startsWith('http://') || site.game.startsWith('http://')" class="callout warn">
            上游包含 HTTP 链路，凭据和指令在传输途中未加密。
          </p>
        </template>
        <div v-if="snap" class="stack tight">
          <div v-for="(label, k) in checks" :key="k" class="split-line">
            <div>
              <b>{{ label }}</b>
              <small>最近成功　{{ stamp(snap.success[k]) }}</small>
            </div>
            <span class="pill" :class="snap.codes[k] === 'ok' ? 'good' : 'warn'">{{ snap.checks[k] }}</span>
          </div>
          <div class="muted text-sm">
            适配基线　{{ info?.gameVersion }} / PalDefender {{ info?.pluginVersion }}
          </div>
          <p v-if="!snap.gameSupported || !snap.pluginSupported" class="callout warn">
            存在未验证的版本或连接。对应写操作已锁定。
          </p>
          <div class="kv">
            <span>当前世界</span>
            <code>{{ snap.world || '未知' }}</code>
            <span>已绑定</span>
            <code>{{ site.world || '无' }}</code>
          </div>
          <div v-if="snap.gameSupported" class="row">
            <select class="grow" aria-label="配对角色" v-model="binding">
              <option value="">仅绑定原版，先不开插件发放</option>
              <option v-for="p in ready" :value="p.ref" :key="p.ref">
                {{ p.name }} · {{ playerHint(p) }}
              </option>
            </select>
            <button @click="bind">
              <Link />
              核对并绑定
            </button>
          </div>
          <p v-if="!ready.length" class="text-sm muted">
            等待一名已完成建角的玩家在线。原版与插件的账号和角色标识一致后，才可配对。
          </p>
        </div>
      </section>
      <section class="card pad stack" v-if="report && site">
        <h2>可用操作</h2>
        <div class="split-line" v-for="(label, k) in kinds" :key="k">
          <div>
            <b>{{ label }}</b>
            <small>{{ info?.permissions[k] }}</small>
          </div>
          <span
            class="pill"
            :class="['已有成功回执', '模拟可用'].includes(report.capabilities[k]) ? 'good' : 'neutral'"
          >
            {{ report.capabilities[k] }}
          </span>
        </div>
        <div class="row" v-if="site.public">
          <Globe />
          <code class="grow wrap">{{ publicLink }}</code>
          <button @click="clipboard(publicLink)">
            <Copy />
            复制
          </button>
        </div>
      </section>
    </template>
  </div>
</template>
