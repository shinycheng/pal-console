<script setup lang="ts">
import { ref, onMounted, computed, reactive } from 'vue'
import { UserPlus, Pencil, Copy, KeyRound, RefreshCw, LogOut } from '@lucide/vue'
import { type User, type Session, type Role, stamp, kinds, copy, roles, rewards, now } from './model'
import {
  api,
  boot,
  page,
  sitePath,
  site,
  sites,
  verify,
  work,
  base,
  say,
  clearSession,
  clipboard,
  error,
  message,
} from './api'
import DialogBox from './DialogBox.vue'
import QRCode from 'qrcode'
import { init } from './api'
const rotation = ref<{ challenge: string; uri: string; secret: string }>(),
  qr = ref(''),
  code = ref(''),
  bindingError = ref('')
function rotate() {
  verify(
    '更换动态验证器',
    '请先确认身份。新设备验证成功后旧验证器和原有恢复码会失效，其他设备将退出登录。',
    async (proof) => {
      const data = await api('app/totp', { proof })
      qr.value = await QRCode.toDataURL(data.uri, { width: 210, margin: 1 })
      code.value = ''
      bindingError.value = ''
      rotation.value = data
    },
  )
}
async function finishRotation() {
  if (!rotation.value) return
  try {
    const res = await api('app/totp/finish', { challenge: rotation.value.challenge, code: code.value })
    rotation.value = undefined
    code.value = ''
    qr.value = ''
    reveal.value = res.recovery.join('  ')
    revealLabel.value = '新恢复码 · 每个仅能使用一次'
    await init()
    await load()
  } catch (e) {
    bindingError.value = message(e)
  }
}
const members = ref<User[]>([]),
  invites = ref<{ name: string; role: Role; expires: number }[]>([]),
  sessions = ref<Session[]>([]),
  edit = ref<User>()
const audit = ref<
    { at: number; action: string; result: string; site: string; actor: string; target: string }[]
  >([]),
  offset = ref(0)
const readTokens = ref<{ id: string; label: string; scopes: string[]; revoked: boolean; expires: number }[]>(
  [],
)
const filter = ref('')
const reveal = ref(''),
  revealLabel = ref(''),
  newPassword = ref(''),
  again = ref('')
