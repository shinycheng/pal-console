<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { ShieldAlert, RefreshCw, CalendarDays, ArrowRight } from '@lucide/vue'
import {
  api,
  activeID,
  site,
  sitePath,
  ready,
  locked,
  playerHint,
  info,
  report,
  work,
  loading,
  owner,
  verify,
  message,
  say,
  error,
  go,
} from './api'
import { type Plan, type Order, type Line, type Block, kinds, stamp, now, randomID } from './model'
import Preview from './Preview.vue'
const tab = ref('command'),
  kind = ref('announce'),
  text = ref(''),
  target = ref(''),
  order = ref<Order>()
const blocks = ref<Block[]>([]),
  plans = ref<Plan[]>([]),
  banError = ref(''),
  hasBans = ref(false)
const plan = ref({ kind: 'announce', text: '', clock: '20:00', zone: 'Asia/Shanghai', days: 30 })
const previewPlan = ref<Plan>()
const business = ref('')
watch([kind, text, target], () => (business.value = ''))
let banAttempt = 0
const moderation = computed(() => !['announce', 'save'].includes(kind.value))
watch(kind, () => {
  target.value = ''
  text.value = ''
  if (kind.value === 'unban' && !hasBans.value) void loadBans()
})
watch(plan, () => (previewPlan.value = undefined), { deep: true })
async function loadPlans() {
  plans.value = await api<Plan[]>(sitePath() + '/plans')
}
async function loadBans() {
  const round = ++banAttempt
  banError.value = ''
  blocks.value = []
  hasBans.value = false
  try {
    const data = await api<Block[]>(sitePath() + '/bans')
    if (round !== banAttempt) return
    blocks.value = data
    hasBans.value = true
  } catch (e) {
    if (round === banAttempt) banError.value = message(e)
  }
}
async function preview() {
  if (!site.value || !info.value) throw new Error('站点尚未就绪')
  if (/[\n\r]/.test(text.value)) throw new Error('请输入单行内容')
  if (!business.value) business.value = randomID()
  const line: Line = { kind: kind.value, amount: 1, text: kind.value === 'save' ? '' : text.value.trim() }
  const s = site.value!
  const res = await api<Order>('app/grants/preview', {
    site: s.id,
    world: s.world,
    catalog: info.value!.catalog,
    business: business.value,
    refs: moderation.value ? [target.value] : [],
    lines: [line],
  })
  if (activeID.value === s.id) order.value = res
}
async function checkPlan() {
  const p = plan.value
  if (/[\n\r]/.test(p.text)) throw new Error('请输入单行公告')
  previewPlan.value = await api<Plan>(sitePath() + '/plans', {
    world: site.value?.world,
    preview: true,
    plan: {
      kind: p.kind,
      text: p.kind === 'announce' ? p.text.trim() : '',
      zone: p.zone,
      clock: p.clock,
      until: now() + p.days * 86400,
    },
  })
}
function savePlan(p: Plan, enabled: boolean) {
  const s = site.value!
  const next = { ...p, enabled }
  verify(
    enabled ? '启用每日计划' : '暂停每日计划',
    s.name + ' · ' + kinds[p.kind] + ' · ' + p.zone + ' ' + p.clock + '。' + (p.text || '只确认接口回执。'),
    async (proof) => {
      await api(sitePath(s.id) + '/plans', { world: s.world, proof, plan: next })
      previewPlan.value = undefined
      await loadPlans()
      say('计划已更新')
    },
  )
}
onMounted(() => {
  if (owner.value) void loadPlans().catch((e) => (error.value = message(e)))
})
</script>
<template>
  <div class="stack roomy">
    <div class="tabs">
      <button :class="{ active: tab === 'command' }" @click="tab = 'command'">手动命令</button>
      <button
        :class="{ active: tab === 'blocks' }"
        @click="
          () => {
            tab = 'blocks'
            loadBans()
          }
        "
      >
        账号封禁
      </button>
      <button
        v-if="owner"
        :class="{ active: tab === 'plans' }"
        @click="
          () => {
            tab = 'plans'
            work(loadPlans)
          }
        "
      >
        每日计划
      </button>
    </div>
    <template v-if="tab === 'command'">
      <div class="columns">
        <form class="card pad stack" @submit.prevent="work(preview)">
          <h2>选择命令</h2>
          <div class="chips">
            <button
              v-for="k in ['announce', 'save', 'kick', 'ban', 'unban']"
              type="button"
              :key="k"
              class="chip"
              :class="{ active: kind === k }"
              @click="kind = k"
            >
              {{ kinds[k] }}
            </button>
          </div>
          <label v-if="moderation && kind !== 'unban'">
            核对在线角色
            <select required v-model="target">
              <option value="">请选择</option>
              <option v-for="p in ready" :key="p.ref" :value="p.ref">
                {{ p.name }} · {{ playerHint(p) }}
              </option>
            </select>
          </label>
          <template v-if="kind === 'unban'">
            <label>
              选择封禁账号
              <select required v-model="target">
                <option value="">请选择</option>
                <option v-for="b in blocks" :key="b.ref" :value="b.ref">
                  {{ b.platform }} {{ b.hint }} · #{{ b.ref.slice(-6) }}
                </option>
              </select>
            </label>
            <p class="warning" v-if="banError">{{ banError }}</p>
          </template>
          <label v-if="kind !== 'save'">
            {{ moderation ? '处置原因' : '公告内容' }}
            <input
              type="text"
              maxlength="200"
              required
              v-model.trim="text"
              placeholder="限 200 字单行文本，避免个人信息"
            />
          </label>
          <p v-if="kind === 'save'" class="callout">
            请求原版接口保存当前世界。成功回执表示服务器接受了请求，无法从本面板验证存档落盘。
          </p>
          <p v-if="moderation" class="callout warn">
            仅按账号处理，禁止按名称或 IP 处置。操作提交后请核对名单变化。
          </p>
          <button class="primary" :disabled="locked(kind) || loading">
            预览命令
            <ArrowRight />
          </button>
        </form>
        <section class="card pad stack">
          <h2>授权状态</h2>
          <div class="split-line" v-for="k in ['announce', 'save', 'kick', 'ban', 'unban']" :key="k">
            <div>
              <b>{{ kinds[k] }}</b>
              <small>{{ info?.permissions[k] }}</small>
            </div>
            <span class="pill" :class="locked(k) ? 'neutral' : 'good'">{{ report?.capabilities[k] }}</span>
          </div>
          <button @click="go('servers')" v-if="owner">连接与权限</button>
        </section>
      </div>
    </template>
    <section class="card pad stack" v-if="tab === 'blocks'">
      <div class="heading">
        <h2>当前账号封禁</h2>
        <button @click="work(loadBans)">
          <RefreshCw />
          刷新
        </button>
      </div>
      <p class="muted text-sm">仅显示插件提供的有效账号封禁。面板不读取服务器日志，无法确认原始作弊事件。</p>
      <p class="callout warn" v-if="banError">{{ banError }}</p>
      <div v-if="hasBans && !blocks.length" class="empty">
        <ShieldAlert />
        没有有效的账号封禁
      </div>
      <div class="split-line" v-for="b in blocks" :key="b.ref">
        <div>
          <b>{{ b.platform }} {{ b.hint }} · #{{ b.ref.slice(-6) }}</b>
          <small>{{ stamp(b.at, true) }}</small>
        </div>
        <button
          :disabled="locked('unban')"
          @click="
            () => {
              tab = 'command'
              kind = 'unban'
              $nextTick(() => (target = b.ref))
            }
          "
        >
          解除封禁
        </button>
      </div>
    </section>
    <div class="columns" v-if="tab === 'plans' && owner">
      <form class="card pad stack" @submit.prevent="work(checkPlan)">
        <h2>创建每日计划</h2>
        <p class="text-sm muted">仅支持公告和保存。停机期间错过的时间点不会补发。</p>
        <label>
          命令
          <select v-model="plan.kind">
            <option value="announce">公告提醒</option>
            <option value="save">保存世界</option>
          </select>
        </label>
        <label v-if="plan.kind === 'announce'">
          公告内容
          <input v-model.trim="plan.text" required maxlength="200" />
        </label>
        <label>
          时区
          <input v-model.trim="plan.zone" required placeholder="Asia/Shanghai" />
        </label>
        <div class="form-grid">
          <label>
            每日时间
            <input type="time" v-model="plan.clock" required />
          </label>
          <label>
            有效天数
            <input type="number" min="1" max="365" required v-model.number="plan.days" />
          </label>
        </div>
        <button :disabled="locked(plan.kind) || loading">计算下次执行时间</button>
        <div class="soft-box stack" v-if="previewPlan">
          <b>按浏览器时区显示</b>
          <p>下次执行 {{ stamp(previewPlan.next, true) }}</p>
          <small>截止 {{ stamp(previewPlan.until, true) }}</small>
          <button class="primary" type="button" @click="savePlan(previewPlan, true)">确认启用</button>
        </div>
      </form>
      <section class="card pad stack">
        <h2>计划列表</h2>
        <div class="empty" v-if="!plans.length">
          <CalendarDays />
          尚未设置计划
        </div>
        <div class="resource" v-for="p in plans" :key="p.id">
          <div class="heading">
            <b>{{ kinds[p.kind] }} · {{ p.clock }}</b>
            <span class="pill" :class="p.enabled ? 'good' : 'neutral'">
              {{ p.enabled ? '启用' : '暂停' }}
            </span>
          </div>
          <p class="wrap">{{ p.text }}</p>
          <small>{{ p.zone }} · {{ p.last }}</small>
          <small v-if="p.enabled">下次 {{ stamp(p.next, true) }}</small>
          <button :disabled="!p.enabled && p.until < now()" @click="savePlan(p, !p.enabled)">
            {{ p.enabled ? '暂停' : '重新启用' }}
          </button>
        </div>
      </section>
    </div>
    <Preview
      v-if="order"
      :order="order"
      @close="
        () => {
          order = undefined
          business = ''
        }
      "
    />
  </div>
</template>
