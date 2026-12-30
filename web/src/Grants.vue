<script setup lang="ts">
import { computed, ref, onMounted, watch } from 'vue'
import {
  ArrowRight,
  Search,
  Users,
  Plus,
  Star,
  History,
  Trash2,
  PackageOpen,
  Gift,
  LockKeyhole,
  Copy,
} from '@lucide/vue'
import {
  activeID,
  site,
  snap,
  report,
  api,
  catalog,
  selectedFrom,
  ready,
  allowedTypes,
  sitePath,
  playerHint,
  locked,
  lineName,
  lineNote,
  go,
  owner,
  can,
  loading,
  work,
  say,
  nameFor,
  error,
  toOrder,
  clipboard,
} from './api'
import {
  type Line,
  type Order,
  type Resource,
  type Entry,
  kinds,
  relicNames,
  copy,
  randomID,
  fmt,
} from './model'
import ItemIcon from './ItemIcon.vue'
import Preview from './Preview.vue'
import DialogBox from './DialogBox.vue'
const cartEl = ref<HTMLElement>()
function jumpToCart() {
  cartEl.value?.scrollIntoView({ behavior: 'smooth', block: 'center' })
}
const selected = ref<string[]>([...selectedFrom.value]),
  searchPlayer = ref(''),
  search = ref(''),
  group = ref('全部'),
  tab = ref('item'),
  single = ref<Entry>(),
  order = ref<Order>(),
  limit = ref(18)
const favoritesOnly = ref(false),
  recentOnly = ref(false)
const qty = ref(1),
  level = ref(1),
  species = ref('Anubis'),
  file = ref(''),
  eggMode = ref('species'),
  growth = ref('exp'),
  relic = ref('CapturePower')
const lines = ref<Line[]>([]),
  lib = ref<Resource[]>([]),
  bundle = ref<Resource>()
const quota = ref<Record<string, { site: number; actor: number }>>({})
const tabs: Record<string, string> = {
  item: '物品',
  pal: '帕鲁',
  template: '模板',
  egg: '帕鲁蛋',
  growth: '成长点数',
  bundle: '礼包',
}
const candidate = computed(() =>
  ready.value.filter((p) =>
    [p.name, p.guild, playerHint(p)]
      .join(' ')
      .toLowerCase()
      .includes(searchPlayer.value.trim().toLowerCase()),
  ),
)
const eligible = computed(() => selected.value.length - offline.value.length)
const offline = computed(() => selected.value.filter((ref) => !ready.value.some((p) => p.ref === ref)))
const resources = computed(() => lib.value.filter((x) => x.enabled && x.kind === tab.value))
const templates = computed(() => lib.value.filter((x) => x.enabled && x.kind === 'template'))
const typeEntries = computed(() => catalog.value?.entries.filter((e) => e.type === tab.value) || [])
const categories = computed(() => ['全部', ...new Set(typeEntries.value.map((x) => x.category))])
const speciesOptions = computed(() => catalog.value?.entries.filter((e) => e.type === 'pal'))
const choices = computed(() => {
  const f = catalog.value?.favorites || [],
    r = catalog.value?.recent || [],
    q = search.value.trim().toLowerCase()
  const data = typeEntries.value.filter(
    (e) =>
      (group.value === '全部' || e.category === group.value) &&
      (!favoritesOnly.value || f.includes(e.type + '/' + e.id)) &&
      (!recentOnly.value || r.includes(e.type + '/' + e.id)) &&
      [e.name, e.id, e.alias].join(' ').toLowerCase().includes(q),
  )
  if (recentOnly.value) data.sort((a, b) => r.indexOf(a.type + '/' + a.id) - r.indexOf(b.type + '/' + b.id))
  return data
})
const cart = computed(() => bundle.value?.lines || lines.value)
const disabled = computed(() =>
  cart.value.some((l) => locked(l.kind) || (l.kind === 'egg' && l.file && locked('template'))),
)
const readySite = computed(
  () => site.value?.paired && snap.value?.world === site.value?.world && !report.value?.drift,
)
const resourceDialog = ref(false),
  bundleName = ref(''),
  bundleDesc = ref('')
