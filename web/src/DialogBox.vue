<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { X } from '@lucide/vue'
const props = defineProps<{ title: string; wide?: boolean; fixed?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const dlg = ref<HTMLDialogElement>()
onMounted(() => dlg.value?.showModal())
onBeforeUnmount(() => dlg.value?.close())
function dismiss() {
  if (!props.fixed) emit('close')
}
</script>
<template>
  <Teleport to="body">
    <dialog ref="dlg" :class="{ wide }" :aria-label="title" @cancel.prevent="dismiss">
      <header class="dialog-head">
        <h2>{{ title }}</h2>
        <button type="button" v-if="!fixed" class="icon" @click="dismiss" aria-label="关闭"><X /></button>
      </header>
      <div class="dialog-body"><slot /></div>
    </dialog>
  </Teleport>
</template>
