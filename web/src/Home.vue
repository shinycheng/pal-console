<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  ArrowRight,
  Users,
  Activity,
  TentTree,
  Clock3,
  Globe,
  PackageOpen,
  ArrowUpRight,
  ChevronRight,
  TriangleAlert,
  Server,
  ShieldCheck,
} from '@lucide/vue'
import {
  site,
  report,
  snap,
  players,
  canGrant,
  access,
  owner,
  go,
  toGrant,
  playerHint,
  dataError,
} from './api'
import { clock, duration, fmt } from './model'
import Landscape from './Landscape.vue'
const m = computed(() => snap.value!.metrics)
const list = computed(() =>
  players.value.filter((p) => p.state === 'online' || p.state === 'pending').slice(0, 6),
)
const chart = computed(() => report.value?.series || [])
const mode = ref<'online' | 'fps'>('online')
const graph = computed(() => {
  const series = chart.value.map((p) => p[mode.value])
  const maxVal =
    mode.value === 'fps' ? Math.max(60, ...series) : Math.max(4, Math.ceil(Math.max(0, ...series) / 4) * 4)
  const points = series.map((n, i) => [
    10 + (i * 560) / Math.max(1, series.length - 1),
    147 - (134 * n) / maxVal,
  ])
  const line = points.map(([x, y], i) => (i ? 'L' : 'M') + x + ',' + y).join(' ')
  return {
    maxVal,
    points,
    line,
    fill: line + ' L570,147 L10,147 Z',
    peak: series.length ? Math.max(...series) : null,
  }
})
const healthy = computed(
  () => !dataError.value && snap.value?.codes?.info === 'ok' && snap.value?.codes?.players === 'ok',
)
</script>
<template>
  <div class="stack roomy" v-if="site && snap">
    <div class="hero card">
      <Landscape />
      <div class="hero-inner">
        <span class="status-text">
          <i :class="{ off: !healthy }"></i>
          {{ healthy ? '原版在线' : '原版状态未知' }}
        </span>
        <h2>{{ site.name }}</h2>
        <p>{{ snap.name || '未获取游戏服名称' }}　·　{{ snap.game || '未知版本' }}</p>
        <div class="row">
          <button v-if="canGrant" class="primary" @click="toGrant([])">
            <PackageOpen />
            物资发放
            <ArrowRight />
          </button>
          <button v-if="access !== 'observer'" class="ghost" @click="go('players')">
            玩家目录
            <ArrowUpRight />
          </button>
        </div>
      </div>
    </div>
    <div class="stats">
      <section class="card metric">
        <div>
          <span>在线玩家</span>
          <Users />
        </div>
        <strong>
          {{ fmt(snap.count) }}
          <em>/ {{ fmt(m.maxplayernum) }}</em>
        </strong>
        <small :class="{ warning: snap.disagree }">
          {{ snap.disagree ? '两份人数暂时不一致' : snap.count === null ? '名单不可用' : '以原版名单为准' }}
        </small>
      </section>
      <section class="card metric">
        <div>
          <span>服务器帧率</span>
          <Activity />
        </div>
        <strong>
          {{ fmt(m.serverfps) }}
          <em>FPS</em>
        </strong>
        <small>帧耗时 {{ m.serverfps == null ? '—' : m.serverframetime.toFixed(2) }} ms</small>
      </section>
      <section class="card metric">
        <div>
          <span>据点数量</span>
          <TentTree />
        </div>
        <strong>
          {{ m.serverfps == null ? '—' : m.basecampnum }}
          <em>个</em>
        </strong>
        <small>世界天数 {{ m.serverfps == null ? '—' : m.days }}</small>
      </section>
      <section class="card metric">
        <div>
          <span>运行时长</span>
          <Clock3 />
        </div>
        <strong>
          {{ m.uptime ? Math.floor(m.uptime / 3600) : '—' }}
          <em>小时</em>
        </strong>
        <small>{{ duration(m.uptime) }}</small>
      </section>
    </div>
    <div class="columns">
      <section class="card pad">
        <div class="heading">
          <h2>运行趋势</h2>
          <div class="segment">
            <button :class="{ active: mode === 'online' }" @click="mode = 'online'">在线</button>
            <button :class="{ active: mode === 'fps' }" @click="mode = 'fps'">帧率</button>
          </div>
        </div>
        <div class="row muted text-sm">最近 {{ chart.length }} 个采样点　峰值 {{ fmt(graph.peak) }}</div>
        <div class="chart" v-if="chart.length >= 2">
          <div class="axis">
            <span v-for="n in 5" :key="n">{{ ((graph.maxVal * (5 - n)) / 4).toFixed(0) }}</span>
          </div>
          <svg
            role="img"
            :aria-label="mode === 'online' ? '在线人数曲线' : '服务器帧率曲线'"
            viewBox="0 0 580 154"
            preserveAspectRatio="none"
          >
            <defs>
              <linearGradient id="area" x1="0" y1="0" x2="0" y2="1">
                <stop stop-color="#58b49b" stop-opacity=".38" />
                <stop offset="1" stop-color="#58b49b" stop-opacity=".02" />
              </linearGradient>
            </defs>
            <path
              v-for="n in 5"
              :key="n"
              :d="'M10 ' + (13 + (n - 1) * 33.5) + 'H570'"
              stroke="#e6ebe9"
              stroke-dasharray="4 4"
            />
            <path :d="graph.fill" fill="url(#area)" />
            <path
              :d="graph.line"
              fill="none"
              stroke="#16836c"
              stroke-width="2.5"
              vector-effect="non-scaling-stroke"
              stroke-linejoin="round"
            />
            <circle
              v-for="([x, y], i) in graph.points"
              :key="i"
              :cx="x"
              :cy="y"
              :r="i === graph.points.length - 1 ? 4 : 2"
              fill="#11765f"
            >
              <title>{{ clock(chart[i].at) }} · {{ chart[i][mode] }}</title>
            </circle>
          </svg>
          <div class="chart-times">
            <span>{{ clock(chart[0]?.at) }}</span>
            <span>{{ clock(chart.at(-1)?.at) }}</span>
          </div>
        </div>
        <div class="empty" v-else>
          <Activity />
          <p>累积两个有效样本后展示趋势</p>
        </div>
      </section>
      <section class="card pad stack tight">
        <div class="heading">
          <h2>接入状态</h2>
          <button v-if="owner" class="link" @click="go('servers')">
            诊断
            <ChevronRight />
          </button>
        </div>
        <div
          class="system"
          v-for="s in [
            { k: 'info', name: '游戏服务器', version: snap.game, icon: Server },
            {
              k: 'version',
              name: 'PalDefender',
              version: snap.plugin + (snap.pluginOnline != null ? ' · 插件在线 ' + snap.pluginOnline : ''),
              icon: ShieldCheck,
            },
          ]"
          :key="s.k"
        >
          <div class="tile"><component :is="s.icon" /></div>
          <div class="grow">
            <b>{{ s.name }}</b>
            <small>{{ s.version || '版本未知' }}</small>
          </div>
          <span class="pill" :class="snap.codes[s.k] === 'ok' ? 'good' : 'warn'">
            {{ snap.codes[s.k] === 'ok' ? '已连接' : snap.codes[s.k] === 'disabled' ? '未配置' : '异常' }}
          </span>
        </div>
        <div class="system">
          <div class="tile"><Globe /></div>
          <div class="grow">
            <b>世界校验</b>
            <small>{{ snap.world ? snap.world.slice(0, 12).toUpperCase() + '…' : '未获得世界标识' }}</small>
          </div>
          <span
            class="pill"
            :class="site.paired && site.world === snap.world && !report?.drift ? 'good' : 'warn'"
          >
            {{ site.paired && site.world === snap.world && !report?.drift ? '已配对' : '待核对' }}
          </span>
        </div>
      </section>
    </div>
    <button class="callout warn" v-if="report?.unresolved" @click="go('history')">
      <TriangleAlert />
      有 {{ report.unresolved }} 条回执待核实，请先对账。
      <ChevronRight />
    </button>
    <section class="card" v-if="access !== 'observer'">
      <div class="heading pad">
        <h2>
          在线玩家
          <span class="count">{{ fmt(snap.count) }}</span>
        </h2>
        <button class="link" @click="go('players')">
          查看全部
          <ArrowRight />
        </button>
      </div>
      <div v-for="(p, i) in list" :key="p.ref || i" class="player-line divided">
        <span class="avatar" :class="'av' + (i % 5)">{{ p.name[0] }}</span>
        <div class="grow">
          <b>{{ p.name }}</b>
          <small>{{ playerHint(p) }}</small>
        </div>
        <span class="optional">{{ p.guild || '—' }}</span>
        <span>Lv. {{ p.level || '—' }}</span>
        <button v-if="canGrant" class="subtle small" :disabled="!p.ready" @click="toGrant([p.ref!])">
          <PackageOpen />
          发放
        </button>
      </div>
      <div v-if="!list.length" class="empty">
        <Users />
        <p>{{ snap.count === 0 ? '当前没有玩家在线' : '名单暂不可用' }}</p>
      </div>
    </section>
  </div>
</template>
