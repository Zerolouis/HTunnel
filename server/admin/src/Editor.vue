<script setup>
import { computed, ref } from 'vue'
import { X } from '@lucide/vue'
const props = defineProps({ edit: Object, request: Function })
const emit = defineEmits(['close'])
const { kind, item, original: s } = props.edit
const title = {
  group: item ? '编辑权限组' : '新建权限组',
  reset: '重置链接',
  expiry: '修改链接有效期',
  toggle: item?.enabled ? '停用权限组' : '启用权限组',
  service: item ? '编辑应用' : '添加应用',

  limits: '修改限制',
  revoke: '撤销设备',
  delete: '删除应用',
}[kind]
const busy = ref(false),
  error = ref('')

const form = ref(
  {
    service: {
      id: '',
      name: '',
      kind: 'generic',
      protocol: 'tcp',
      target: '',
      portPolicy: 'preferred',
      defaultLocalPort: 25565,
      lane: 'game',
      ...item,
    },
    group: { name: item?.name || '', apps: [...(item?.apps || [])] },
    limits: { mbps: s.mbps, maxSessions: s.maxSessions },
  }[kind] || {},
)
const previousTTL = item?.link?.ttlSeconds ?? 0
const period = ref([0, 86400].includes(previousTTL) ? previousTTL : -1)
const unit = ref(previousTTL % 3600 === 0 ? 3600 : 60)
const amount = ref(previousTTL ? previousTTL / unit.value : 1)
function ttl() {
  if (period.value !== -1) return period.value
  check(Number.isSafeInteger(amount.value) && amount.value > 0, '请输入正整数时长')
  return amount.value * unit.value
}
const showWarning = computed(
  () => ['delete', 'revoke', 'reset'].includes(kind) || (kind === 'toggle' && item.enabled),
)
const validID = (v) => /^[a-z0-9]([a-z0-9-]{0,46}[a-z0-9])?$/.test(v)
const warning = {
  delete: '删除后，正在使用该服务的连接会断开。',
  revoke:
    '该设备将断开且密钥失效。持有配置文件的人仍可用新密钥重新登记。如文件泄露，请重置链接，并检查已登记的设备。',
  toggle: item?.enabled
    ? '该权限组下所有设备将断开，已发文件也将无法登记新设备。'
    : '将恢复该权限组下的设备授权，未过期且未重置的链接也可继续登记。',
}[kind]
function close() {
  if (!busy.value) emit('close')
}
function check(test, message) {
  if (!test) throw new Error(message)
}
async function submit() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const v = form.value
    if (kind === 'reset' || kind === 'expiry') {
      await props.request(
        'group-' + kind,
        { id: item.id, version: item.link.version, ttlSeconds: ttl() },
        s.revision,
      )
    } else if (kind === 'group' || kind === 'toggle') {
      const name = kind === 'group' ? v.name : item.name
      const apps = kind === 'group' ? v.apps : item.apps
      check(
        name && (apps.length || (kind === 'group' && item?.enabled === false)),
        '启用权限组前，请填写权限组名称并选择至少一个应用',
      )
      await props.request(
        'group',
        {
          id: item?.id || '',
          ...(!item ? { ttlSeconds: ttl() } : {}),
          name,
          apps,
          enabled: kind === 'toggle' ? !item.enabled : (item?.enabled ?? true),
        },
        s.revision,
      )
    } else if (kind === 'revoke') {
      await props.request(kind, { id: item.id }, s.revision)
    } else {
      const payload = {
        services: s.services,
        mbps: s.mbps,
        maxSessions: s.maxSessions,
      }
      if (kind === 'limits') {
        check(
          Number.isInteger(v.mbps) &&
            v.mbps >= 1 &&
            v.mbps <= 10000 &&
            Number.isInteger(v.maxSessions) &&
            v.maxSessions >= 1 &&
            v.maxSessions <= 32,
          '请检查限制范围，数值必须是整数',
        )
        Object.assign(payload, v)
      }
      if (kind === 'service') {
        if (!item && !v.id) v.id = v.protocol + '-' + v.target.split(':').at(-1)
        check(validID(v.id), '应用 ID 需为 1–48 位小写字母、数字或短横线，首尾不能为短横线')
        check(item || !s.services.some((x) => x.id === v.id), '应用 ID 已存在')
        check(
          v.name?.trim() && /^\d+\.\d+\.\d+\.\d+:\d+$/.test(v.target),
          '请填写名称及内网 IPv4 地址和端口',
        )
        check(
          Number.isInteger(v.defaultLocalPort) &&
            v.defaultLocalPort > 0 &&
            v.defaultLocalPort < 65536,
          '本地端口应在 1–65535 之间',
        )
        check(v.protocol !== 'udp' || v.lane !== 'bulk', '下载通道仅支持 TCP')
        check(
          v.kind !== 'minecraft' || (v.protocol === 'tcp' && v.lane === 'game'),
          'Minecraft 需要使用 TCP 游戏通道',
        )
        payload.services = item
          ? s.services.map((x) => (x.id === v.id ? v : x))
          : [...s.services, v]
      }
      if (kind === 'delete') payload.services = s.services.filter((x) => x.id !== item.id)
      await props.request('policy', payload, s.revision)
    }
    emit('close', title + '成功')
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <v-dialog
    :model-value="true"
    :persistent="busy"
    @update:model-value="close"
    :max-width="kind === 'service' ? 600 : 490"
  >
    <v-card class="editor">
      <form @submit.prevent="submit">
        <div class="panel-head">
          <h2>{{ title }}</h2>
          <button class="icon-btn" type="button" aria-label="关闭" @click="close">
            <X :size="19" />
          </button>
        </div>
        <div class="fields">
          <template v-if="kind === 'group'">
            <v-text-field
              v-model.trim="form.name"
              label="权限组名称"
              placeholder="例如 生存服联机"
              maxlength="40"
              autofocus
            />
            <div class="app-select">
              <div class="choice-head">
                <b>授权应用</b><small>已选 {{ form.apps.length }} / {{ s.services.length }}</small>
              </div>
              <label
                v-for="a in s.services"
                :key="a.id"
                :class="{ chosen: form.apps.includes(a.id) }"
              >
                <input type="checkbox" v-model="form.apps" :value="a.id" />
                <span
                  ><strong>{{ a.name }}</strong
                  ><small>{{ a.target }}</small></span
                >
                <span class="badge" :class="a.protocol === 'tcp' ? 'violet' : 'turquoise'">{{
                  a.protocol.toUpperCase()
                }}</span>
              </label>
              <p v-if="!s.services.length">请先在「应用」页添加要转发的服务。</p>
            </div>
            <div class="help">
              {{
                item
                  ? '修改后对所有已登记设备生效。移除应用会断开对应转发。'
                  : '保存后可从权限组列表导出配置文件。多人可共用一份文件，首次导入时自动登记设备。'
              }}
            </div>
          </template>
          <template v-else-if="kind === 'reset' || kind === 'expiry'">
            <strong>{{ item.name }}</strong>
            <p v-if="kind === 'reset'">
              确认后，之前发出的所有链接和文件都将失效。已登记设备和当前连接不受影响。请重新复制链接或导出文件。
            </p>
            <p v-else>
              修改后，已发出的链接和文件按新期限生效。无需重新分发，已登记设备可以继续连接。
            </p>
          </template>
          <template v-else-if="kind === 'service'">
            <div class="pair">
              <v-text-field label="应用名称" v-model.trim="form.name" /><v-text-field
                label="应用 ID"
                :readonly="!!item"
                v-model.trim="form.id"
                placeholder="mc-main"
              />
            </div>
            <v-text-field
              label="后端 IPv4 与端口"
              v-model.trim="form.target"
              placeholder="127.0.0.1:25565"
            />
            <div class="pair">
              <v-select
                label="协议"
                v-model="form.protocol"
                :items="[
                  { title: 'TCP', value: 'tcp' },
                  { title: 'UDP', value: 'udp' },
                ]"
              />
              <v-select
                label="应用类型"
                v-model="form.kind"
                :items="[...new Set(['minecraft', 'generic', 'modpack-http', form.kind])]"
              />
            </div>
            <div class="pair">
              <v-select
                label="连接通道"
                v-model="form.lane"
                :items="[
                  { title: '游戏', value: 'game' },
                  { title: '语音', value: 'voice' },
                  { title: '下载', value: 'bulk' },
                ]"
              />
              <v-select
                label="端口策略"
                v-model="form.portPolicy"
                :items="[
                  { title: '优先指定端口', value: 'preferred' },
                  { title: '固定端口', value: 'fixed' },
                  { title: '动态分配', value: 'dynamic' },
                ]"
              />
            </div>
            <v-text-field
              v-if="form.portPolicy !== 'dynamic'"
              label="客户端本地端口"
              type="number"
              min="1"
              max="65535"
              v-model.number="form.defaultLocalPort"
            />
            <div class="help">
              在「权限组」中勾选此应用即可授权。{{
                item ? '修改后端可能会断开当前转发。' : '应用 ID 留空时自动按协议和目标端口生成。'
              }}
            </div>
          </template>
          <template v-else-if="kind === 'limits'">
            <v-text-field
              label="下载通道总限速"
              type="number"
              min="1"
              max="10000"
              suffix="Mbps"
              v-model.number="form.mbps"
            />
            <v-text-field
              label="每台设备最多会话数"
              type="number"
              min="1"
              max="32"
              v-model.number="form.maxSessions"
            />
            <div class="help">
              下载限速即时生效。会话上限针对新连接，游戏与语音各自使用一条会话。
            </div>
          </template>
          <template v-else
            ><strong
              >{{ item.name || item.label || item.groupName }} · {{ item.id.slice(0, 12) }}</strong
            >
            <p>{{ warning }}</p></template
          >
          <template v-if="kind === 'reset' || kind === 'expiry' || (kind === 'group' && !item)">
            <div class="choice-head">
              <b>链接有效期</b>
              <div class="segments">
                <button
                  v-for="[value, label] in [
                    [0, '永久'],
                    [86400, '24 小时'],
                    [-1, '自定义'],
                  ]"
                  type="button"
                  :key="value"
                  :aria-pressed="period === value"
                  :class="{ chosen: period === value }"
                  @click="period = value"
                >
                  {{ label }}
                </button>
              </div>
            </div>
            <div class="pair" v-if="period === -1">
              <v-text-field
                type="number"
                min="1"
                step="1"
                label="有效时长"
                v-model.number="amount"
              />
              <v-select
                label="单位"
                v-model="unit"
                :items="[
                  { title: '分钟', value: 60 },
                  { title: '小时', value: 3600 },
                  { title: '天', value: 86400 },
                ]"
              />
            </div>
            <small>从保存时开始计时，仅限制新设备登记。重复导出不会延长有效期。</small>
          </template>
          <div v-if="error" role="alert" class="validation">{{ error }}</div>
        </div>
        <div class="actions">
          <v-btn variant="text" type="button" @click="close">取消</v-btn>
          <v-btn type="submit" :color="showWarning ? 'error' : 'primary'" :loading="busy">{{
            showWarning ? '确认' + title : kind === 'toggle' ? title : '保存'
          }}</v-btn>
        </div>
      </form>
    </v-card>
  </v-dialog>
</template>
