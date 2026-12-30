<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RefreshCw, TentTree, ChevronRight, Users } from '@lucide/vue'
import { api, sitePath, loading, work } from './api'
import { type Guild, stamp } from './model'
import DialogBox from './DialogBox.vue'
import Stats from './Stats.vue'
interface Pin {
  name: string
  x: number
  y: number
  online?: boolean
  hint?: string
  ref?: string
}
const layer = ref<'camp' | 'online' | 'offline'>('camp')
const data = ref<{
    list: Guild[]
    calibrated: boolean
    errorUnits: number
    at: number
    rosterAt: number
    positions: Pin[]
  }>(),
  selected = ref<Guild>()
const points = computed<Pin[]>(() =>
  layer.value === 'camp'
    ? camps.value
    : (data.value?.positions || []).filter((p) => p.online === (layer.value === 'online')),
)
const camps = computed(
  () =>
    data.value?.list.flatMap(({ guild: g }) =>
      (g.camps || [])
        .filter((c) => c.map_pos?.x != null && c.map_pos?.y != null)
        .map((c) => ({ name: g.name, ...c.map_pos })),
    ) || [],
)
const range = computed(
  () => Math.max(100, ...points.value.map((p) => Math.max(Math.abs(p.x), Math.abs(p.y)))) * 1.2,
)
async function load() {
  data.value = await api(sitePath() + '/guilds')
}
async function open(g: Guild) {
  selected.value = await api<Guild>(sitePath() + '/guilds?ref=' + g.ref)
}
onMounted(() => void work(load))
</script>
<template>
  <div class="stack roomy">
    <div class="heading">
      <div>
        <h2>公会与据点</h2>
        <small class="muted">需要 REST.Guilds.Read 和 REST.Guild.Read 权限</small>
      </div>
      <button :disabled="loading" @click="work(load)">
        <RefreshCw />
        刷新
      </button>
    </div>
    <p v-if="!data" class="callout">没有当前世界的可用公会数据。</p>
    <template v-else>
      <div class="columns">
        <div class="card pad stack">
          <div class="heading">
            <h2>公会列表</h2>
            <small>{{ stamp(data.at) }}</small>
          </div>
          <button
            class="receipt-row divided"
            v-for="g in data.list"
            :key="g.ref"
            @click="work(() => open(g))"
          >
            <span class="tile"><TentTree /></span>
            <div class="grow">
              <b>{{ g.guild.name }} · Lv.{{ g.guild.level }}</b>
              <small>会长 {{ g.guild.admin?.name || '未知' }} · {{ g.guild.member_count }} 名成员</small>
            </div>
            <span>{{ g.guild.camps?.length || 0 }} 个据点</span>
            <ChevronRight />
          </button>
          <div v-if="!data.list.length" class="empty">
            <Users />
            暂无公会
          </div>
        </div>
        <div class="card pad stack">
          <div class="heading">
            <h2>坐标</h2>
            <div class="segment">
              <button
                v-for="l in ['camp', 'online', 'offline'] as const"
                :key="l"
                :class="{ active: layer === l }"
                @click="layer = l"
              >
                {{ l === 'camp' ? '据点' : l === 'online' ? '在线' : '离线' }}
              </button>
            </div>
          </div>
          <p class="text-sm muted" v-if="layer !== 'camp'">
            名单采集于 {{ stamp(data.rosterAt) }}。{{
              layer === 'offline' ? '离线坐标是插件记录的最后位置，非实时位置。' : '仅显示双方已核对的角色。'
            }}
          </p>
          <div v-if="!points.length" class="empty compact">当前图层暂无可核实的坐标</div>
          <div
            v-if="data.calibrated && points.length"
            class="mapgrid"
            role="img"
            aria-label="据点相对坐标网格"
          >
            <span
              class="mapdot"
              v-for="(p, i) in points"
              :title="p.name + ' · ' + p.x + ', ' + p.y"
              :key="i"
              :style="{ left: 50 + (50 * p.x) / range + '%', top: 50 - (50 * p.y) / range + '%' }"
            >
              {{ i + 1 }}
            </span>
          </div>
          <p class="muted text-sm">
            {{
              data.calibrated
                ? '插件坐标对校验通过 · 最大偏差 ' + data.errorUnits.toFixed(2) + '，网格只表示相对位置。'
                : '缺少至少五组有效坐标或误差超限，暂时只展示坐标表。'
            }}
          </p>
          <div v-for="(p, i) in points" :key="i" class="split-line">
            <span>
              {{ i + 1 }} · {{ p.name }}
              <small v-if="p.ref">{{ p.hint }} #{{ p.ref.slice(-6) }}</small>
            </span>
            <code>{{ p.x.toFixed(1) }}, {{ p.y.toFixed(1) }}</code>
          </div>
        </div>
      </div>
    </template>
    <DialogBox v-if="selected" :title="selected.guild.name" @close="selected = undefined">
      <div class="stack">
        <h3>会长 · {{ selected.guild.admin.name }}</h3>
        <Stats title="公会仓库" :data="selected.guild.items" />
        <Stats title="远征任务" :data="selected.guild.expeditions" />
        <Stats title="研究进度" :data="selected.guild.laboratory" />
        <div class="split-line" v-for="(m, i) in selected.guild.members" :key="i">
          <b>{{ m.player_name }}</b>
          <small>{{ m.status }}</small>
        </div>
        <section v-for="(c, i) in selected.guild.camps" :key="i">
          <div class="split-line">
            <span>据点 {{ i + 1 }} · Lv.{{ c.level }} {{ c.state }}</span>
            <code>{{ c.map_pos?.x }}, {{ c.map_pos?.y }}</code>
          </div>
          <small v-if="c.id" class="muted wrap">{{ c.id }}</small>
          <small v-if="c.buildings" class="muted wrap">{{ c.buildings }}</small>
          <div v-for="(worker, n) in c.pals" :key="n">
            <b>
              {{ worker.name }}
              <template v-if="worker.count">· Lv.{{ worker.count }}</template>
            </b>
            <small>{{ worker.note }}</small>
            <Stats title="据点工作帕鲁" :data="worker.attributes" />
          </div>
        </section>
      </div>
    </DialogBox>
  </div>
</template>
