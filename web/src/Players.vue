<script setup lang="ts">
import { ref, computed } from 'vue'
import { Users, Search, PackageOpen, RefreshCw, ChevronRight } from '@lucide/vue'
import { type Player, type Detail, presence, stamp, tone } from './model'
import { players, api, sitePath, playerHint, toGrant, canGrant, canRead, message, snap } from './api'
import DialogBox from './DialogBox.vue'
import Stats from './Stats.vue'
const term = ref(''),
  state = ref('all'),
  selected = ref<Player>(),
  detail = ref<Detail>(),
  tab = ref('player'),
  pending = ref(false),
  failure = ref(''),
  limit = ref(60)
const list = computed(() =>
  players.value.filter(
    (p) =>
      (state.value === 'all' || p.state === state.value) &&
      [p.name, p.guild, playerHint(p)].join(' ').toLowerCase().includes(term.value.trim().toLowerCase()),
  ),
)
const tabs: Record<string, string> = {
  player: '概况',
  items: '背包',
  pals: '帕鲁',
  techs: '科技',
  progression: '进度',
  timeline: '时间线',
}
let seq = 0
async function query(t: string, fresh = false) {
  tab.value = t
  detail.value = undefined
  pending.value = true
  failure.value = ''
  const n = ++seq
  try {
    const d = await api<Detail>(
      sitePath() + '/players/' + selected.value!.ref + '/' + t + (fresh ? '?fresh=1' : ''),
    )
    if (n === seq) detail.value = d
  } catch (e) {
    if (n === seq) failure.value = message(e)
  } finally {
    if (n === seq) pending.value = false
  }
}
function open(p: Player) {
  if (!p.ref || !canRead.value) return
  selected.value = p
  void query('player')
}
</script>
<template>
  <div class="stack roomy">
    <section class="card pad stack">
      <div class="heading">
        <h2>
          角色名册
          <span class="count">{{ players.length }}</span>
        </h2>
        <span class="muted text-sm">在线 {{ snap?.count ?? '未知' }} · {{ stamp(snap?.at) }}</span>
      </div>
      <div class="row">
        <div class="search grow">
          <Search />
          <input v-model="term" placeholder="搜索昵称、平台、尾号、公会" aria-label="搜索玩家" />
        </div>
        <select v-model="state" aria-label="筛选玩家状态">
          <option value="all">全部状态</option>
          <option v-for="(v, k) in presence" :key="k" :value="k">{{ v }}</option>
        </select>
      </div>
      <p class="muted text-sm">
        同名玩家请核对平台尾号与角色编号。只有两端身份一致且已就绪的角色可选为目标。
      </p>
    </section>
    <section class="card">
      <div class="player-line divided" v-for="(p, i) in list.slice(0, limit)" :key="p.ref || i">
        <span class="avatar" :class="'av' + (i % 5)">{{ p.name[0] }}</span>
        <div class="grow wrap">
          <b>{{ p.name }}</b>
          <small>{{ playerHint(p) }}</small>
          <small>
            {{ p.guild || '未显示公会' }} · {{ p.level ? 'Lv.' + p.level : '等级未知' }}
            {{ p.seen ? ' · ' + stamp(p.seen) : '' }}
          </small>
        </div>
        <div class="row tight">
          <span class="pill" :class="tone(p.state)">{{ presence[p.state] }}</span>
          <button class="small subtle" v-if="canGrant" :disabled="!p.ready" @click="toGrant([p.ref!])">
            <PackageOpen />
            <span class="optional">发放</span>
          </button>
          <button
            class="icon"
            v-if="canRead"
            :disabled="!p.ref"
            @click="open(p)"
            :aria-label="'查看' + p.name"
          >
            <ChevronRight />
          </button>
        </div>
      </div>
      <div class="empty" v-if="!list.length">
        <Users />
        {{ snap?.count === null ? '来源不可用，无法判断在线状态' : '没有匹配的角色' }}
      </div>
      <div v-if="list.length > limit" class="pad"><button @click="limit += 60">加载更多</button></div>
    </section>
    <DialogBox v-if="selected" :title="selected.name + ' · 角色详情'" wide @close="selected = undefined">
      <div class="stack">
        <div class="heading">
          <div>
            <b>{{ playerHint(selected) }}</b>
            <small>{{ selected.guild }} · {{ presence[selected.state] }}</small>
          </div>
          <button v-if="selected.ready && canGrant" @click="toGrant([selected.ref!])">
            <PackageOpen />
            发放
          </button>
        </div>
        <div class="tabs">
          <button v-for="(label, k) in tabs" :key="k" :class="{ active: tab === k }" @click="query(k)">
            {{ label }}
          </button>
        </div>
        <div class="heading">
          <small class="muted">
            {{ detail?.at ? '采集于 ' + stamp(detail.at, true) : '按需读取 · 已授权详情保留七天' }}
          </small>
          <button class="icon" aria-label="刷新详情" @click="query(tab, true)">
            <RefreshCw :class="{ spin: pending }" />
          </button>
        </div>
        <div v-if="failure" class="callout warn">{{ failure }}</div>
        <div class="callout warn" v-if="detail?.stale">
          {{ detail.error }} · {{ detail.permission }}。{{
            detail.data ? '显示最近完整快照。' : detail.expired ? '历史详情已到期。' : '没有可用快照。'
          }}
        </div>
        <template v-if="detail?.data">
          <div class="kv" v-if="detail.data.values">
            <template v-for="(v, k) in detail.data.values" :key="k">
              <span>{{ k }}</span>
              <b>{{ v }}</b>
            </template>
          </div>
          <Stats v-for="(group, key) in detail.data.sections" :key="key" :title="String(key)" :data="group" />
          <div v-for="(row, i) in detail.data.rows" :key="i" class="detail-entry">
            <div class="split-line">
              <div class="grow wrap">
                <b>{{ row.name }}</b>
                <small>{{ row.id }} {{ row.note }}</small>
              </div>
              <span class="pill neutral">{{ row.group }}</span>
              <b v-if="row.count">{{ tab === 'pals' ? 'Lv.' : '×' }} {{ row.count }}</b>
            </div>
            <Stats
              v-if="row.attributes"
              :title="(row.name || '帕鲁') + ' · 属性和技能'"
              :data="row.attributes"
            />
          </div>
          <p v-if="detail.data.position?.x != null && detail.data.position?.y != null" class="text-sm muted">
            采集时地图坐标　{{ detail.data.position.x }}, {{ detail.data.position.y }}
          </p>
          <p v-if="!detail.data.rows.length && !detail.data.values" class="muted">已成功读取，此项为空。</p>
        </template>
        <template v-if="detail?.timeline">
          <div class="split-line" v-for="(ev, i) in detail.timeline" :key="i">
            <span>
              {{ ev.event === 'join' ? '上线' : ev.event === 'leave' ? '离线' : '连接中断 · 状态未知' }}
            </span>
            <small>{{ stamp(ev.at, true) }}</small>
          </div>
          <p v-if="!detail.timeline.length">近 30 天还没有可确认的变化。</p>
        </template>
      </div>
    </DialogBox>
  </div>
</template>
