<script setup>
import { computed, ref, onMounted, onUnmounted, watch } from 'vue'
import { useTheme, useDisplay } from 'vuetify'
import {
  LayoutDashboard,
  Waypoints,
  Route,
  Download,
  Link2,
  Shield,
  MonitorSmartphone,
  ScrollText,
  Settings,
  Server,
  ArrowRight,
  Activity,
  Monitor,
  ChevronDown,
  Plus,
  RefreshCw,
  Moon,
  Sun,
  LogOut,
  Menu,
  Headphones,
  Box,
  Search,
  Pencil,
  X,
  Eye,
  EyeOff,
  ShieldCheck,
  KeyRound,
  WifiOff,
} from '@lucide/vue'
import Brand from './Brand.vue'
import Traffic from './Traffic.vue'
import Connections from './Connections.vue'
import Editor from './Editor.vue'

const pages = [
  ['overview', '运行总览', LayoutDashboard],
  ['connections', '转发连接', Route],
  ['services', '应用', Waypoints],
  ['groups', '权限组', Shield],
  ['logs', '活动日志', ScrollText],
  ['settings', '系统设置', Settings],
]
const tabs = [
  ['groups', '权限组列表', Shield],
  ['devices', '设备记录', MonitorSmartphone],
]
const theme = useTheme(),
  { mdAndUp } = useDisplay()
const dark = computed(() => theme.global.current.value.dark)
function toggleTheme() {
  const name = dark.value ? 'light' : 'dark'
  theme.change(name)
  localStorage.setItem('ht-color', name)
}
const state = ref(null),
  token = ref(sessionStorage.getItem('ht-admin') || ''),
  input = ref(''),
  show = ref(false)
const page = ref('overview'),
  drawer = ref(false),
  loading = ref(false),
  error = ref(''),
  notice = ref(''),
  toast = ref(false)
const connections = ref(null),
  editor = ref(null),
  query = ref(''),
  view = ref('全部'),
  per = ref(1),
  lastSync = ref(''),
  refreshing = ref(false)
const section = computed(() => (tabs.some(([key]) => key === page.value) ? 'groups' : page.value))
const title = computed(() => pages.find((p) => p[0] === section.value)[1])
const deviceFilter = ref('')
function showDevices(group) {
  go('devices')
  deviceFilter.value = group.id
}
const totalFlows = computed(() => state.value?.services.reduce((n, s) => n + s.connections, 0))
const lane = { game: '游戏', voice: '语音', bulk: '下载' }
const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
function bytes(n) {
  const i = Math.min(4, Math.max(0, Math.floor(Math.log(n || 1) / Math.log(1024))))
  return (n / 1024 ** i).toFixed(i ? 1 : 0) + ' ' + units[i]
}
const time = (t) => (t ? new Date(t * 1000).toLocaleString('zh-CN', { hour12: false }) : '—')
function duration(sec) {
  const m = Math.floor(Math.max(0, sec) / 60)
  return m < 1
    ? '不足 1 分钟'
    : (m >= 1440 ? Math.floor(m / 1440) + ' 天 ' : '') +
        (m >= 60 ? Math.floor((m % 1440) / 60) + ' 小时 ' : '') +
        (m % 60) +
        ' 分钟'
}
function notify(text) {
  notice.value = text
  toast.value = true
}
function changePage(p) {
  deviceFilter.value = ''
  page.value = [...pages, ...tabs].some((x) => x[0] === p) ? p : 'overview'
  query.value = ''
  view.value = '全部'
  per.value = 1
  drawer.value = false
  window.scrollTo(0, 0)
}
function go(p, filter = '全部') {
  location.hash = p
  changePage(p)
  view.value = filter
}
function handleHash() {
  if (location.hash.slice(1) !== page.value) changePage(location.hash.slice(1))
}
function edit(kind, item) {
  editor.value = {
    kind,
    item: item ? JSON.parse(JSON.stringify(item)) : null,
    original: JSON.parse(JSON.stringify(state.value)),
  }
}
let generation = 0,
  timer