const form = reactive({ label: '', scopes: ['status'], days: 30 })
const rights = computed(() =>
  edit.value?.role === 'operator'
    ? ['announce', 'save', 'kick']
    : edit.value?.role === 'distributor'
      ? rewards
      : [],
)
const names: Record<string, string> = {
  login: '身份验证',
  claim: '服主认领',
  reset: '重置服主',
  invite: '成员绑定',
  password: '更新密码',
  recovery: '恢复码',
  preview: '创建预览',
  confirm: '确认操作',
  send: '发送明细',
  receipt: '处理回执',
  server: '站点设置',
  bind: '绑定世界',
  review: '人工核实',
  token: '只读令牌',
  session: '设备会话',
  pause: '暂停',
  resume: '继续',
  cancel: '取消',
  stop: '停止',
  plan: '每日计划',
  'library.bundle': '礼包版本',
  'library.template': '模板版本',
  'local-read': '查看主机信息',
  'enable-owner': '配置服主授权',
  'ban-search': '检索封禁记录',
  'user.invite': '邀请成员',
  'user.reset': '重置成员',
  rebind: '成员重绑',
  'user.update': '更新成员',
  'user.revoke': '撤回邀请',
  status: '读取状态',
  metrics: '读取指标',
}
const outcomes: Record<string, string> = {
  ok: '已确认',
  bound: '已绑定',
  denied: '拒绝',
  changed: '已更新',
  reserved: '已预留额度',
  unknown: '待核实',
  created: '已创建',
  configured: '已配置',
  sending: '发送中',
  issued: '已签发',
  read: '已读取',
  revoked: '已撤销',
  rejected: '被拒绝',
  skipped: '已跳过',
  paused: '已暂停',
  enabled: '已启用',
  used: '已使用',
  preflight: '发送前检查未通过',
}
async function load() {
  if (page.value === 'profile') sessions.value = await api('app/sessions')
  if (page.value === 'users') {
    const result = await api('app/users')
    members.value = result.users
    invites.value = result.invites
    if (site.value) readTokens.value = await api(sitePath() + '/tokens')
  }
  if (page.value === 'audit')
    audit.value = await api('app/audit?site=' + filter.value + '&offset=' + offset.value)
}
function open(u?: User) {
  edit.value = u
    ? copy(u)
    : { name: '', role: 'observer', active: true, sites: {}, abilities: [], revision: 0 }
  if (!edit.value.abilities) edit.value.abilities = []
  if (!edit.value.sites) edit.value.sites = {}
}
function toggleSite(id: string, world: string) {
  const map = edit.value!.sites
  if (map[id] === world) delete map[id]
  else map[id] = world
}
function manage(action: string, member: User) {
  const m = copy(member)
  verify(
    action === 'reset'
      ? '重置成员密码和验证器'
      : action === 'invite'
        ? '创建一次性邀请'
        : action === 'revoke'
          ? '撤回邀请'
          : '更新成员权限',
    m.name +
      ' · ' +
      roles[m.role] +
      (action === 'reset'
        ? '。将立即清除旧凭据并停用账号。成员需使用新邀请重设密码和验证器。'
        : '。修改成员权限后会撤销原会话与未确认预览。'),
    async (proof) => {
      const res = await api('app/users', { action, user: action === 'revoke' ? { name: m.name } : m, proof })
      edit.value = undefined
      if (res.invite) {
        revealLabel.value = '邀请凭证 · ' + m.name + ' · 有效期 30 分钟'
        reveal.value = res.invite
      }
      await load()
    },
  )
}
function machine(id = '') {
  verify(
    id ? '撤销只读令牌' : '签发只读令牌',
    site.value!.name + ' · ' + (id ? '撤销后立即失效。' : '仅可查询所选数据，不能执行发放。'),
    async (proof) => {
      const res = await api(sitePath() + '/tokens', id ? { id, proof } : { ...form, proof })
      if (res.token) {
        revealLabel.value = '只读令牌 · ' + form.label
        reveal.value = res.token
        form.label = ''
      }
      await load()
    },
  )
}
function changePassword() {
  if (again.value !== newPassword.value) {
    error.value = '两次密码不一致'
    return
  }
  verify('更改密码', '请输入当前密码确认。更改后此账号的所有会话都会退出。', async (proof) => {
    await api('app/password', { proof, newPassword: newPassword.value })
    newPassword.value = ''
    again.value = ''
    clearSession()
    say('密码已更新，请重新登录')
  })
}
async function revoke(id: string) {
  await api('app/sessions/' + id + '/revoke', {})
  if (boot.value?.session?.id === id) clearSession()
  else await load()
}
onMounted(() => void load().catch((e) => (error.value = message(e))))
</script>
<template>
  <div class="stack roomy">
    <template v-if="page === 'users'">
      <section class="card pad stack">
        <div class="heading">
          <h2>面板成员</h2>
          <button class="primary" @click="open()">
            <UserPlus />
            邀请成员
          </button>
        </div>
        <p class="text-sm muted">
          账号与游戏角色独立。观察员仅查看汇总，发放员按类别发奖，受托管理员可获准公告、保存和踢出。
        </p>
        <div class="player-line divided" v-for="m in members" :key="m.name">
          <span class="avatar">{{ m.name[0] }}</span>
          <div class="grow">
            <b>{{ m.name }}</b>
            <small>
              {{ roles[m.role] }} ·
              {{ m.role === 'owner' ? '全部站点' : Object.keys(m.sites || {}).length + ' 个世界' }}
            </small>
          </div>
          <span class="pill" :class="m.active ? 'good' : 'neutral'">{{ m.active ? '正常' : '已停用' }}</span>
          <button class="small" v-if="m.role !== 'owner'" @click="manage('reset', m)">重新绑定</button>
          <button class="icon" v-if="m.role !== 'owner'" @click="open(m)" aria-label="修改成员">
            <Pencil />
          </button>
        </div>
        <div v-for="i in invites" :key="i.name" class="split-line">
          <div>
            <b>{{ i.name }}</b>
            <small>等待绑定 · {{ roles[i.role] }} · 到期 {{ stamp(i.expires) }}</small>
          </div>
          <button @click="manage('revoke', i as any)">撤回邀请</button>
        </div>
      </section>
      <section class="card pad stack">
        <h2>第三方只读 API</h2>
        <p v-if="!boot?.readAPI" class="callout">
          外部 API 已关闭。需要时在部署环境设置 ENABLE_READ_API=true。
        </p>
        <p v-else-if="!site?.world" class="callout">请先选择并绑定世界。</p>
        <template v-else>
          <p class="text-sm muted">
            令牌仅对 {{ site.name }} 当前世界有效，使用 Bearer 认证。每分钟最多 60 次。
          </p>
          <form class="stack" @submit.prevent="machine()">
            <div class="form-grid">
              <label>
                调用方
                <input required v-model.trim="form.label" placeholder="例如　状态看板" maxlength="40" />
              </label>
              <label>
                有效天数
                <input type="number" min="1" max="365" v-model.number="form.days" required />
              </label>
            </div>
            <div class="row">
              <label class="check">
                <input type="checkbox" v-model="form.scopes" value="status" />
                状态
              </label>
              <label class="check">
                <input type="checkbox" v-model="form.scopes" value="metrics" />
                汇总指标
              </label>
              <div class="grow"></div>
              <button :disabled="!form.scopes.length">
                <KeyRound />
                签发只读令牌
              </button>
            </div>
            <code class="wrap soft-box">{{ base.href }}v1/servers/{{ site.id }}/status</code>
          </form>
        </template>
        <div class="split-line" v-for="t in readTokens" :key="t.id">
          <div>
            <b>{{ t.label }}</b>
            <small>{{ t.scopes.join(' · ') }} · 到期 {{ stamp(t.expires, true) }}</small>
          </div>
          <span v-if="t.revoked || t.expires <= now()" class="pill neutral">已失效</span>
          <button v-else @click="machine(t.id)">撤销</button>
        </div>
      </section>
    </template>
    <section class="card pad stack" v-else-if="page === 'audit'">
      <div class="heading">
        <h2>操作审计</h2>
        <div class="row">
          <select
            v-model="filter"
            aria-label="审计站点"
            @change="
              () => {
                offset = 0
                work(load)
              }
            "
          >
            <option value="">所有站点与账号</option>
            <option v-for="s in sites" :key="s.id" :value="s.id">{{ s.name }}</option>
          </select>
          <button class="icon" @click="work(load)" aria-label="刷新审计"><RefreshCw /></button>
        </div>
      </div>
      <div class="split-line" v-for="(a, i) in audit" :key="i">
        <div class="grow wrap">
          <b>{{ names[a.action] || a.action }}</b>
          <small>
            {{ stamp(a.at, true) }} · {{ a.actor }} · {{ sites.find((s) => s.id === a.site)?.name || '面板' }}
          </small>
          <small>{{ a.target }}</small>
        </div>
        <span class="pill" :class="a.result === 'denied' || a.result === 'unknown' ? 'warn' : 'neutral'">
          {{ outcomes[a.result] || a.result }}
        </span>
      </div>
      <div v-if="!audit.length" class="empty">没有匹配的记录</div>
      <div class="actions" v-if="audit.length === 150 || offset">
        <button
          @click="
            () => {
              offset -= 150
              work(load)
            }
          "
          :disabled="!offset"
        >
          上一页
        </button>
        <button
          @click="
            () => {
              offset += 150
              work(load)
            }
          "
          :disabled="audit.length < 150"
        >
          下一页
        </button>
      </div>
    </section>
    <template v-else>
      <div class="columns">
        <section class="card pad stack">
          <div class="heading">
            <h2>登录会话</h2>
            <button class="small" @click="rotate">更换验证器</button>
          </div>
          <p class="muted">此账号已绑定动态验证。密码、动态验证码和恢复码请分别妥善保管。</p>
          <div v-for="s in sessions" :key="s.id" class="split-line">
            <div>
              <b>{{ s.id === boot?.session?.id ? '本次登录' : '其他登录' }} · {{ s.id.slice(-6) }}</b>
              <small>登录 {{ stamp(s.created) }} · 到期 {{ stamp(s.expires) }}</small>
            </div>
            <button @click="work(() => revoke(s.id))">
              <LogOut />
              退出
            </button>
          </div>
        </section>
        <form class="card pad stack" @submit.prevent="changePassword">
          <h2>更改面板密码</h2>
          <label>
            新密码
            <input
              type="password"
              required
              minlength="12"
              autocomplete="new-password"
              v-model="newPassword"
            />
          </label>
          <label>
            再次输入
            <input type="password" required minlength="12" autocomplete="new-password" v-model="again" />
          </label>
          <button class="primary">更改密码</button>
        </form>
      </div>
    </template>
    <DialogBox v-if="edit" :title="edit.revision ? '编辑成员' : '邀请新成员'" @close="edit = undefined">
      <form class="stack" @submit.prevent="manage(edit.revision ? 'update' : 'invite', edit)">
        <label>
          面板账号
          <input required v-model.trim="edit.name" :readonly="!!edit.revision" minlength="2" maxlength="30" />
        </label>
        <label>
          角色
          <select v-model="edit.role" @change="edit.abilities = []">
            <option value="observer">观察员</option>
            <option value="distributor">发放员</option>
            <option value="operator">受托管理员</option>
          </select>
        </label>
        <label v-if="edit.revision" class="check">
          <input type="checkbox" v-model="edit.active" />
          账号启用
        </label>
        <h3>许可站点</h3>
        <label class="check" v-for="s in sites" :key="s.id">
          <input
            type="checkbox"
            :checked="!!s.world && edit.sites[s.id] === s.world"
            :disabled="!s.world || !s.active"
            @change="toggleSite(s.id, s.world)"
          />
          {{ s.name }}
          <small>{{ s.world ? s.world.slice(0, 8) : '未绑定' }}</small>
        </label>
        <h3 v-if="rights.length">可执行操作</h3>
        <div class="row">
          <label class="check" v-for="k in rights" :key="k">
            <input type="checkbox" v-model="edit.abilities" :value="k" />
            {{ kinds[k] }}
          </label>
        </div>
        <button class="primary" :disabled="edit.active && !Object.keys(edit.sites).length">
          {{ edit.revision ? '更新授权' : '生成邀请' }}
        </button>
      </form>
    </DialogBox>
    <DialogBox
      v-if="rotation"
      title="绑定新验证器"
      @close="
        () => {
          rotation = undefined
          qr = ''
        }
      "
    >
      <form class="stack" @submit.prevent="finishRotation">
        <p>请用新设备扫描，旧验证器在提交前仍然有效。</p>
        <img :src="qr" class="qr" alt="新验证器二维码" />
        <code>{{ rotation.secret }}</code>
        <label>
          新设备动态码
          <input
            v-model.trim="code"
            required
            inputmode="numeric"
            maxlength="6"
            autocomplete="one-time-code"
          />
        </label>
        <p v-if="bindingError" class="callout danger">{{ bindingError }}</p>
        <button class="primary">确认更换</button>
      </form>
    </DialogBox>
    <DialogBox v-if="reveal" :title="revealLabel" @close="reveal = ''">
      <div class="stack">
        <p class="callout warn">仅展示一次，请通过受保护渠道交付。不要粘贴到公开聊天中。</p>
        <code class="soft-box wrap">{{ reveal }}</code>
        <button @click="clipboard(reveal)">
          <Copy />
          复制凭证
        </button>
        <button class="primary" @click="reveal = ''">已保存</button>
      </div>
    </DialogBox>
  </div>
</template>
