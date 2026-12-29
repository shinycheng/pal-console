<script setup lang="ts">
import { onMounted, onUnmounted, ref, reactive, computed } from 'vue'
import {
  ReceiptText,
  History,
  RefreshCw,
  Play,
  Pause,
  Ban,
  ChevronLeft,
  ChevronRight,
  Search,
  Copy,
} from '@lucide/vue'
import {
  api,
  activeID,
  activeWorld,
  can,
  user,
  owner,
  orderID,
  work,
  loading,
  verify,
  lineName,
  lineNote,
  message,
  clipboard,
} from './api'
import { type Order, type Receipt, kinds, states, tone, stamp } from './model'
import DialogBox from './DialogBox.vue'
const list = ref<Order[]>([]),
  current = ref<Order>(),
  query = reactive({
    actor: '',
    player: '',
    ref: '',
    bundle: '',
    world: '',
    state: '',
    version: '',
    business: '',
    from: '',
    to: '',
  }),
  offset = ref(0)
const advanced = ref(false),
  focus = ref(''),
  evidence = ref(''),
  outcome = ref(''),
  dialogError = ref('')
const controlBusy = ref(false)
const mayControl = computed(
  () =>
    !!current.value &&
    (owner.value ||
      (current.value.actor === user.value?.name && current.value.payload.lines.every((l) => can(l.kind)))),
)
let timer = 0,
  sequence = 0
