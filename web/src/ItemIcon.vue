<script setup lang="ts">
import { computed } from 'vue'
import {
  Axe,
  Coins,
  Drumstick,
  Egg,
  Feather,
  Gem,
  Leaf,
  Package,
  PawPrint,
  Scroll,
  Shield,
  Sparkles,
  Sword,
  Crosshair,
  Box,
  CircleDot,
} from '@lucide/vue'
import { entryMap } from './api'
const p = defineProps<{ kind: string; id?: string }>()
const category = computed(() => entryMap.value.get(p.kind + '/' + p.id)?.category || p.kind)
const graphic = computed(
  () =>
    (
      ({
        货币: Coins,
        物品: Package,
        武器: Sword,
        技能: Sparkles,
        帕鲁蛋: Egg,
        补给: Drumstick,
        装备: Shield,
        工具: Axe,
        设计图: Scroll,
        弹药: Crosshair,
        帕鲁球: CircleDot,
        帕鲁: PawPrint,
        template: PawPrint,
        exp: Sparkles,
        tech: Feather,
        ancient: Gem,
        relic: Gem,
      }) as Record<string, any>
    )[category.value] || (p.id === 'Wood' ? Leaf : Box),
)
</script>
<template>
  <span :class="['item-icon', 'ic' + ((id || kind).charCodeAt(0) % 5), { gold: id === 'Money' }]">
    <component :is="graphic" />
  </span>
</template>