const lineMax = computed(() => site.value?.limits?.[single.value?.type || growth.value]?.once || 1)
const business = ref('')
const current = computed(() => (tab.value === 'growth' ? growth.value : tab.value))
const trouble = computed(() => (tab.value === 'bundle' ? '' : report.value?.capabilities?.[current.value]))
const addError = ref('')
watch([tab, search, group, favoritesOnly, recentOnly], () => (limit.value = 18))
watch(tab, () => {
  search.value = ''
  group.value = '全部'
  recentOnly.value = false
  favoritesOnly.value = false
  qty.value = 1
})
watch([selected, cart, bundle], () => (business.value = ''), { deep: true })
onMounted(async () => {
  if (allowedTypes.value.length && !can('item')) {
    const v = allowedTypes.value[0]
    if (['exp', 'tech', 'ancient', 'relic'].includes(v)) {
      tab.value = 'growth'
      growth.value = v
    } else tab.value = v
  }
  await work(async () => {
    const [l, q] = await Promise.all([api<Resource[]>(sitePath() + '/library'), api(sitePath() + '/quota')])
    lib.value = l
    quota.value = q
  })
})
function selectAll() {
  selected.value = ready.value.map((p) => p.ref!)
}
function clear() {
  lines.value = []
  bundle.value = undefined
  business.value = ''
}
const starBusy = ref(false)
async function favorite(e: Entry) {
  if (starBusy.value) return
  starBusy.value = true
  const key = e.type + '/' + e.id
  try {
    const r = await api('app/catalog/favorite', { key })
    if (catalog.value) catalog.value.favorites = r.favorites
  } finally {
    starBusy.value = false
  }
}
function open(e: Entry) {
  single.value = e
  qty.value = 1
  level.value = 1
  eggMode.value = 'species'
  file.value = templates.value[0]?.label || ''
  addError.value = ''
}
function add(l: Line) {
  const fail = (msg: string) => {
    if (single.value) addError.value = msg
    else {
      error.value = msg
      say(msg)
    }
  }
  if (bundle.value) return fail('请先移除已选礼包')
  if (lines.value.length >= 24) return fail('每批最多 24 项')
  if (!Number.isSafeInteger(l.amount) || l.amount < 1 || l.amount > (site.value?.limits[l.kind]?.once || 1))
    return fail('请核对正整数数量及单次额度')
  if (l.kind === 'item' || ['exp', 'tech', 'ancient', 'relic'].includes(l.kind)) {
    const existing = lines.value.find((x) => x.kind === l.kind && x.id === l.id)
    if (existing) {
      if (existing.amount + l.amount > (site.value?.limits[l.kind]?.once || 1))
        return fail('合并后超过单次限额')
      existing.amount += l.amount
    } else lines.value.push(l)
  } else lines.value.push(l)
  single.value = undefined
  qty.value = 1
  say('已加入清单')
}
function submitLine() {
  const e = single.value!
  const line: Line = { kind: e.type, id: e.id, amount: e.type === 'item' ? qty.value : 1 }
  if (e.type === 'pal' || (e.type === 'egg' && eggMode.value === 'species')) line.level = level.value
  if (e.type === 'egg') {
    if (eggMode.value === 'species') line.species = species.value
    else line.file = file.value
  }
  add(line)
}
function useResource(r: Resource) {
  if (r.kind === 'bundle') {
    if (lines.value.length || bundle.value) {
      error.value = '请先清空清单再选择礼包'
      say(error.value)
      return
    }
    bundle.value = r
    return
  }
  add({ kind: 'template', file: r.label, amount: 1 })
}
const savingError = ref('')
function saveBundle() {
  const label = bundleName.value.trim()
  if (!label) return
  if (lib.value.some((x) => x.label === label && x.kind === 'bundle')) {
    savingError.value = '同名礼包已存在，请使用新名称或在礼包页面编辑'
    return
  }
  const r: Partial<Resource> = {
    kind: 'bundle',
    label,
    desc: bundleDesc.value.trim(),
    enabled: true,
    lines: copy(lines.value),
  }
  verifyBundle(r)
}
import { verify } from './api'
function verifyBundle(resource: Partial<Resource>) {
  verify(
    '保存并启用礼包',
    resource.label + ' · ' + resource.lines?.length + ' 条奖励，当前世界内可用。',
    async (proof) => {
      const r = await api<Resource>(sitePath() + '/library', {
        world: site.value?.world,
        revision: site.value?.revision,
        resource,
        proof,
      })
      lib.value.unshift(r)
      resourceDialog.value = false
      bundleName.value = ''
      bundleDesc.value = ''
      say('礼包已保存')
    },
  )
}
async function preview() {
  if (!catalog.value || !site.value?.world || !eligible.value) throw new Error('请检查目录、世界和在线目标')
  if (!business.value) business.value = randomID()
  const params = {
    site: site.value!.id,
    world: site.value!.world,
    catalog: catalog.value!.version,
    business: business.value,
    refs: [...selected.value],
    lines: bundle.value ? [] : copy(lines.value),
    bundle: bundle.value?.label,
    version: bundle.value?.version,
  }
  const result = await api<Order>('app/grants/preview', params)
  if (result.site !== activeID.value) return
  if (result.confirmed) {
    toOrder(result.id)
    return
  }
  if (result.result === 'expired') {
    business.value = ''
    throw new Error('预览过期，请重新预览')
  }
  order.value = result
}
function closePreview() {
  order.value = undefined
  business.value = ''
}
</script>
<template>
  <div class="stack roomy">
    <div v-if="!readySite || !allowedTypes.length" class="callout warn">
      <LockKeyhole />
      <span>
        {{ !readySite ? '需先核对原版世界与插件在线角色。' : '当前站点没有授予你发放权限。' }}
        仍可浏览物品库。
      </span>
      <button v-if="owner" class="link" @click="go('servers')">
        连接设置
        <ArrowRight />
      </button>
    </div>
    <div class="grant-grid">
      <div class="stack roomy">
        <section class="card pad stack">
          <div class="heading">
            <h2>
              <span class="step">1</span>
              选择在线角色
            </h2>
            <div class="row">
              <span class="muted text-sm">已选就绪 {{ eligible }} / {{ ready.length }}</span>
              <button class="link" @click="selectAll" :disabled="!ready.length">全部在线</button>
              <button class="link" :disabled="!selected.length" @click="selected = []">清除</button>
            </div>
          </div>
          <div class="search" v-if="ready.length > 6">
            <Search />
            <input v-model="searchPlayer" aria-label="搜索玩家" placeholder="昵称、账号尾号或公会" />
          </div>
          <div class="pick-list" v-if="candidate.length">
            <label
              class="pick"
              v-for="p in candidate"
              :class="{ chosen: selected.includes(p.ref!) }"
              :key="p.ref"
            >
              <input type="checkbox" v-model="selected" :value="p.ref" />
              <span class="pick-info">
                <b>{{ p.name }}</b>
                <small>{{ p.platform }} {{ p.hint }}</small>
                <small>
                  <span class="mono">#{{ p.ref?.slice(-6) }}</span>
                  · Lv.{{ p.level }}
                </small>
                <small>{{ p.guild || '未显示公会' }}</small>
              </span>
            </label>
          </div>
          <div v-else class="empty compact">
            <Users />
            <span>{{ ready.length ? '没有匹配的玩家' : '暂时没有可核对的在线角色' }}</span>
            <button class="link" @click="go('players')">
              玩家目录
              <ArrowRight />
            </button>
          </div>
          <div class="stack tight" v-if="offline.length">
            <p class="text-sm warning">
              有 {{ offline.length }} 名已选角色离线或状态变化，预计数量仅计入就绪目标。
            </p>
            <div class="chips">
              <button
                v-for="ref in offline"
                :key="ref"
                class="chip"
                @click="selected = selected.filter((x) => x !== ref)"
              >
                移除 {{ snap?.players.find((p) => p.ref === ref)?.name || '已选玩家' }} #{{ ref.slice(-6) }} ×
              </button>
            </div>
          </div>
        </section>
        <section class="card pad stack">
          <div class="heading">
            <h2>
              <span class="step">2</span>
              添加奖励
            </h2>
            <small class="muted" v-if="!site?.demo">目录 {{ catalog?.version }}</small>
          </div>
          <div class="tabs">
            <button v-for="(label, k) in tabs" :key="k" :class="{ active: tab === k }" @click="tab = k">
              {{ label }}
            </button>
          </div>
          <p class="muted text-sm" v-if="trouble">
            {{ trouble }}
            <template v-if="quota[current]">
              · 今日已用 {{ fmt(quota[current].actor) }} / {{ fmt(site?.limits[current]?.actor) }}
            </template>
          </p>
          <template v-if="['item', 'pal', 'egg'].includes(tab)">
            <div class="row">
              <div class="search grow">
                <Search />
                <input aria-label="搜索目录" v-model="search" placeholder="搜索中文名、别名或 ID" />
              </div>
              <button
                class="icon border"
                title="仅看收藏"
                aria-label="仅看收藏"
                :class="{ selected: favoritesOnly }"
                @click="
                  () => {
                    favoritesOnly = !favoritesOnly
                    recentOnly = false
                  }
                "
              >
                <Star />
              </button>
              <button
                class="icon border"
                title="最近使用"
                aria-label="最近使用"
                :class="{ selected: recentOnly }"
                @click="
                  () => {
                    recentOnly = !recentOnly
                    favoritesOnly = false
                  }
                "
              >
                <History />
              </button>
            </div>
            <div class="chips" v-if="tab === 'item'">
              <button
                v-for="c in categories"
                :key="c"
                class="chip"
                :class="{ active: group === c }"
                @click="group = c"
              >
                {{ c }}
              </button>
            </div>
            <div class="item-grid">
              <div class="item" v-for="e in choices.slice(0, limit)" :key="e.id">
                <button class="item-main" :title="e.name + ' · ' + e.id" @click="open(e)">
                  <ItemIcon :kind="e.type" :id="e.id" />
                  <div class="truncate">
                    <b>{{ e.name }}</b>
                    <small>{{ e.id }}</small>
                  </div>
                </button>
                <button
                  class="star"
                  :disabled="starBusy"
                  :aria-label="'收藏' + e.name"
                  :class="{ fav: catalog?.favorites.includes(e.type + '/' + e.id) }"
                  @click="work(() => favorite(e))"
                >
                  <Star />
                </button>
              </div>
            </div>
            <p class="muted text-sm" v-if="choices.length">
              已显示 {{ Math.min(limit, choices.length) }} / {{ choices.length }}　
              <button class="link" v-if="choices.length > limit" @click="limit += 36">显示更多</button>
            </p>
            <div class="empty" v-else>
              <Search />
              没有符合条件的条目
            </div>
          </template>
          <template v-else-if="tab === 'growth'">
            <form
              @submit.prevent="add({ kind: growth, amount: qty, id: growth === 'relic' ? relic : undefined })"
              class="stack"
            >
              <label>
                成长类型
                <select v-model="growth" @change="qty = 1">
                  <option v-for="k in ['exp', 'tech', 'ancient', 'relic']" :key="k" :value="k">
                    {{ kinds[k] }}
                  </option>
                </select>
              </label>
              <label v-if="growth === 'relic'">
                遗物类型
                <select v-model="relic">
                  <option v-for="(label, k) in relicNames" :key="k" :value="k">{{ label }} · {{ k }}</option>
                </select>
              </label>
              <label>
                每人增加值
                <input type="number" v-model.number="qty" min="1" :max="lineMax" required />
              </label>
              <p class="callout">按当前数值增加，单次最多 {{ fmt(lineMax) }}。不会替换已有进度。</p>
              <button class="primary" :disabled="!!bundle || !can(growth)">
                <Plus />
                加入清单
              </button>
            </form>
          </template>
          <template v-else>
            <div class="split-line" v-for="r in resources" :key="r.label">
              <div class="grow wrap">
                <b>{{ r.label }} · v{{ r.version }}</b>
                <small>{{ r.desc }}</small>
                <small v-if="r.draft">{{ nameFor('pal', r.draft.PalID) }} · Lv.{{ r.draft.Level }}</small>
                <small v-for="(l, i) in r.lines" :key="i">{{ lineName(l) }} × {{ l.amount }}</small>
              </div>
              <button @click="useResource(r)">
                <Plus />
                选择
              </button>
            </div>
            <div class="empty" v-if="!resources.length">
              <Gift />
              当前世界还没有可用的{{ tabs[tab] }}
              <button v-if="owner" class="link" @click="go('assets')">
                管理礼包与模板
                <ArrowRight />
              </button>
            </div>
          </template>
        </section>
      </div>
      <button v-if="cart.length" type="button" class="mobile-jump primary" @click="jumpToCart">
        <PackageOpen />
        清单 {{ cart.length }} 项 · {{ eligible }} 人
        <ArrowRight />
      </button>
      <aside ref="cartEl" class="card pad stack order-box">
        <div class="heading">
          <h2>
            <span class="step">3</span>
            发放清单
          </h2>
          <button v-if="cart.length" class="link" @click="clear">清空</button>
        </div>
        <div class="soft-box kv">
          <span>站点</span>
          <b>{{ site?.name }}</b>
          <span>角色</span>
          <b>{{ eligible }} 人</b>
          <template v-if="bundle">
            <span>礼包</span>
            <b>{{ bundle.label }} v{{ bundle.version }}</b>
          </template>
        </div>
        <div class="empty" v-if="!cart.length">
          <PackageOpen />
          <b>清单为空</b>
          <small>从左侧或上方的目录选择奖励</small>
        </div>
        <div v-for="(l, i) in cart" :key="i" class="cart-line">
          <ItemIcon :kind="l.kind" :id="l.id" />
          <div class="grow">
            <b>{{ lineName(l) }}</b>
            <small class="wrap">{{ lineNote(l) }}</small>
            <small>每人 {{ fmt(l.amount) }} · 共 {{ fmt(l.amount * eligible) }}</small>
          </div>
          <button class="icon" v-if="!bundle" @click="lines.splice(i, 1)" aria-label="移除明细">
            <Trash2 />
          </button>
        </div>
        <button
          class="subtle"
          v-if="owner && lines.length && site?.world && !report?.drift"
          @click="
            () => {
              resourceDialog = true
              savingError = ''
            }
          "
        >
          <Gift />
          另存为礼包
        </button>
        <p v-if="disabled" class="text-sm warning">部分明细尚未授权或连接异常。</p>
        <button
          class="primary tall"
          :disabled="loading || !readySite || !eligible || !cart.length || !catalog || disabled"
          @click="work(preview)"
        >
          预览发放
          <ArrowRight />
        </button>
        <small class="muted">预览后还需确认。名单将固定，新增在线玩家不会自动加入。</small>
      </aside>
    </div>
    <DialogBox v-if="single" :title="'添加' + tabs[single.type]" @close="single = undefined">
      <form class="stack" @submit.prevent="submitLine">
        <div class="row">
          <ItemIcon :kind="single.type" :id="single.id" />
          <div class="grow wrap">
            <h2>{{ single.name }}</h2>
            <small>{{ single.id }}</small>
          </div>
          <button class="icon" type="button" aria-label="复制 ID" @click="clipboard(single.id)">
            <Copy />
          </button>
        </div>
        <template v-if="single.type === 'item'">
          <label>
            每人数量
            <input type="number" v-model.number="qty" required min="1" :max="lineMax" autofocus />
          </label>
          <div class="chips">
            <button
              type="button"
              v-for="v in [1, 10, 100, 500].filter((i) => i <= lineMax)"
              :key="v"
              class="chip"
              :class="{ active: qty === v }"
              @click="qty = v"
            >
              {{ v }}
            </button>
          </div>
          <p class="muted">单次上限 {{ fmt(lineMax) }} · 本次预计 {{ fmt(qty * eligible) }}</p>
        </template>
        <template v-if="single.type === 'egg'">
          <label>
            蛋中内容
            <select v-model="eggMode">
              <option value="species">按种类</option>
              <option value="file" :disabled="!templates.length || !can('template')">已批准模板</option>
            </select>
          </label>
          <label v-if="eggMode === 'species'">
            帕鲁种类
            <select v-model="species" required>
              <option v-for="p in speciesOptions" :key="p.id" :value="p.id">{{ p.name }} · {{ p.id }}</option>
            </select>
          </label>
          <label v-else>
            模板
            <select v-model="file" required>
              <option v-for="r in templates" :key="r.label" :value="r.label">
                {{ r.label }} v{{ r.version }}
              </option>
            </select>
          </label>
        </template>
        <label v-if="single.type === 'pal' || (single.type === 'egg' && eggMode === 'species')">
          等级（1 至 65）
          <input type="number" min="1" max="65" required v-model.number="level" />
        </label>
        <p v-if="addError" class="callout danger">{{ addError }}</p>
        <p v-if="!can(single.type)" class="callout warn">当前仅可查看，尚未获准发放。</p>
        <button class="primary tall" :disabled="!can(single.type) || !!bundle">
          <Plus />
          加入清单
        </button>
      </form>
    </DialogBox>
    <DialogBox v-if="resourceDialog" title="将当前清单保存为礼包" @close="resourceDialog = false">
      <form @submit.prevent="saveBundle" class="stack">
        <label>
          名称
          <input v-model.trim="bundleName" required maxlength="48" />
        </label>
        <label>
          说明
          <input v-model.trim="bundleDesc" maxlength="160" />
        </label>
        <p class="warning" v-if="savingError">{{ savingError }}</p>
        <button class="primary">保存并启用</button>
      </form>
    </DialogBox>
    <Preview v-if="order" :order="order" @close="closePreview" />
  </div>
</template>