async function api(path, body, rev) {
  const headers = { Authorization: 'Bearer ' + token.value }
  const options = { headers, cache: 'no-store', signal: AbortSignal.timeout(12000) }
  if (body) {
    headers['Content-Type'] = 'application/json'
    headers['If-Match'] = rev
    options.method = 'POST'
    options.body = JSON.stringify(body)
  }
  const response = await fetch('/api/' + path, options)
  const data = await response.json()
  if (!response.ok) {
    if (response.status === 401) logout()
    throw new Error(data.error || '操作失败')
  }
  return data
}
const exporting = ref(null)
const legacyExport = ref(false)
const manualLink = ref('')
watch(page, () => {
  manualLink.value = ''
})
async function exportGroup(group, mode) {
  if (exporting.value || !group.enabled) return
  exporting.value = { id: group.id, mode }
  const auth = token.value
  try {
    const { link } = await api(
      'group-export',
      { id: group.id, format: legacyExport.value ? 'v1' : 'v2' },
      state.value.revision,
    )
    if (auth !== token.value || page.value !== 'groups') return
    if (mode === 'link') {
      try {
        await navigator.clipboard.writeText(link)
        notify('导入链接已复制，可粘贴到客户端的「配置链接」中。请勿公开分享。')
      } catch {
        if (auth === token.value && page.value === 'groups') manualLink.value = link
      }
      return
    }
    const url = URL.createObjectURL(new Blob([link + '\n'], { type: 'text/plain;charset=utf-8' }))
    const a = document.createElement('a')
    a.href = url
    a.download = group.name + '.htunnel'
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 10000)
    notify('已导出 ' + a.download + '，请仅发送给可信的朋友')
  } catch (e) {
    notify(e.message)
  } finally {
    exporting.value = null
  }
}
function logout() {
  manualLink.value = ''
  generation++
  show.value = false
  drawer.value = false
  query.value = ''
  view.value = '全部'
  toast.value = false
  token.value = ''
  input.value = ''
  error.value = ''
  state.value = null
  editor.value = null
  sessionStorage.removeItem('ht-admin')
}
async function refresh(manual = false) {
  if (!token.value || (refreshing.value && !manual)) return
  if (manual) connections.value?.reload()
  const id = ++generation
  refreshing.value = true
  try {
    const data = await api('state')
    if (id !== generation) return
    state.value = data
    error.value = ''
    sessionStorage.setItem('ht-admin', token.value)
    lastSync.value = new Date().toLocaleTimeString('zh-CN', { hour12: false })
    if (manual) notify('已刷新')
  } catch (e) {
    if (id === generation || !state.value)
      error.value = e.message === 'Failed to fetch' ? '无法连接管理端，请检查 SSH 转发' : e.message
  } finally {
    if (id === generation || !state.value) refreshing.value = false
  }
}
async function login() {
  if (loading.value || !input.value.trim()) return
  loading.value = true
  token.value = input.value.trim()
  await refresh(true)
  if (state.value) {
    input.value = ''
    show.value = false
    toast.value = false
  } else token.value = ''
  loading.value = false
}
async function mutate(path, data, rev) {
  const response = await api(path, data, rev)
  await refresh(true)
  toast.value = false
  return response
}
function close(text) {
  editor.value = null
  if (text) notify(text)
}
onMounted(() => {
  handleHash()
  window.addEventListener('hashchange', handleHash)
  refresh()
  timer = setInterval(() => {
    if (!document.hidden && state.value) refresh()
  }, 4000)
})
onUnmounted(() => {
  clearInterval(timer)
  window.removeEventListener('hashchange', handleHash)
})
watch(
  [page, () => !!state.value],
  () => (document.title = (state.value ? title.value : '管理控制台') + ' · HTunnel'),
  { immediate: true },
)
const devices = computed(() =>
  state.value.devices
    .map((d) => ({ ...d, status: d.revoked ? '已撤销' : d.sessions ? '在线' : '离线' }))
    .sort(
      (a, b) => Number(a.revoked) - Number(b.revoked) || b.sessions - a.sessions || b.last - a.last,
    ),
)
const groups = computed(() =>
  state.value.groups.map((p) => {
    const link = state.value.links?.[p.id]
    const expired = !!link?.expiresAt && link.expiresAt <= state.value.now
    const devicesFor = devices.value.filter((d) => d.group === p.id && !d.revoked)
    return {
      ...p,
      link,
      expired,
      appNames: state.value.services.filter((a) => p.apps.includes(a.id)).map((a) => a.name),
      status: p.enabled ? '已启用' : '已停用',
      registered: devicesFor.length,
      online: devicesFor.filter((d) => d.sessions).length,
    }
  }),
)
const counts = computed(() =>
  ['已启用', '已停用'].map((name, i) => ({
    name,
    n: groups.value.filter((x) => x.status === name).length,
    color: ['var(--purple)', 'var(--muted)'][i],
  })),
)
const ring = computed(() => {
  const total = groups.value.length
  if (!total) return []
  let off = 0
  return counts.value
    .filter((c) => c.n)
    .map((c) => {
      const length = (c.n / total) * 100,
        arc = { ...c, length: length === 100 ? 100 : Math.max(0.15, length - 0.85), off }
      off += length
      return arc
    })
})
const cards = computed(() => {
  const s = state.value
  return [
    [
      '在线设备',
      devices.value.filter((d) => d.sessions).length,
      Monitor,
      'purple',
      '已登记 ' + devices.value.filter((d) => !d.revoked).length + ' 台',
      'devices',
    ],
    ['转发连接', totalFlows.value, Activity, 'aqua', s.sessions + ' 个 SSH 会话', 'connections'],
    [
      '应用',
      s.services.length,
      Waypoints,
      'sky',
      'TCP ' +
        s.services.filter((x) => x.protocol === 'tcp').length +
        '  /  UDP ' +
        s.services.filter((x) => x.protocol === 'udp').length,
      'services',
    ],
    [
      '已启用权限组',
      counts.value[0].n,
      Shield,
      'orange',
      '共 ' + groups.value.length + ' 个权限组',
      'groups',
    ],
  ]
})
const filters = computed(
  () =>
    ({
      groups: ['已启用', '已停用'],
      devices: ['在线', '离线', '已撤销'],
      services: ['TCP', 'UDP'],
    })[page.value] || [],
)
const records = computed(() => {
  if (!state.value) return []
  const list =
    {
      overview: state.value.services,
      services: state.value.services,
      groups: groups.value,
      devices: devices.value.filter((d) => !deviceFilter.value || d.group === deviceFilter.value),
      logs: state.value.events,
    }[page.value] || []
  return list.filter(
    (x) =>
      (view.value === '全部' || view.value === (x.status || x.protocol?.toUpperCase())) &&
      JSON.stringify(x).toLowerCase().includes(query.value.trim().toLowerCase()),
  )
})
const rows = computed(() =>
  page.value === 'overview'
    ? records.value.slice(0, 5)
    : records.value.slice((per.value - 1) * 10, per.value * 10),
)
watch([query, view, deviceFilter], () => (per.value = 1))
watch(
  records,
  (rows) => (per.value = Math.min(per.value, Math.max(1, Math.ceil(rows.length / 10)))),
)
const action = computed(
  () =>
    ({
      overview: ['group', '新建权限组'],
      services: ['service', '添加应用'],
      groups: ['group', '新建权限组'],
      settings: ['limits', '修改限制'],
    })[page.value],
)
const badges = {
  在线: 'success',
  已启用: 'success',
  已撤销: 'danger',
}
const info = computed(() => {
  const s = state.value
  return [
    ['公网入口', s.public || '未设置'],
    ['隧道监听地址', s.listen],
    ['启动时间', time(s.started)],
    ['运行时长', duration(s.now - s.started)],
    ['累计接收', bytes(s.rx)],
    ['累计发送', bytes(s.tx)],
    ['下载通道总限速', s.mbps + ' Mbps'],
    ['每台设备最多会话', s.maxSessions],
    ['每个会话最多通道', s.maxChannels],
    ['每台设备最多 UDP 会话', s.maxUDP],
  ]
})
</script>

