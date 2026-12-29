<script setup lang="ts">
import { computed, ref, onMounted } from 'vue'
import { Plus, FileJson, Gift, Pencil, Copy, Trash2, ArrowRight } from '@lucide/vue'
import { type Resource, copy, stamp } from './model'
import {
  api,
  work,
  sitePath,
  site,
  catalog,
  verify,
  nameFor,
  lineName,
  lineNote,
  say,
  clipboard,
  toGrant,
  go,
} from './api'
import DialogBox from './DialogBox.vue'
const list = ref<Resource[]>([]),
  edit = ref<Resource>(),
  installed = ref(false),
  category = ref('bundle')
const pals = computed(() => catalog.value?.entries.filter((e) => e.type === 'pal') || [])
const traits = computed(() => catalog.value?.entries.filter((e) => e.type === 'trait') || [])
const trait = ref(''),
  filtered = computed(() => list.value.filter((i) => i.kind === category.value))
async function load() {
  list.value = await api<Resource[]>(sitePath() + '/library')
}
onMounted(() => void work(load))
function open(resource?: Resource) {
  installed.value = false
  trait.value = ''
  edit.value = resource
    ? copy(resource)
    : {
        kind: 'template',
        label: '',
        version: 0,
        enabled: false,
        created: 0,
        desc: '',
        draft: {
          PalID: 'Anubis',
          Level: 1,
          Gender: 'None',
          Nickname: '',
          Shiny: false,
          PartnerSkillLevel: 1,
          Passives: [],
        },
      }
}
function save() {
  const r = copy(edit.value!)
  verify(
    r.enabled ? '发布版本 v' + (r.version + 1) : '保存停用版本',
    r.label + ' · 已发放的历史不受影响。此前版本的未确认操作会失效。',
    async (proof) => {
      await api(sitePath() + '/library', {
        world: site.value?.world,
        revision: site.value?.revision,
        resource: r,
        installed: installed.value,
        proof,
      })
      edit.value = undefined
      await load()
      say('当前世界的版本已更新')
    },
  )
}
function addTrait() {
  const d = edit.value?.draft
  if (trait.value && d && d.Passives.length < 4 && !d.Passives.includes(trait.value)) {
    d.Passives.push(trait.value)
    trait.value = ''
  }
}
</script>
<template>
  <div class="stack roomy">
    <div class="heading">
      <div>
        <h2>奖励资源</h2>
        <p class="muted text-sm">保存在当前站点和世界，更新时自动产生新版本。</p>
      </div>
      <button class="primary" v-if="category === 'bundle'" @click="toGrant([])">
        <Plus />
        用发放清单建礼包
      </button>
      <button class="primary" v-else @click="open()" :disabled="!site?.world">
        <Plus />
        创建模板草稿
      </button>
    </div>
    <div class="card pad stack">
      <div class="tabs">
        <button @click="category = 'bundle'" :class="{ active: category === 'bundle' }">
          <Gift />
          奖励礼包
        </button>
        <button @click="category = 'template'" :class="{ active: category === 'template' }">
          <FileJson />
          帕鲁模板
        </button>
      </div>
      <p class="callout" v-if="category === 'template'">
        这里只生成属性草稿，不上传游戏文件。请在游戏侧按导入规则准备对应版本，再核准文件名。建议不同内容使用不同文件名。
      </p>
      <div v-if="!site?.world" class="callout warn">
        请先核对世界。
        <button class="link" @click="go('servers')">
          连接设置
          <ArrowRight />
        </button>
      </div>
      <div v-for="r in filtered" class="resource" :key="r.label">
        <div class="heading">
          <h3 class="wrap">{{ r.label }} · v{{ r.version }}</h3>
          <div class="row">
            <span class="pill" :class="r.enabled ? 'good' : 'neutral'">
              {{ r.enabled ? '已启用' : '已停用' }}
            </span>
            <button class="icon" aria-label="编辑资源" @click="open(r)"><Pencil /></button>
          </div>
        </div>
        <small>{{ stamp(r.created, true) }}　{{ r.desc }}</small>
        <div v-if="r.lines" class="chips">
          <span class="pill neutral" v-for="(l, i) in r.lines" :key="i">
            {{ lineName(l) }} × {{ l.amount }} {{ l.level ? ' · Lv.' + l.level : '' }}
          </span>
        </div>
        <div v-if="r.draft" class="chips">
          <b>{{ nameFor('pal', r.draft.PalID) }} Lv.{{ r.draft.Level }}</b>
          <span class="pill neutral" v-for="skill in r.draft.Passives" :key="skill">
            {{ nameFor('trait', skill) }}
          </span>
        </div>
      </div>
      <div v-if="!filtered.length" class="empty">
        <Gift v-if="category === 'bundle'" />
        <FileJson v-else />
        <b>{{ category === 'bundle' ? '还没有奖励礼包' : '还没有帕鲁模板' }}</b>
        <p>
          {{
            category === 'bundle'
              ? '在物资发放中添加奖励，选择“另存为礼包”。'
              : '创建草稿并核准同名文件后，可以按模板发放。'
          }}
        </p>
      </div>
    </div>
    <DialogBox
      v-if="edit"
      :title="edit.kind === 'bundle' ? '编辑礼包' : '帕鲁模板草稿'"
      wide
      @close="edit = undefined"
    >
      <form class="stack" @submit.prevent="save">
        <label>
          {{ edit.draft ? '游戏侧文件名' : '礼包名称' }}
          <input
            required
            v-model.trim="edit.label"
            :pattern="edit.draft ? '[a-zA-Z0-9][a-zA-Z0-9_\\-]{0,63}\\.json' : undefined"
            :title="edit.draft ? '仅字母、数字、下划线或连字符，以 .json 结尾' : undefined"
            :readonly="!!edit.version"
            :placeholder="edit.draft ? 'starter_v1.json' : '名称'"
            maxlength="70"
          />
        </label>
        <label>
          说明
          <input v-model.trim="edit.desc" maxlength="160" />
        </label>
        <template v-if="edit.draft">
          <div class="form-grid">
            <label>
              种类
              <select v-model="edit.draft.PalID">
                <option v-for="p in pals" :key="p.id" :value="p.id">{{ p.name }} · {{ p.id }}</option>
              </select>
            </label>
            <label>
              昵称
              <input v-model.trim="edit.draft.Nickname" maxlength="24" />
            </label>
            <label>
              等级
              <input type="number" required v-model.number="edit.draft.Level" min="1" max="65" />
            </label>
            <label>
              性别
              <select v-model="edit.draft.Gender">
                <option value="None">无</option>
                <option value="Male">雄性</option>
                <option value="Female">雌性</option>
              </select>
            </label>
            <label>
              伙伴技能等级
              <input type="number" v-model.number="edit.draft.PartnerSkillLevel" min="1" max="5" required />
            </label>
            <label class="check">
              <input type="checkbox" v-model="edit.draft.Shiny" />
              稀有外观
            </label>
          </div>
          <label>
            被动技能 · 最多四项
            <select v-model="trait" :disabled="edit.draft.Passives.length >= 4" @change="addTrait">
              <option value="">选择词条</option>
              <option
                v-for="t in traits"
                :key="t.id"
                :value="t.id"
                :disabled="edit.draft.Passives.includes(t.id)"
              >
                {{ t.name }} · {{ t.id }}
              </option>
            </select>
          </label>
          <div class="chips">
            <button
              type="button"
              class="chip active"
              v-for="(t, i) in edit.draft.Passives"
              :key="t"
              @click="edit.draft.Passives.splice(i, 1)"
            >
              {{ nameFor('trait', t) }} ×
            </button>
          </div>
          <details>
            <summary>查看 JSON 属性草稿</summary>
            <pre>{{ JSON.stringify(edit.draft, null, 2) }}</pre>
            <button type="button" @click="clipboard(JSON.stringify(edit.draft, null, 2))">
              <Copy />
              复制草稿
            </button>
          </details>
        </template>
        <div v-for="(l, i) in edit.lines" :key="i" class="split-line">
          <div class="grow">
            <b>{{ lineName(l) }}</b>
            <small>{{ lineNote(l) }}</small>
          </div>
          <input
            class="qty"
            aria-label="数量"
            type="number"
            min="1"
            required
            :disabled="['template', 'pal', 'egg'].includes(l.kind)"
            v-model.number="l.amount"
            :max="site?.limits?.[l.kind]?.once || 1"
          />
          <button
            type="button"
            :disabled="edit.lines!.length <= 1"
            @click="edit.lines!.splice(i, 1)"
            class="icon"
          >
            <Trash2 />
          </button>
        </div>
        <label class="check">
          <input type="checkbox" v-model="edit.enabled" />
          启用此版本
        </label>
        <label v-if="edit.draft && edit.enabled" class="check callout warn">
          <input type="checkbox" v-model="installed" required />
          我已核对游戏侧存在同名文件且内容与本版一致
        </label>
        <button class="primary">保存 v{{ edit.version + 1 }}</button>
      </form>
    </DialogBox>
  </div>
</template>