async function load() {
  const p = new URLSearchParams({ site: activeID.value, limit: '30', offset: String(offset.value) })
  for (const [k, v] of Object.entries(query)) {
    if (v) p.set(k, ['from', 'to'].includes(k) ? String(Math.floor(new Date(v).getTime() / 1000)) : v)
  }
  list.value = await api<Order[]>('app/grants?' + p)
}
async function open(id: string) {
  window.clearTimeout(timer)
  const seq = ++sequence
  let result: Order
  try {
    result = await api<Order>('app/grants/' + id)
  } catch (e) {
    if (seq === sequence && current.value?.state === 'running') {
      dialogError.value = message(e)
      timer = window.setTimeout(() => void open(id).catch(() => {}), 5000)
      return
    }
    throw e
  }
  dialogError.value = ''
  if (seq !== sequence || activeID.value !== result.site) return
  current.value = result
  orderID.value = id
  window.clearTimeout(timer)
  if (result.state === 'running')
    timer = window.setTimeout(() => open(id).catch((e) => (dialogError.value = message(e))), 1250)
  else if (result.state !== 'preview') await load()
}
function close() {
  sequence++
  window.clearTimeout(timer)
  current.value = undefined
  focus.value = ''
  dialogError.value = ''
  orderID.value = ''
  void work(load)
}
function reset() {
  offset.value = 0
  void work(load)
}
function control(action: string) {
  const o = current.value!
  const send = async (proof?: unknown) => {
    if (controlBusy.value || activeID.value !== o.site || !mayControl.value) return
    controlBusy.value = true
    try {
      await api('app/grants/' + o.id + '/control', {
        site: o.site,
        world: o.world,
        action,
        proof,
        lineID: focus.value,
        outcome: outcome.value,
        evidence: evidence.value.trim(),
      })
      focus.value = ''
      outcome.value = ''
      evidence.value = ''
      dialogError.value = ''
      await open(o.id)
    } finally {
      controlBusy.value = false
    }
  }
  if (action === 'pause') {
    void send().catch((e) => (dialogError.value = message(e)))
    return
  }
  verify(
    ({ review: '提交人工核对', resume: '继续剩余任务', cancel: '取消未发送项' } as Record<string, string>)[
      action
    ],
    action === 'review'
      ? '将记录证据并更新额度，不会触发补发。'
      : action === 'resume'
        ? '仅继续尚未发送的明细，发送前会重新核对。'
        : '已完成或待核实的回执将完整保留。',
    send,
  )
}
function review(r: Receipt) {
  focus.value = r.id
  outcome.value = ''
  evidence.value = ''
}
onMounted(() => {
  void work(async () => {
    await load()
    if (orderID.value) await open(orderID.value)
  })
})
onUnmounted(() => {
  sequence++
  window.clearTimeout(timer)
})
</script>
<template>
  <div class="stack roomy">
    <section class="card pad stack">
      <div class="heading">
        <h2>发放与命令记录</h2>
        <div class="row">
          <button class="link" @click="advanced = !advanced">更多筛选</button>
          <button class="icon" aria-label="刷新记录" @click="work(load)"><RefreshCw /></button>
        </div>
      </div>
      <form class="stack" @submit.prevent="reset">
        <div class="row">
          <div class="search grow">
            <Search />
            <input v-model.trim="query.player" placeholder="搜索目标昵称" aria-label="目标昵称" />
          </div>
          <select v-model="query.state" aria-label="回执状态" @change="reset">
            <option value="">全部状态</option>
            <option
              v-for="s in ['ok', 'partial', 'unknown', 'rejected', 'skipped', 'running', 'paused']"
              :key="s"
              :value="s"
            >
              {{ states[s] }}
            </option>
          </select>
          <button class="primary" :disabled="loading">查询</button>
        </div>
        <div class="form-grid" v-if="advanced">
          <label>
            业务编号
            <input v-model.trim="query.business" />
          </label>
          <label v-if="owner">
            操作人
            <input v-model.trim="query.actor" />
          </label>
          <label>
            礼包名称
            <input v-model.trim="query.bundle" />
          </label>
          <label>
            版本
            <input v-model="query.version" inputmode="numeric" />
          </label>
          <label>
            角色编号末六位或完整引用
            <input v-model.trim="query.ref" placeholder="区分同名角色" />
          </label>
          <label>
            起始时间
            <input type="datetime-local" v-model="query.from" />
          </label>
          <label>
            结束时间
            <input type="datetime-local" v-model="query.to" />
          </label>
          <label v-if="owner">
            世界标识
            <input v-model.trim="query.world" :placeholder="activeWorld || '全部世界'" />
          </label>
        </div>
      </form>
    </section>
    <section class="card">
      <button class="receipt-row divided" v-for="o in list" :key="o.id" @click="work(() => open(o.id))">
        <div class="tile"><ReceiptText /></div>
        <div class="grow">
          <b>
            {{
              o.payload.bundle ||
              (o.payload.mode === 'grant' ? lineName(o.payload.lines[0]) : kinds[o.payload.mode])
            }}{{ o.payload.lines.length > 1 ? ' 等 ' + o.payload.lines.length + ' 项' : '' }}
          </b>
          <small>
            {{ stamp(o.confirmed) }} · {{ o.actor }} ·
            {{
              o.payload.targets[0].name +
              (o.payload.targets[0].ref === 'server' ? '' : ' #' + o.payload.targets[0].ref.slice(-6))
            }}{{ o.payload.targets.length > 1 ? ' 等 ' + o.payload.targets.length + ' 人' : '' }}
          </small>
          <small class="mono">{{ o.id.slice(0, 12) }} · {{ o.world.slice(0, 8) }}</small>
        </div>
        <span class="pill" :class="tone(o.result)">{{ states[o.result] }}</span>
        <span v-if="o.counts?.unknown && o.result !== 'unknown'" class="pill warn">
          待核实 {{ o.counts.unknown }}
        </span>
        <ChevronRight />
      </button>
      <div v-if="list.length === 0" class="empty">
        <History />
        <b>还没有匹配的操作</b>
        <small>确认后的发放、公告和处置将在这里留痕</small>
      </div>
      <div class="actions pad" v-if="offset || list.length === 30">
        <button
          :disabled="!offset"
          @click="
            () => {
              offset -= 30
              work(load)
            }
          "
        >
          <ChevronLeft />
          上一页
        </button>
        <button
          :disabled="list.length < 30"
          @click="
            () => {
              offset += 30
              work(load)
            }
          "
        >
          下一页
          <ChevronRight />
        </button>
      </div>
    </section>
    <DialogBox v-if="current" title="操作回执" wide @close="close">
      <div class="stack">
        <div class="heading">
          <div>
            <h2>
              {{ current.payload.siteName }} ·
              {{ current.payload.mode === 'grant' ? '物资发放' : kinds[current.payload.mode] }}
            </h2>
            <small>
              {{ stamp(current.confirmed, true) }} · {{ current.actor }}
              {{ current.payload.demo ? ' · 演练' : '' }}
            </small>
          </div>
          <span class="pill" :class="tone(current.result)">{{ states[current.result] }}</span>
        </div>
        <div class="soft-box kv">
          <span>操作单</span>
          <code>{{ current.id }}</code>
          <span>业务编号</span>
          <button class="link wrap" @click="clipboard(current.business)">
            {{ current.business }}
            <Copy />
          </button>
          <span>世界</span>
          <code>{{ current.world }}</code>
          <template v-if="current.payload.bundle">
            <span>礼包</span>
            <span>{{ current.payload.bundle }} v{{ current.payload.version }}</span>
          </template>
        </div>
        <div class="row">
          <span class="pill" v-for="(count, k) in current.counts" :key="k" :class="tone(String(k))">
            {{ states[k] }} {{ count }}
          </span>
          <div class="grow"></div>
          <button
            v-if="mayControl && current.state === 'running'"
            :disabled="controlBusy"
            @click="control('pause')"
          >
            <Pause />
            暂停
          </button>
          <button
            v-if="mayControl && current.state === 'paused'"
            :disabled="controlBusy || !!current.counts.unknown || current.world !== activeWorld"
            @click="control('resume')"
          >
            <Play />
            继续
          </button>
          <button
            v-if="mayControl && ['running', 'paused'].includes(current.state)"
            :disabled="controlBusy"
            @click="control('cancel')"
          >
            <Ban />
            取消剩余
          </button>
          <button
            class="icon border"
            @click="open(current!.id).catch((e) => (dialogError = message(e)))"
            aria-label="刷新回执"
          >
            <RefreshCw />
          </button>
        </div>
        <div role="alert" class="callout danger" v-if="dialogError">{{ dialogError }}</div>
        <p class="callout warn" v-if="current.counts?.unknown">
          待核实明细不会自动重发，额度仍保留。请核对游戏内变动后逐项记录结论。
        </p>
        <section v-for="t in current.payload.targets" :key="t.ref" class="target-block">
          <h3>
            {{ t.name }}　
            <small class="muted">{{ t.hint }} {{ t.ref === 'server' ? '' : '#' + t.ref.slice(-6) }}</small>
          </h3>
          <div v-for="r in current.receipts?.filter((x) => x.ref === t.ref)" :key="r.id" class="stack tight">
            <div class="split-line">
              <div class="grow wrap">
                <b>
                  {{ lineName(r.line) }} {{ current.payload.mode === 'grant' ? ' × ' + r.line.amount : '' }}
                </b>
                <small>{{ lineNote(r.line) }}</small>
                <small>{{ r.reason }} · {{ stamp(r.completed || r.sent) }}</small>
                <small>回执 {{ r.id }}</small>
                <small v-if="r.evidence">核对依据 · {{ r.evidence }}</small>
              </div>
              <div class="stack tight">
                <span class="pill" :class="tone(r.state)">{{ states[r.state] }}</span>
                <button v-if="r.state === 'unknown' && owner" class="small" @click="review(r)">
                  人工核实
                </button>
              </div>
            </div>
            <form class="stack soft-box" v-if="focus === r.id" @submit.prevent="control('review')">
              <label>
                结论
                <select v-model="outcome" required>
                  <option disabled value="">请选择</option>
                  <option value="ok">已收到，保留额度消耗</option>
                  <option value="rejected">确认未生效，解除预留</option>
                </select>
              </label>
              <label>
                核对依据
                <textarea
                  v-model="evidence"
                  minlength="5"
                  maxlength="240"
                  required
                  placeholder="填写可核对的事实，不要包含 IP、口令或聊天原文"
                />
              </label>
              <div class="actions">
                <button type="button" @click="focus = ''">返回</button>
                <button class="primary">提交核实</button>
              </div>
            </form>
          </div>
        </section>
      </div>
    </DialogBox>
  </div>
</template>