<template>
  <v-app :class="{ 'is-dark': dark }">
    <main v-if="!state" class="login-shell">
      <form class="login panel" @submit.prevent="login">
        <Brand />
        <h1>登录管理控制台</h1>
        <p>输入服务端的管理密钥，访问隧道配置与运行状态。</p>
        <label for="admin-key">管理密钥</label>
        <v-text-field
          id="admin-key"
          v-model="input"
          :type="show ? 'text' : 'password'"
          placeholder="粘贴管理密钥"
          autocomplete="off"
          autofocus
        >
          <template #prepend-inner><KeyRound :size="18" /></template
          ><template #append-inner
            ><button type="button" @click="show = !show" aria-label="显示或隐藏密钥">
              <component :is="show ? EyeOff : Eye" :size="18" /></button
          ></template>
        </v-text-field>
        <div v-if="error" class="validation">{{ error }}</div>
        <v-btn
          color="primary"
          block
          type="submit"
          :loading="loading"
          height="45"
          :disabled="!input.trim()"
          >进入控制台 <ArrowRight :size="17"
        /></v-btn>
        <small><ShieldCheck :size="16" /> 密钥仅保留在当前浏览器标签页</small>
      </form>
    </main>
    <template v-else>
      <v-navigation-drawer
        :model-value="mdAndUp || drawer"
        @update:model-value="drawer = $event"
        :width="mdAndUp ? 184 : 220"
        :permanent="mdAndUp"
        :temporary="!mdAndUp"
        class="side"
      >
        <Brand />
        <nav>
          <template v-for="[key, label, icon] in pages" :key="key">
            <div class="group" v-if="['overview', 'services', 'logs'].includes(key)">
              {{ key === 'overview' ? '工作台' : key === 'services' ? '资源管理' : '系统' }}
            </div>
            <a
              :href="'#' + key"
              @click.prevent="go(key)"
              :class="{ active: section === key }"
              :aria-current="section === key ? 'page' : undefined"
              ><component :is="icon" :size="17" />{{ label
              }}<span v-if="key === 'connections' && totalFlows" class="nav-count">{{
                totalFlows
              }}</span></a
            >
          </template>
        </nav>
        <template #append>
          <button class="server" @click="go('settings')">
            <div class="server-icon"><Server :size="20" /></div>
            <span
              ><b>HTunnel Server</b
              ><small
                ><i class="status-dot" :class="{ down: error }"></i
                >{{ error ? '连接异常' : '运行中' }}</small
              ></span
            >
          </button>
        </template>
      </v-navigation-drawer>
      <v-app-bar flat height="52" class="header">
        <button class="icon-btn mobile" @click="drawer = true" aria-label="菜单">
          <Menu :size="22" />
        </button>
        <div class="breadcrumb">
          <h1 :key="page">{{ title }}</h1>
          <div v-if="page === 'overview'" class="uptime">
            <i class="status-dot" :class="{ down: error }" />{{ error ? '连接中断' : '服务运行中'
            }}<span>·</span>已运行 {{ duration(state.now - state.started) }}
          </div>
        </div>
        <v-spacer />
        <v-btn
          class="main-action"
          v-if="action"
          variant="tonal"
          color="primary"
          :disabled="!!error"
          @click="edit(action[0])"
          ><component :is="page === 'settings' ? Pencil : Plus" :size="18" />{{ action[1] }}</v-btn
        >
        <span class="last-sync">{{ lastSync }} 更新</span>
        <button class="icon-btn" aria-label="刷新" title="刷新" @click="refresh(true)">
          <RefreshCw :class="{ rotate: refreshing }" :size="18" />
        </button>
        <button class="icon-btn" aria-label="切换主题" title="切换主题" @click="toggleTheme">
          <component :is="dark ? Sun : Moon" :size="19" />
        </button>
        <div class="divider" />
        <v-menu location="bottom end" :offset="10">
          <template #activator="{ props }"
            ><button v-bind="props" class="profile">
              <i>管</i><span>管理员</span><ChevronDown :size="16" /></button
          ></template>
          <v-list density="compact"
            ><v-list-item @click="go('settings')"
              ><span class="menu-item"><Settings :size="16" />系统设置</span></v-list-item
            ><v-list-item @click="logout"
              ><span class="menu-item"><LogOut :size="16" />退出登录</span></v-list-item
            ></v-list
          >
        </v-menu>
      </v-app-bar>
      <v-main
        ><div :key="page" class="workspace">
          <div class="alert" v-if="error">
            <WifiOff :size="18" /> {{ error }} · 当前显示上次同步的数据
          </div>
          <template v-if="page === 'overview'">
            <section class="stats">
              <button
                v-for="[name, value, icon, tint, note, route] in cards"
                :key="name"
                class="panel stat"
                @click="go(route)"
              >
                <span class="stat-name">{{ name }}</span><span class="icon-tile" :class="tint"
                  ><component :is="icon" :size="21"
                /></span>
                <span class="stat-bottom"
                  ><b class="stat-value" :key="value">{{ value }}</b
                  ><small>{{ note }}</small></span
                >
              </button>
            </section>
            <div class="graphs">
              <Traffic :state="state" />
              <section class="panel donut-card">
                <div class="panel-head">
                  <h2>权限组</h2>
                  <button class="more" @click="go('groups')">
                    查看全部 <ArrowRight :size="15" />
                  </button>
                </div>
                <div class="donut-layout">
                  <div class="donut">
                    <svg viewBox="0 0 120 120">
                      <circle v-if="!ring.length" cx="60" cy="60" r="50" stroke="var(--line)" />
                      <circle
                        v-for="arc in ring"
                        :key="arc.name"
                        cx="60"
                        cy="60"
                        r="50"
                        pathLength="100"
                        :stroke="arc.color"
                        :stroke-dasharray="arc.length + ' ' + (100 - arc.length)"
                        :stroke-dashoffset="-arc.off"
                      />
                    </svg>
                    <div>
                      <strong>{{ groups.length }}</strong><small>权限组总数</small>
                    </div>
                  </div>
                  <div class="donut-labels">
                    <button v-for="c in counts" :key="c.name" @click="go('groups', c.name)">
                      <i :style="{ background: c.color }" />{{ c.name }}<strong>{{ c.n }}</strong>
                    </button>
                  </div>
                </div>
              </section>
            </div>
          </template>
          <Connections
            v-if="page === 'connections'"
            ref="connections"
            :api="api"
            :services="state.services"
            :public-addr="state.public"
            v-model:service="view"
            :bytes="bytes"
          />
          <template v-else-if="page === 'settings'">
            <section class="panel settings">
              <div class="panel-head">
                <h2>服务器信息</h2>
                <span class="badge success">SSH V1</span>
              </div>
              <div v-for="[k, v] in info" :key="k" class="setting-row">
                <span>{{ k }}</span><b>{{ v }}</b>
              </div>
            </section>
          </template>
          <section v-else class="panel table-panel">
            <div class="panel-head" v-if="page === 'overview'">
              <h2>
                应用 <span class="num">{{ state.services.length }}</span>
              </h2>
              <button class="more" @click="go('services')">
                管理应用 <ArrowRight :size="15" />
              </button>
            </div>
            <div class="group-tabs" v-if="section === 'groups'">
              <button
                v-for="[id, label, icon] in tabs"
                :key="id"
                :class="{ pick: page === id }"
                @click="go(id)"
              >
                <component :is="icon" :size="16" />{{ label }}
                <small>{{ id === 'devices' ? devices.length : groups.length }}</small>
              </button>
            </div>
            <div class="toolbar" v-if="page !== 'overview'">
              <div class="search">
                <Search :size="17" /><input
                  v-model="query"
                  :placeholder="
                    '搜索' +
                    (tabs.find((t) => t[0] === page)?.[1] || title).replace('管理', '') +
                    '…'
                  "
                  aria-label="搜索"
                /><button v-if="query" @click="query = ''" aria-label="清除">
                  <X :size="16" />
                </button>
              </div>
              <button
                v-if="page === 'devices' && deviceFilter"
                class="more"
                @click="deviceFilter = ''"
              >
                {{ groups.find((p) => p.id === deviceFilter)?.name }} <X :size="15" />
              </button>
              <label
                class="legacy-choice"
                v-if="page === 'groups'"
                title="勾选后文件和链接均使用旧版明文格式，权限与有效期不变"
              >
                <input type="checkbox" v-model="legacyExport" />兼容旧客户端
              </label>
              <div class="segments" v-if="filters.length">
                <button
                  v-for="filter in ['全部', ...filters]"
                  :key="filter"
                  :class="{ chosen: view === filter }"
                  @click="view = filter"
                >
                  {{ filter }}
                </button>
              </div>
              <span class="log-note" v-else>本次启动以来最近 250 条记录</span>
            </div>
            <div class="table-wrap">
              <table v-if="['overview', 'services'].includes(page)">
                <thead>
                  <tr>
                    <th>应用名称</th>
                    <th>协议</th>
                    <th>后端地址</th>
                    <th>本地端口</th>
                    <th>通道</th>
                    <th v-if="page === 'services'">关联权限组</th>
                    <th>活跃流</th>
                    <th>操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="s in rows" :key="s.id">
                    <td data-label="应用名称">
                      <div class="identity">
                        <div
                          class="mini"
                          :class="
                            s.kind === 'minecraft' ? 'grass' : s.lane === 'voice' ? 'sky' : 'purple'
                          "
                        >
                          <svg
                            v-if="s.kind === 'minecraft'"
                            width="24"
                            height="24"
                            viewBox="0 0 24 24"
                            shape-rendering="crispEdges"
                          >
                            <path fill="#996233" d="M2 3h20v18H2z" />
                            <path
                              fill="#bd8655"
                              d="M2 12h4v3H2zM7 16h4v4H7zM13 12h4v4h-4zM19 17h3v4h-3z"
                            />
                            <path fill="#694522" d="M2 18h3v3H2zM10 11h3v4h-3zM15 17h3v3h-3z" />
                            <path fill="#69b74c" d="M2 3h20v7h-4v2h-3V9h-4v2H8V9H5v4H2z" />
                            <path fill="#428c39" d="M2 5h4v3H2zM10 5h3v3h-3zM16 3h4v3h-4z" />
                            <path fill="#97d865" d="M6 3h4v2H6zM15 6h3v3h-3z" />
                          </svg>
                          <component
                            v-else
                            :is="s.lane === 'voice' ? Headphones : Box"
                            :size="19"
                          />
                        </div>
                        <span
                          ><b>{{ s.name }}</b
                          ><small>{{ s.id }}</small></span
                        >
                      </div>
                    </td>
                    <td data-label="协议">
                      <span class="badge" :class="s.protocol === 'tcp' ? 'violet' : 'turquoise'">{{
                        s.protocol.toUpperCase()
                      }}</span>
                    </td>
                    <td data-label="后端地址" class="mono">{{ s.target }}</td>
                    <td data-label="本地端口">
                      {{ s.portPolicy === 'dynamic' ? '动态' : s.defaultLocalPort }}
                    </td>
                    <td data-label="通道">{{ lane[s.lane] }}</td>
                    <td data-label="关联权限组" v-if="page === 'services'">
                      <div class="app-tags">
                        <button
                          class="badge violet"
                          v-for="g in groups.filter((g) => g.apps.includes(s.id))"
                          :key="g.id"
                          @click="edit('group', g)"
                        >
                          {{ g.name }}{{ g.enabled ? '' : ' · 已停用' }}
                        </button>
                        <small v-if="!groups.some((g) => g.apps.includes(s.id))">未分配</small>
                      </div>
                    </td>
                    <td data-label="活跃流">
                      <button
                        class="text-btn"
                        :aria-label="'查看' + s.name + '的转发连接'"
                        @click="go('connections', s.id)"
                      >
                        {{ s.connections }}
                      </button>
                    </td>
                    <td data-label="操作">
                      <button class="text-btn" @click="edit('service', s)">编辑</button
                      ><button
                        v-if="page === 'services'"
                        class="danger-btn"
                        @click="edit('delete', s)"
                      >
                        删除
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
              <table v-if="page === 'groups' && rows.length">
                <thead>
                  <tr>
                    <th>权限组名称</th>
                    <th>包含应用</th>
                    <th>在线 / 登记设备</th>
                    <th>链接有效期</th>
                    <th>状态</th>
                    <th>操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="p in rows" :key="p.id">
                    <td data-label="权限组名称">
                      <b>{{ p.name }}</b>
                    </td>
                    <td data-label="包含应用">
                      <div class="app-tags">
                        <small v-if="!p.apps.length">未选择应用</small>
                        <span class="badge violet" v-for="id in p.apps" :key="id">{{
                          state.services.find((s) => s.id === id)?.name || id
                        }}</span>
                      </div>
                    </td>
                    <td data-label="在线 / 登记设备">
                      <button class="text-btn" @click="showDevices(p)">
                        {{ p.online }} / {{ p.registered }}
                      </button>
                    </td>
                    <td data-label="链接有效期">
                      <button
                        class="text-btn"
                        v-if="p.link"
                        :class="{ 'danger-btn': p.expired }"
                        :title="p.expired ? '重置过期链接' : '修改有效期'"
                        @click="edit(p.expired ? 'reset' : 'expiry', p)"
                      >
                        {{
                          p.expired ? '已过期' : p.link.expiresAt ? time(p.link.expiresAt) : '永久'
                        }}
                        <Pencil :size="12" />
                      </button>
                      <span v-else>密钥不可用</span>
                    </td>
                    <td data-label="状态">
                      <span class="badge" :class="badges[p.status]">{{ p.status }}</span>
                    </td>
                    <td data-label="操作" class="group-actions">
                      <button
                        class="text-btn"
                        :disabled="!p.enabled || !!exporting || !p.link || p.expired"
                        @click="exportGroup(p, 'file')"
                        title="下载可多人共用的 .htunnel 文件"
                      >
                        <Download :size="14" />
                        {{
                          exporting?.id === p.id && exporting.mode === 'file'
                            ? '导出中…'
                            : '导出配置文件'
                        }}
                      </button>
                      <button
                        class="text-btn"
                        :disabled="!p.enabled || !!exporting || !p.link || p.expired"
                        @click="exportGroup(p, 'link')"
                        title="复制可重复登记设备的配置链接，仅限私发"
                      >
                        <Link2 :size="14" />
                        {{
                          exporting?.id === p.id && exporting.mode === 'link'
                            ? '复制中…'
                            : '复制导入链接'
                        }}
                      </button>
                      <button
                        class="text-btn"
                        :disabled="!p.link || !!exporting"
                        @click="edit('reset', p)"
                      >
                        重置链接
                      </button>
                      <button class="text-btn" @click="edit('group', p)">编辑</button>
                      <button
                        :class="p.enabled ? 'danger-btn' : 'text-btn'"
                        @click="edit('toggle', p)"
                      >
                        {{ p.enabled ? '停用' : '启用' }}
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
              <table v-if="page === 'devices'">
                <thead>
                  <tr>
                    <th>设备</th>
                    <th>权限组</th>
                    <th>状态</th>
                    <th>会话</th>
                    <th>最近连接变动</th>
                    <th>操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="d in rows" :key="d.id">
                    <td data-label="设备">
                      <div class="identity">
                        <span class="mini sky"><Monitor :size="18" /></span
                        ><span
                          ><b>{{ d.label || '未命名设备' }}</b
                          ><small>{{ d.id }}</small></span
                        >
                      </div>
                    </td>
                    <td data-label="权限组">{{ d.groupName }}</td>
                    <td data-label="状态">
                      <span class="badge" :class="badges[d.status]">{{ d.status }}</span>
                    </td>
                    <td data-label="会话">{{ d.sessions }}</td>
                    <td data-label="最近连接变动">{{ time(d.last) }}</td>
                    <td data-label="操作">
                      <button class="danger-btn" :disabled="d.revoked" @click="edit('revoke', d)">
                        撤销设备
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
              <table v-if="page === 'logs'">
                <thead>
                  <tr>
                    <th>时间</th>
                    <th>来源</th>
                    <th>活动</th>
                    <th>详情</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(e, i) in rows" :key="i">
                    <td data-label="时间">{{ time(e.time) }}</td>
                    <td data-label="来源">{{ e.actor }}</td>
                    <td data-label="活动">{{ e.text }}</td>
                    <td data-label="详情">{{ e.detail || '—' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-if="page === 'groups' && !groups.length" class="empty no-group">
              <Shield :size="32" />
              <h2>创建第一个权限组</h2>
              <p>勾选应用后即可导出 .htunnel 文件。朋友首次导入时会自动登记设备。</p>
              <button class="more" @click="state.services.length ? edit('group') : go('services')">
                {{ state.services.length ? '选择应用并创建' : '先添加应用'
                }}<ArrowRight :size="15" />
              </button>
            </div>
            <div v-else-if="!rows.length" class="empty">暂无符合条件的记录</div>
            <div v-if="page !== 'overview'" class="pager">
              <span>共 {{ records.length }} 条</span
              ><v-pagination
                v-if="records.length > 10"
                density="compact"
                v-model="per"
                :length="Math.ceil(records.length / 10)"
                :total-visible="5"
              />
            </div>
          </section>
          <footer v-if="page === 'overview'">
            <span>本次启动累计接收 {{ bytes(state.rx) }} · 发送 {{ bytes(state.tx) }}</span
            ><span>每 4 秒自动刷新</span>
          </footer>
        </div></v-main
      >
      <v-dialog :model-value="!!manualLink" @update:model-value="manualLink = ''" max-width="460">
        <v-card class="editor">
          <div class="panel-head"><h2>手动复制导入链接</h2></div>
          <div class="fields">
            <p>浏览器无法自动复制。请选中下方链接，复制后粘贴到客户端的「配置链接」中。</p>
            <v-textarea
              label="配置链接"
              readonly
              rows="4"
              :model-value="manualLink"
              @focus="$event.target.select()"
            />
            <div class="help">持有链接的人可以登记新设备，请仅私发给可信的朋友。</div>
          </div>
          <div class="actions"><v-btn color="primary" @click="manualLink = ''">关闭</v-btn></div>
        </v-card>
      </v-dialog>
      <Editor v-if="editor" :edit="editor" :request="mutate" @close="close" />
    </template>
    <v-snackbar v-model="toast" timeout="2200" location="bottom">{{ notice }}</v-snackbar>
  </v-app>
</template>
