<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  LayoutDashboard,
  Users,
  PackageOpen,
  ReceiptText,
  Settings2,
  SlidersHorizontal,
  HardDrive,
  KeyRound,
  ShieldCheck,
  Menu,
  X,
  History,
  ChevronDown,
  LogOut,
  Activity,
  Gift,
  Map,
  FlaskConical,
  Megaphone,
  RefreshCw,
  TriangleAlert,
  LockKeyhole,
  ArrowRight,
  Plus,
  Check,
  LoaderCircle,
  Network,
} from '@lucide/vue'
import {
  api,
  boot,
  user,
  init,
  initProblem,
  site,
  sites,
  activeID,
  access,
  snap,
  report,
  canRead,
  canGrant,
  owner,
  auth,
  page,
  go,
  signOut,
  live,
  work,
  error,
  loading,
  flash,
  refresh,
  tick,
  dataError,
  tabsOpen,
  choose,
  simulate,
  startDemo,
  message,
  clearSession,
} from './api'
import { roles, type Page, scenarios, now, stamp } from './model'
import Login from './Login.vue'
import Home from './Home.vue'
import Verify from './Verify.vue'
import Landscape from './Landscape.vue'
import Servers from './Servers.vue'
import Grants from './Grants.vue'
import HistoryPage from './HistoryPage.vue'
import Players from './Players.vue'
import Operations from './Operations.vue'
import PluginActions from './PluginActions.vue'
import SystemPage from './SystemPage.vue'
import Account from './Account.vue'
import Assets from './Assets.vue'
import Guilds from './Guilds.vue'
const pages = computed(() =>
  [
    { id: 'home', label: '总览', icon: LayoutDashboard, visible: true, group: '服务器' },
    { id: 'players', label: '玩家目录', icon: Users, visible: access.value !== 'observer' },
    { id: 'guilds', label: '公会与据点', icon: Map, visible: canRead.value },
    { id: 'grant', label: '物资发放', icon: PackageOpen, visible: canGrant.value, group: '运营' },
    { id: 'assets', label: '礼包与模板', icon: Gift, visible: owner.value },
    {
      id: 'operations',
      label: '管理命令',
      icon: Megaphone,
      visible: canRead.value,
      group: access.value === 'operator' ? '运营' : '',
    },
    { id: 'plugin', label: '插件操作', icon: SlidersHorizontal, visible: owner.value },
    { id: 'system', label: '守护与配置', icon: HardDrive, visible: owner.value },
    { id: 'history', label: '操作记录', icon: ReceiptText, visible: access.value !== 'observer' },
    { id: 'servers', label: '连接与权限', icon: Settings2, visible: owner.value, group: '管理' },
    { id: 'users', label: '成员与令牌', icon: ShieldCheck, visible: owner.value },
    { id: 'audit', label: '审计日志', icon: History, visible: owner.value },
    { id: 'profile', label: '账号安全', icon: KeyRound, visible: true, group: owner.value ? '' : '管理' },
  ].filter((x) => x.visible),
)
watch([pages, page], () => {
  if (!pages.value.some((t) => t.id === page.value)) go('home')
})
const title = computed(() => pages.value.find((x) => x.id === page.value)?.label || '总览')
const view = {
  home: Home,
  players: Players,
  guilds: Guilds,
  grant: Grants,
  history: HistoryPage,
  servers: Servers,
  operations: Operations,
  plugin: PluginActions,
  system: SystemPage,
  profile: Account,
  users: Account,
  audit: Account,
  assets: Assets,
}
const publicID = location.pathname.endsWith('/status')
  ? new URLSearchParams(location.search).get('site') || 'missing'
  : ''
const guest = ref<{
  name: string
  bulletin: string
  online?: number
  capacity?: number
  at: number
  stale: boolean
}>()
const starting = ref(true)
let clockTimer = 0,
  guestTimer = 0
