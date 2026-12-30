<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { ShieldCheck } from '@lucide/vue'
import { type Order, fmt, clock, danger } from './model'
import {
  lineName,
  lineNote,
  api,
  activeID,
  activeWorld,
  verify,
  toOrder,
  tick,
  auth,
  report,
  snap,
  site,
  cancelAuth,
  loadCatalog,
  error,
} from './api'
import DialogBox from './DialogBox.vue'
const props = defineProps<{ order: Order }>()
const emit = defineEmits<{ close: [] }>()
const ack = ref(false)
const dangerous = computed(() => danger.includes(props.order.payload.mode))
const typed = ref('')
const needsText = computed(() =>
  ['deletebase', 'forgettech', 'banip', 'config', 'rcon'].includes(props.order.payload.mode),
)
const acknowledged = computed(
  () =>
    ((!dangerous.value && !props.order.payload.repeat) || ack.value) &&
    (!needsText.value || typed.value === props.order.payload.siteName),
)
const targetCount = computed(() => props.order.payload.targets.filter((t) => !t.skip).length)
const invalid = computed(
  () =>
    targetCount.value === 0 ||
    props.order.expires <= tick.value ||
    activeID.value !== props.order.site ||
    activeWorld.value !== props.order.world ||
    props.order.revision !== site.value?.revision ||
    !!report.value?.drift ||
    snap.value?.world !== props.order.world,
)
watch([invalid, () => auth.busy], ([changed, busy]) => {
  if (changed && !busy) cancelAuth()
})
function confirm() {
  const o = props.order
  if (invalid.value || !acknowledged.value) return
  verify(
    o.payload.demo ? '确认演练操作' : '确认提交操作',
    o.payload.siteName +
      ' · ' +
      targetCount.value +
      ' 个目标，' +
      o.payload.lines.length +
      ' 项明细。' +
      (o.payload.demo ? '仅影响模拟数据。' : '成功操作不会自动撤销。'),
    async (proof) => {
      if (invalid.value) throw new Error('预览已失效，请返回重新核对')
      const res = await api<Order>('app/grants/' + o.id + '/confirm', {
        business: o.business,
        site: o.site,
        world: o.world,
        fingerprint: o.fingerprint,
        acknowledge: ack.value,
        confirmSite: typed.value,
        proof,
      })
      if (res.site !== activeID.value || res.world !== activeWorld.value) return
      emit('close')
      toOrder(res.id)
      if (o.payload.mode === 'grant')
        void loadCatalog().catch(() => (error.value = '最近使用的目录更新失败，请刷新'))
    },
  )
}
</script>
<template>
  <DialogBox
    :title="order.payload.mode === 'grant' ? '核对发放明细' : '核对管理命令'"
    wide
    @close="emit('close')"
  >
    <div class="stack">
      <div class="heading">
        <div>
          <h2>{{ order.payload.siteName }}</h2>
          <small>世界 {{ order.world.slice(0, 12) }}… · {{ clock(order.expires) }} 前有效</small>
        </div>
        <span v-if="order.payload.demo" class="pill demo">模拟操作</span>
      </div>
      <div class="text-sm muted wrap">
        业务编号　{{ order.business }}
        <br />
        内容摘要　{{ order.fingerprint.slice(0, 24) }}
      </div>
      <h3>执行目标 · {{ targetCount }} / {{ order.payload.targets.length }}</h3>
      <div class="chips soft-box">
        <span
          v-for="t in order.payload.targets"
          :key="t.ref"
          class="pill"
          :class="t.skip ? 'warn' : 'neutral'"
        >
          {{ t.name }}　{{ t.hint }} {{ t.ref === 'server' ? '' : '#' + t.ref.slice(-6) }}
          {{ t.skip ? '已离线，跳过' : '' }}
        </span>
      </div>
      <h3>{{ order.payload.bundle ? order.payload.bundle + ' · v' + order.payload.version : '内容' }}</h3>
      <div v-for="(l, i) in order.payload.lines" :key="i" class="split-line">
        <div>
          <b>{{ lineName(l) }}</b>
          <small class="wrap">
            {{ lineNote(l) }} {{ l.file ? ' · 模板 v' + order.payload.templates[l.file] : '' }}
          </small>
        </div>
        <div class="right nowrap" v-if="order.payload.mode === 'grant'">
          <strong>共 {{ fmt(order.payload.totals[i]) }}</strong>
          <small>每人 {{ fmt(l.amount) }}</small>
        </div>
      </div>
      <label class="check callout warn" v-if="order.payload.repeat || dangerous">
        <input type="checkbox" v-model="ack" />
        <span>
          <template v-if="order.payload.repeat">近 10 分钟有相同操作，已复核历史。</template>
          {{ dangerous ? '我已核对目标和影响，理解操作可能无法撤销。' : '确认仍需提交。' }}
        </span>
      </label>
      <label v-if="needsText">
        输入站点名称确认「{{ order.payload.siteName }}」
        <input autocomplete="off" v-model="typed" placeholder="请完整输入站点名称" />
      </label>
      <p v-if="order.expires <= tick" class="callout warn">预览已过期，请返回重新预览。</p>
      <p v-else-if="invalid" class="callout warn">站点或角色不再满足条件，请重新预览。</p>
      <p v-else class="muted text-sm">
        预览不执行写入。确认时将重新核对权限、名单和额度。请求中断后请先查询原单。
      </p>
      <div class="actions">
        <button @click="emit('close')">返回修改</button>
        <button
          class="primary"
          :disabled="
            invalid ||
            auth.open ||
            order.expires <= tick ||
            !acknowledged ||
            order.site !== activeID ||
            order.world !== activeWorld
          "
          @click="confirm"
        >
          <ShieldCheck />
          {{ order.payload.mode === 'grant' ? '确认发放' : '确认执行' }}
        </button>
      </div>
    </div>
  </DialogBox>
</template>
