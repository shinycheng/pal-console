<script setup lang="ts">
import { ref } from 'vue'
import { ShieldCheck } from '@lucide/vue'
import DialogBox from './DialogBox.vue'
import { auth, cancelAuth, submitAuth } from './api'
const password = ref(''),
  code = ref('')
async function send() {
  await submitAuth({ password: password.value, code: code.value })
  password.value = ''
  code.value = ''
}
</script>
<template>
  <DialogBox :title="auth.title" @close="cancelAuth" :fixed="auth.busy">
    <form class="stack" @submit.prevent="send">
      <p class="muted wrap">{{ auth.message }}</p>
      <label>
        面板登录密码
        <input
          v-model="password"
          required
          type="password"
          autocomplete="current-password"
          autofocus
          placeholder="输入面板密码确认身份"
        />
      </label>
      <label v-if="auth.askCode">
        动态码或恢复码
        <input v-model.trim="code" required autocomplete="one-time-code" placeholder="输入最新验证码" />
      </label>
      <p class="callout danger" role="alert" v-if="auth.error">{{ auth.error }}</p>
      <div class="actions">
        <button type="button" :disabled="auth.busy" @click="cancelAuth">取消</button>
        <button class="primary" :disabled="auth.busy">
          <ShieldCheck />
          {{ auth.busy ? '验证中…' : '验证并继续' }}
        </button>
      </div>
    </form>
  </DialogBox>
</template>
