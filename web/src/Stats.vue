<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { relicNames } from './model'
const props = defineProps<{ data?: Record<string, string> | null; title: string; expanded?: boolean }>()
const q = ref(''),
  take = ref(42)
watch(
  () => props.data,
  () => {
    q.value = ''
    take.value = 42
  },
)
const names: Record<string, string> = {
  ...relicNames,
  Gender: '性别',
  gender: '性别',
  Exp: '经验',
  Shiny: '闪光',
  shiny: '闪光',
  Skill: '技能',
  PartnerSkillLevel: '伙伴技能等级',
  CondensedPals: '凝缩数量',
  UnusedStatusPoints: '未用属性点',
  FriendshipPoints: '好感度',
  friendship: '好感度',
  PhysicalHealth: '健康状态',
  WorkerSick: '生病状态',
  ImportedCharacter: '导入角色',
  HP: '生命',
  MP: '魔力',
  SP: '体力',
  Shield: '护盾',
  Hunger: '饱食度',
  MaxHunger: '最大饱食度',
  SAN: 'SAN 值',
  Support: '辅助',
  CraftSpeed: '制作速度',
  PalSouls: '帕鲁之魂',
  IVs: '个体值',
  ActiveSkills: '主动技能',
  LearntSkills: '已掌握技能',
  ExtraWorkSuitabilities: '工作适应性',
  DisableWorkPreferences: '停用工作',
  team_slot_index: '队伍位置',
  page: '终端页码',
  slot: '格位',
  base_camp_slot_index: '据点格位',
  SkinId: '皮肤',
  skin_id: '皮肤',
  phisical_health: '健康状态',
  physical_health: '健康状态',
  worker_sick: '生病状态',
  imported: '导入角色',
  san: 'SAN 值',
  active_skills: '主动技能',
  learnt_skills: '已掌握技能',
  UniqueNPCID: 'NPC 编号',
  current: '已用',
  max: '容量',
  count: '数量',
  item_id: '物品编号',
  finished: '已完成',
  missions: '任务',
  current_research: '当前课题',
  researches: '研究项目',
  work_amount: '研究量',
  required_work_amount: '所需研究量',
  percentage: '进度（%）',
  towerBossDefeatCounts: '高塔首领',
  normalBossDefeatFlags: '普通首领',
  raidBossDefeatCounts: '突袭首领',
  totalBossDefeatCount: '首领击败总数',
  predatorDefeatCount: '掠食者',
  tribeCaptureCount: '捕捉总数',
  palCaptureCounts: '捕捉数量',
  palCaptureBonusCounts: '捕捉奖励',
  palButcherCounts: '解体数量',
  craftItemCounts: '制作数量',
  normalDungeonClearCount: '普通地下城',
  fixedDungeonClearCount: '固定地下城',
  oilrigClearCount: '油田通关',
  palRankUpCounts: '升星',
  arenaSoloClearCounts: '竞技场',
  npcTalkCounts: 'NPC 对话',
  fishingCounts: '钓鱼',
  foundTreasureCount: '宝箱',
  campConqueredCount: '营地征服',
  firstFishingComplete: '首次钓鱼',
}
function label(k: string) {
  return k.replace(/[A-Za-z_]+/g, (part) => names[part] || part)
}
const all = computed(() => Object.entries(props.data || {}))
const shown = computed(() =>
  all.value.filter(([k, v]) =>
    (k + ' ' + label(k) + ' ' + v).toLowerCase().includes(q.value.toLowerCase().trim()),
  ),
)
</script>
<template>
  <details class="stats-fold" v-if="all.length" :open="expanded">
    <summary>
      {{ title }}
      <small>{{ all.length }}</small>
    </summary>
    <div class="stack tight">
      <input
        v-if="all.length > 12 || q"
        type="search"
        placeholder="筛选字段、名称或 ID"
        v-model="q"
        @input="take = 42"
        :aria-label="'筛选' + title"
      />
      <div class="data-line" v-for="[k, v] in shown.slice(0, take)" :key="k">
        <span :title="k">{{ label(k) }}</span>
        <b>{{ v }}</b>
      </div>
      <button v-if="shown.length > take" @click="take += 60">继续查看</button>
    </div>
  </details>
</template>
