<script setup lang="ts">
import { ref, computed } from 'vue'
import { ArrowRight, Check, Copy, Eye, EyeOff, KeyRound, ShieldCheck, TriangleAlert } from '@lucide/vue'
import QRCode from 'qrcode'
import Landscape from './Landscape.vue'
import { api, boot, init, clipboard, message, error } from './api'
type Step = 'claim' | 'login' | 'otp' | 'recovery'
const step = ref<Step>(boot.value?.initialized ? 'login' : 'claim')
const compose = ref(false)
const claimCommand = computed(() =>
  compose.value
    ? 'docker compose exec -T pal-console /pal-console claim'
    : 'docker exec pal-console /pal-console claim',
)
const account = ref(''),
  password = ref(''),
  invite = ref(''),
  code = ref(''),
  secret = ref(''),
  qr = ref(''),
  challenge = ref(''),
  busy = ref(false),
  show = ref(false),
  saved = ref(false),
  err = ref('')
const recovery = ref<string[]>([])
const heading = computed(() =>
  step.value === 'login'
    ? '欢迎回来'
    : step.value === 'otp'
      ? '绑定动态验证码'
      : step.value === 'recovery'
        ? '保存恢复码'
        : boot.value?.initialized
          ? '使用邀请或主机凭证加入'
          : '认领你的管理台',
)
const title = computed(
  () =>
    ({ login: '登录管理台', claim: '设置动态验证', otp: '验证并完成绑定', recovery: '进入管理台' })[
      step.value
    ],
)
function change(to: Step) {
  step.value = to
  err.value = ''
  password.value = ''
  invite.value = ''
  code.value = ''
  secret.value = ''
  qr.value = ''
}
async function send() {
  if (busy.value) return
  err.value = ''
  busy.value = true
  try {
    if (step.value === 'claim') {
      const res = await api('app/setup', {
        name: account.value,
        password: password.value,
        invite: invite.value,
      })
      challenge.value = res.challenge
      secret.value = res.secret
      password.value = ''
      invite.value = ''
      qr.value = await QRCode.toDataURL(res.uri, { margin: 1, width: 216, color: { dark: '#10352f' } })
      step.value = 'otp'
    } else if (step.value === 'otp') {
      const res = await api('app/setup/finish', { challenge: challenge.value, code: code.value })
      recovery.value = res.recovery
      change('recovery')
    } else if (step.value === 'login') {
      await api('app/login', { name: account.value, password: password.value, code: code.value })
      password.value = ''
      code.value = ''
      await init()
    } else if (saved.value) await init()
  } catch (e) {
    err.value = message(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <main class="login-page">
    <aside class="poster">
      <Landscape />
      <div class="identity">
        <img alt="" src="/logo.svg" class="brand-icon" />
        <strong>帕鲁管理台</strong>
      </div>
      <div class="poster-title">
        <h1>照看你的帕鲁世界</h1>
        <p>查看在线玩家，管理服务器，准备下一份奖励。</p>
      </div>
    </aside>
    <section class="login-form">
      <form class="stack" @submit.prevent="send">
        <div class="brand-sm">
          <img src="/logo.svg" alt="" />
          帕鲁管理台
        </div>
        <div>
          <div class="eyebrow">
            <ShieldCheck />
            PAL CONSOLE
          </div>
          <h1>{{ heading }}</h1>
        </div>
        <p v-if="boot?.mode === 'http' && step !== 'recovery'" class="callout warn">
          <TriangleAlert />
          HTTP 连接未加密，账号和会话可能被截获。请在可信网络中使用。
        </p>
        <template v-if="step === 'claim' || step === 'login'">
          <div v-if="step === 'claim' && !boot?.initialized" class="code-tip">
            <p>在 Docker 主机上获取认领码，15 分钟内有效。</p>
            <div class="pc-switches" role="group" aria-label="面板启动方式">
              <button
                type="button"
                :aria-pressed="!compose"
                :class="{ selected: !compose }"
                @click="compose = false"
              >
                docker run
              </button>
              <button
                type="button"
                :aria-pressed="compose"
                :class="{ selected: compose }"
                @click="compose = true"
              >
                Docker Compose
              </button>
            </div>
            <button
              class="code-copy"
              type="button"
              aria-label="复制认领命令"
              @click="clipboard(claimCommand)"
            >
              <code>{{ claimCommand }}</code>
              <Copy />
            </button>
            <small v-if="compose">在面板的 Compose 项目目录执行。</small>
            <small v-else>容器改过名时，替换命令中的第一个 pal-console。</small>
          </div>
          <label v-if="step === 'claim'">
            {{ boot?.initialized ? '邀请或主机恢复凭证' : '一次性认领码' }}
            <input
              required
              type="password"
              autocomplete="off"
              placeholder="粘贴一次性凭证"
              v-model.trim="invite"
            />
          </label>
          <label>
            面板账号
            <input
              required
              v-model.trim="account"
              autocomplete="username"
              placeholder="请输入账号"
              maxlength="30"
            />
          </label>
          <label>
            {{ step === 'login' ? '登录密码' : '设置独立密码' }}
            <span class="input-icon">
              <input
                required
                :type="show ? 'text' : 'password'"
                :minlength="step === 'login' ? 1 : 12"
                :autocomplete="step === 'login' ? 'current-password' : 'new-password'"
                v-model="password"
                :placeholder="step === 'login' ? '输入面板密码' : '至少 12 个字符，与游戏密码分开'"
              />
              <button
                type="button"
                class="icon"
                :aria-label="show ? '隐藏密码' : '显示密码'"
                @click="show = !show"
              >
                <EyeOff v-if="show" />
                <Eye v-else />
              </button>
            </span>
          </label>
          <label v-if="step === 'login'">
            动态码或恢复码
            <input
              required
              v-model.trim="code"
              autocomplete="one-time-code"
              placeholder="6 位动态码或一次性恢复码"
            />
          </label>
        </template>
        <template v-if="step === 'otp'">
          <p class="muted">使用身份验证器扫码，或手动输入密钥。二维码在本机浏览器生成。</p>
          <img :src="qr" alt="动态验证二维码" class="qr" />
          <button class="code-copy" type="button" @click="clipboard(secret)">
            <code>{{ secret }}</code>
            <Copy />
          </button>
          <label>
            6 位动态码
            <input
              v-model.trim="code"
              inputmode="numeric"
              maxlength="6"
              autocomplete="one-time-code"
              required
              autofocus
            />
          </label>
        </template>
        <template v-if="step === 'recovery'">
          <p class="callout warn">
            <KeyRound />
            仅显示一次。请在安全位置保存，丢失验证器时可用，每组只能使用一次。
          </p>
          <div class="rescue">
            <code v-for="r in recovery" :key="r">{{ r }}</code>
          </div>
          <button type="button" @click="clipboard(recovery.join('\n'))">
            <Copy />
            复制恢复码
          </button>
          <label class="check">
            <input type="checkbox" required v-model="saved" />
            我已妥善保存恢复码
          </label>
        </template>
        <p v-if="err || error" role="alert" class="callout danger">{{ err || error }}</p>
        <button class="primary tall" :disabled="busy || (step === 'recovery' && !saved)">
          {{ busy ? '处理中…' : title }}
          <Check v-if="step === 'recovery'" />
          <ArrowRight v-else />
        </button>
        <button
          type="button"
          class="link"
          v-if="boot?.initialized && step !== 'recovery'"
          @click="change(step === 'login' ? 'claim' : 'login')"
        >
          {{ step === 'login' ? '使用邀请或主机恢复凭证' : '返回账号登录' }}
        </button>
        <button type="button" v-else-if="step === 'otp'" class="link" @click="change('claim')">
          返回认领
        </button>
      </form>
      <small class="muted">Pal Console · {{ boot?.version }}</small>
    </section>
  </main>
</template>