async function guestLoad() {
  try {
    guest.value = await api('public/' + encodeURIComponent(publicID))
    error.value = ''
  } catch {
    guest.value = undefined
    error.value = '状态页未开放或暂时不可用'
  }
}
async function start() {
  starting.value = true
  try {
    if (publicID) {
      await guestLoad()
      guestTimer = window.setInterval(guestLoad, 30000)
    } else await init()
  } catch (e) {
    error.value = message(e)
  } finally {
    starting.value = false
  }
}
onMounted(() => {
  void start()
  clockTimer = window.setInterval(() => {
    tick.value = now()
    if (boot.value?.session && boot.value.session.expires <= tick.value) {
      clearSession()
      error.value = '会话已到期，请重新登录'
    }
  }, 1000)
})
onUnmounted(() => {
  window.clearInterval(clockTimer)
  window.clearInterval(guestTimer)
})
const editor = computed(() => ['servers', 'users', 'audit', 'profile'].includes(page.value))
const newSite = () => go('servers')
</script>
<template>
  <div v-if="starting" class="splash">
    <LoaderCircle class="spin" />
    正在连接管理台
  </div>
  <main v-else-if="publicID" class="splash">
    <div class="card guest" v-if="guest">
      <div class="banner"><Landscape /></div>
      <div class="stack pad">
        <h1>{{ guest.name }}</h1>
        <span class="pill" :class="guest.stale ? 'warn' : 'good'">
          {{ guest.stale ? '数据暂不可用' : '已连接' }}
        </span>
        <h2>在线玩家　{{ guest.stale ? '—' : guest.online }} / {{ guest.capacity ?? '—' }}</h2>
        <p v-if="guest.bulletin">{{ guest.bulletin }}</p>
        <small class="muted">采集时间 {{ stamp(guest.at, true) }}</small>
      </div>
    </div>
    <p v-else>{{ error }}</p>
  </main>
  <div v-else-if="!boot || initProblem" class="splash">
    <p>{{ initProblem || error || '连接暂不可用' }}</p>
    <button @click="start">
      <RefreshCw />
      重试
    </button>
  </div>
  <Login v-else-if="!user" />
  <div v-else class="shell">
    <a class="skip" href="#content">跳到主要内容</a>
    <div v-if="tabsOpen" class="veil" @click="tabsOpen = false"></div>
    <aside class="sidebar" :class="{ opened: tabsOpen }">
      <div class="identity">
        <img src="/logo.svg" alt="" class="brand-icon" />
        <div>
          <strong>帕鲁管理台</strong>
          <small>PAL CONSOLE</small>
        </div>
        <button class="mobile icon" aria-label="关闭菜单" @click="tabsOpen = false"><X /></button>
      </div>
      <div class="selector" v-if="sites.length">
        <div class="server-mark">
          <FlaskConical v-if="site?.demo" />
          <Network v-else />
        </div>
        <div class="truncate">
          <small>当前站点</small>
          <b>{{ site?.name }}</b>
        </div>
        <ChevronDown />
        <select
          :value="activeID"
          aria-label="当前站点"
          @change="choose(($event.target as HTMLSelectElement).value)"
        >
          <option v-for="s in sites" :key="s.id" :value="s.id">
            {{ s.name }}{{ s.active ? '' : ' · 已停用' }}
          </option>
        </select>
      </div>
      <button v-else-if="owner" @click="newSite">
        <Plus />
        添加站点
      </button>
      <nav aria-label="主导航">
        <template v-for="p in pages" :key="p.id">
          <small v-if="p.group">{{ p.group }}</small>
          <button
            :class="{ active: page === p.id }"
            :aria-label="p.label"
            :aria-current="page === p.id ? 'page' : undefined"
            @click="go(p.id as Page)"
          >
            <component :is="p.icon" />
            {{ p.label }}
            <span v-if="p.id === 'history' && report?.unresolved" class="counter">
              {{ report.unresolved }}
            </span>
          </button>
        </template>
      </nav>
      <footer>
        <button class="person" @click="go('profile')">
          <span class="avatar">{{ user.name[0] }}</span>
          <span class="truncate">
            <b>{{ user.name }}</b>
            <small>{{ roles[user.role] }}</small>
          </span>
        </button>
        <button class="icon" aria-label="退出登录" title="退出登录" @click="signOut()"><LogOut /></button>
      </footer>
    </aside>
    <main id="content" class="workspace">
      <header class="topbar">
        <button class="mobile icon" @click="tabsOpen = true" aria-label="打开菜单"><Menu /></button>
        <h1>{{ title }}</h1>
        <span v-if="site?.demo" class="pill demo">
          <FlaskConical />
          演练
        </span>
        <div class="grow"></div>
        <span v-if="boot.session && boot.session.expires - tick < 120" class="pill warn">
          会话剩余 {{ Math.max(0, boot.session.expires - tick) }} 秒
        </span>
        <span v-if="boot.mode === 'http'" class="transport" title="HTTP 不加密会话和密码">
          <TriangleAlert />
          {{ boot.publicHTTP ? '公网 HTTP' : 'HTTP 未加密' }}
        </span>
        <span v-else class="transport secure">
          <LockKeyhole />
          HTTPS
        </span>
        <button
          class="icon"
          aria-label="刷新数据"
          :disabled="loading"
          @click="work(() => refresh(owner))"
          v-if="site?.active"
          title="刷新数据"
        >
          <RefreshCw :class="{ spin: loading }" />
        </button>
      </header>
      <div class="content">
        <div v-if="site?.demo && site.active" class="demo-line">
          <span>
            <FlaskConical />
            模拟数据，仅供演练
          </span>
          <select
            v-if="owner"
            aria-label="演练场景"
            :disabled="loading"
            :value="report?.scenario || 'normal'"
            @change="work(() => simulate(($event.target as HTMLSelectElement).value))"
          >
            <option v-for="(label, key) in scenarios" :key="key" :value="key">{{ label }}</option>
          </select>
          <span v-else>{{ site.name }}</span>
        </div>
        <div v-if="boot.publicHTTP" class="callout warn">
          <TriangleAlert />
          公网 HTTP 未加密。账号、验证码、会话与指令可能被截获或篡改。
        </div>
        <div v-if="error" class="callout danger" role="alert">
          <TriangleAlert />
          {{ error }}
          <button class="icon" aria-label="收起错误" @click="error = ''"><X /></button>
        </div>
        <div v-if="dataError" role="alert" class="callout danger">
          {{ dataError }}，历史数据仅供参考，写入已锁定。
        </div>
        <div class="callout warn" v-if="user.role !== 'observer' && access === 'observer'">
          当前世界未获授权或已更换，暂时只显示可用的汇总。请联系服主核对。
        </div>
        <div class="callout warn" v-if="report?.drift">
          <TriangleAlert />
          检测到世界变更。请到连接设置重新核对，旧预览已失效。
        </div>
        <div class="empty-world card" v-if="!editor && (!site || !site.active)">
          <div class="banner"><Landscape /></div>
          <div class="stack">
            <h2>{{ site ? '站点已停用' : owner ? '从第一个站点开始' : '还没有可访问的站点' }}</h2>
            <p class="muted">
              {{
                owner
                  ? '连接已有的游戏服与 PalDefender，或先在八名虚拟玩家的演练世界试用物资发放。'
                  : '请联系服主分配已核对的站点。'
              }}
            </p>
            <div class="row" v-if="owner">
              <button class="primary" @click="newSite">
                {{ site ? '管理站点' : '连接已有服务器' }}
                <ArrowRight />
              </button>
              <button @click="startDemo">
                <FlaskConical />
                创建演练服
              </button>
            </div>
          </div>
        </div>
        <div class="splash short" v-else-if="!editor && !snap">
          <LoaderCircle class="spin" />
          等待数据
        </div>
        <component
          v-else
          :is="view[page]"
          :key="[page, activeID, site?.world, site?.revision, owner].join(':')"
        />
        <footer class="footnote">
          <span>Pal Console　{{ boot.version }}</span>
          <span v-if="site?.active">
            <Activity />
            {{ live ? '事件流已连接' : '定时刷新' }} · {{ stamp(snap?.at) }}
          </span>
        </footer>
      </div>
    </main>
    <nav class="bottom" aria-label="移动导航">
      <button
        v-for="p in pages.filter((p) => ['home', 'players', 'grant', 'history'].includes(p.id))"
        :key="p.id"
        :class="{ active: page === p.id }"
        @click="go(p.id as Page)"
      >
        <component :is="p.icon" />
        <span v-if="p.id === 'history' && report?.unresolved" class="mobile-badge">
          {{ report.unresolved }}
        </span>
        {{ p.id === 'players' ? '玩家' : p.id === 'grant' ? '发放' : p.id === 'history' ? '记录' : p.label }}
      </button>
      <button
        :class="{ active: !['home', 'players', 'grant', 'history'].includes(page) }"
        @click="tabsOpen = true"
      >
        <Menu />
        更多
      </button>
    </nav>
  </div>
  <Verify v-if="auth.open" />
  <div class="toast" role="status" v-if="flash">
    <Check />
    {{ flash }}
  </div>
</template>
