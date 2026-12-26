<script setup>
import { computed, ref, shallowRef, onMounted, onUnmounted, watch, watchEffect } from 'vue'
import {
  ArrowUp,
  ArrowDown,
  ChevronDown,
  Monitor,
  MapPin,
  Server,
  Headphones,
  Box,
  Download,
  Search,
  X,
  Route,
  Clock3,
  Radio,
  Pause,
  Play,
  WifiOff,
} from '@lucide/vue'

const props = defineProps({ api: Function, publicAddr: String, services: Array, bytes: Function })
const service = defineModel('service')
const live = shallowRef(null),
  error = ref(''),
  paused = ref(false),
  busy = ref(false)
const history = ref(false),
  protocol = ref('全部'),
  query = ref(''),
  page = ref(1),
  expanded = ref(null)
const lanes = { game: '游戏', voice: '语音', bulk: '下载' }
const reasons = { session: 'SSH 会话断开', policy: '访问策略变更', closed: '转发结束' }
const size = 8
let timer,
  sequence = 0
async function reload() {
  if (busy.value) return
  const id = ++sequence
  busy.value = true
  try {
    const next = await props.api('connections')
    if (id !== sequence) return
    if (next.started !== live.value?.started) expanded.value = null
    live.value = next
    error.value = ''
  } catch (e) {
    if (id === sequence) error.value = e.message
  } finally {
    if (id === sequence) busy.value = false
  }
}
function tick() {
  if (!document.hidden && !paused.value) reload()
}
function toggle() {
  paused.value = !paused.value
  if (paused.value) {
    sequence++
    busy.value = false
  } else reload()
}
defineExpose({ reload })
onMounted(() => {
  reload()
  timer = setInterval(tick, 2000)
  document.addEventListener('visibilitychange', tick)
})
onUnmounted(() => {
  sequence++
  clearInterval(timer)
  document.removeEventListener('visibilitychange', tick)
})
const active = computed(() => live.value?.active || [])
const recent = computed(() => live.value?.recent || [])
const options = computed(() => {
  const names = new Map(props.services.map((s) => [s.id, s.name]))
  for (const r of [...active.value, ...recent.value])
    if (!names.has(r.service)) names.set(r.service, r.name)
  if (service.value !== '全部' && !names.has(service.value)) names.set(service.value, service.value)
  return [...names]
})
const summary = computed(() => {
  const all = active.value
  return [
    [Route, '当前连接', all.length, '条'],
    [Monitor, '转发设备', new Set(all.map((r) => r.device)).size, '台'],
    [ArrowUp, '上行速率', props.bytes(all.reduce((n, r) => n + r.rxRate, 0)), '/s'],
    [ArrowDown, '下行速率', props.bytes(all.reduce((n, r) => n + r.txRate, 0)), '/s'],
  ]
})
const filtered = computed(() => {
  const key = query.value.trim().toLowerCase()
  return (history.value ? recent.value : active.value).filter(
    (r) =>
      (service.value === '全部' || service.value === r.service) &&
      (protocol.value === '全部' || protocol.value === r.protocol.toUpperCase()) &&
      (!key ||
        [
          r.name,
          r.service,
          r.groupName,
          r.device,
          r.label,
          r.source,
          r.network || '',
          r.region || '',
          r.entry,
          r.target,
          r.outbound,
          '#' + r.id,
        ].some((s) => s.toLowerCase().includes(key))),
  )
})
const rows = computed(() => filtered.value.slice((page.value - 1) * size, page.value * size))
watch([history, query, protocol, service], () => {
  page.value = 1
  expanded.value = null
})
watch(page, () => (expanded.value = null))
watch(filtered, (rs) => {
  page.value = Math.min(page.value, Math.max(1, Math.ceil(rs.length / size)))
})
// Keep a visible row selected across polls. Zero means the user collapsed it.
watchEffect(() => {
  if (expanded.value !== 0 && !rows.value.some((r) => r.id === expanded.value))
    expanded.value = rows.value[0]?.id ?? null
})
function reset() {
  query.value = ''
  protocol.value = service.value = '全部'
}
function duration(ms) {
  const s = Math.max(0, Math.floor(ms / 1000))
  if (s === 0) return '不足 1 秒'
  return [
    s >= 86400 ? Math.floor(s / 86400) + '天' : '',
    s >= 3600 ? (Math.floor(s / 3600) % 24) + '时' : '',
    s >= 60 ? (Math.floor(s / 60) % 60) + '分' : '',
    (s % 60) + '秒',
  ].join('')
}
const clock = (t) => new Date(t).toLocaleTimeString('zh-CN', { hour12: false })
const stamp = (t) => new Date(t).toLocaleString('zh-CN', { hour12: false })
function details(r) {
  return [
    ['设备 ID', r.device],
    ['客户端 IP 归属地', r.region || r.network || '归属地未知'],
    ['配置的公网入口', props.publicAddr || '未设置'],
    ['服务端出站', r.outbound],
    ['开始时间', stamp(r.started)],
    ['最后传输', r.last ? stamp(r.last) : '暂无数据'],
    ...(r.ended
      ? [
          ['结束时间', stamp(r.ended)],
          ['结束原因', reasons[r.reason]],
        ]
      : []),
    ...(r.protocol === 'tcp'
      ? [['后端 TCP 建连', (r.dialMicros / 1000).toFixed(2) + ' ms']]
      : [
          ['上行 / 下行包数', r.rxPackets + ' / ' + r.txPackets],
          ['转发器丢弃', r.drops + ' 包'],
        ]),
  ]
}
</script>
<template>
  <div class="flows">
    <div class="alert" v-if="error">
      <WifiOff :size="18" /> 连接数据更新失败 {{ error }} {{ live ? '· 当前显示上次快照' : '' }}
    </div>
    <div class="live-head">
      <span
        ><i class="status-dot" :class="{ down: error || paused }" />{{
          error ? '更新中断' : paused ? '已暂停' : live ? '实时更新' : '读取中'
        }}<template v-if="live">
          · {{ clock(live.now) }} · {{ live.sessions }} 个 SSH 会话</template
        ></span
      >
      <button @click="toggle" class="more">
        <component :is="paused ? Play : Pause" :size="14" />{{ paused ? '继续刷新' : '暂停刷新' }}
      </button>
    </div>
    <template v-if="live">
      <section class="panel metrics">
        <div v-for="[icon, title, value, unit] in summary" :key="title">
          <span><component :is="icon" :size="16" />{{ title }}</span>
          <strong
            >{{ value }}<small>{{ unit }}</small></strong
          >
        </div>
      </section>
      <div class="filter-line">
        <div class="tabs">
          <button :class="{ pick: !history }" @click="history = false">
            正在转发 <b>{{ active.length }}</b>
          </button>
          <button :class="{ pick: history }" @click="history = true">
            最近结束 <b>{{ recent.length }}</b>
          </button>
        </div>
        <div class="criteria">
          <div class="search">
            <Search :size="16" /><input
              v-model="query"
              placeholder="权限组、IP、归属地或应用"
              aria-label="搜索连接"
            /><button v-if="query" @click="query = ''" aria-label="清除搜索">
              <X :size="16" />
            </button>
          </div>
          <label class="service"
            ><select v-model="service" aria-label="选择服务">
              <option value="全部">全部服务</option>
              <option v-for="[id, name] in options" :key="id" :value="id">
                {{ name }} · {{ id }}
              </option></select
            ><ChevronDown :size="14"
          /></label>
          <div class="segments">
            <button
              v-for="p in ['全部', 'TCP', 'UDP']"
              :key="p"
              :class="{ chosen: protocol === p }"
              @click="protocol = p"
            >
              {{ p }}
            </button>
          </div>
        </div>
      </div>
      <section class="panel vacant" v-if="!rows.length">
        <div class="blank-route"><Monitor /><i /><Radio /><i /><Server /></div>
        <template v-if="query || protocol !== '全部' || service !== '全部'"
          ><h2>没有匹配的连接</h2>
          <button class="more" @click="reset">清除筛选条件</button></template
        >
        <template v-else-if="history"
          ><h2>暂无已结束的连接</h2>
          <p>本次启动以来，最近结束的 50 条转发会保留在这里。</p></template
        >
        <template v-else
          ><h2>当前没有转发连接</h2>
          <p>
            {{
              live.sessions
                ? '隧道已连通，正在等待客户端访问服务。'
                : '客户端连接隧道并访问服务后，这里会显示实际转发路径。'
            }}
          </p>
          <button v-if="recent.length" @click="history = true" class="more">
            查看最近结束的连接
          </button></template
        >
      </section>
      <article
        class="panel route-card"
        :class="{ open: expanded === r.id }"
        v-for="r in rows"
        :key="live.started + '-' + r.id"
      >
        <button
          class="route-head"
          @click="expanded = expanded === r.id ? 0 : r.id"
          :aria-expanded="expanded === r.id"
        >
          <span class="badge" :class="r.protocol === 'tcp' ? 'violet' : 'sky'">{{
            r.protocol.toUpperCase()
          }}</span>
          <strong>{{ r.name }}</strong><span class="route-id">#{{ r.id }}</span>
          <span class="status"
            ><i v-if="!r.ended" class="status-dot" />{{ r.ended ? '已结束' : '转发中' }}</span
          >
          <span class="age"
            ><Clock3 :size="14" />{{ duration((r.ended || live.now) - r.started) }}</span
          >
          <span class="expand"
            >{{ expanded === r.id ? '收起' : '详情' }}<ChevronDown :size="16"
          /></span>
        </button>
        <div class="road">
          <div class="node">
            <span class="glyph"><Monitor :size="20" /></span>
            <div>
              <small>权限组 · {{ r.groupName }}</small>
              <div class="peer">
                <strong>{{ r.label || r.groupName }}</strong>
                <span v-if="r.network" class="geo" :title="r.region || r.network"
                  ><MapPin :size="12" />{{ r.network }}</span
                >
              </div>
              <code>{{ r.source }}</code>
            </div>
          </div>
          <div
            class="wire"
            :class="{
              upstream: !r.ended && !paused && !error && r.rxRate > 0,
              downstream: !r.ended && !paused && !error && r.txRate > 0,
            }"
          >
            <span>SSH</span><i aria-hidden="true" /><i aria-hidden="true" />
          </div>
          <div class="node hub">
            <span class="glyph"><Radio :size="21" /></span>
            <div>
              <small>隧道入口</small><strong>HTunnel</strong><code>{{ r.entry }}</code>
            </div>
          </div>
          <div
            class="wire second"
            :class="{
              upstream: !r.ended && !paused && !error && r.rxRate > 0,
              downstream: !r.ended && !paused && !error && r.txRate > 0,
            }"
          >
            <span>{{ lanes[r.lane] }}通道</span><i aria-hidden="true" /><i aria-hidden="true" />
          </div>
          <div class="node target">
            <span class="glyph"
              ><component
                :is="r.lane === 'game' ? Box : r.lane === 'voice' ? Headphones : Download"
                :size="20"
            /></span>
            <div>
              <small>目标服务 · {{ r.service }}</small
              ><strong>{{ r.name }}</strong
              ><code>{{ r.target }}</code>
            </div>
          </div>
        </div>
        <div class="transfer">
          <span class="up"
            ><ArrowUp :size="15" />上行 <strong>{{ bytes(r.rx) }}</strong><small v-if="!r.ended"
              >{{ bytes(r.rxRate) }}/s</small
            ></span
          >
          <div class="ratio" v-if="r.rx + r.tx">
            <i :style="{ width: (100 * r.rx) / (r.rx + r.tx) + '%' }" />
          </div>
          <span class="downlink"
            ><ArrowDown :size="15" />下行 <strong>{{ bytes(r.tx) }}</strong><small v-if="!r.ended"
              >{{ bytes(r.txRate) }}/s</small
            ></span
          >
        </div>
        <Transition name="reveal"
          ><div class="flow-detail" v-if="expanded === r.id">
            <div>
              <dl>
                <div v-for="[title, value] in details(r)" :key="title">
                  <dt>{{ title }}</dt>
                  <dd>{{ value }}</dd>
                </div>
              </dl>
            </div>
          </div></Transition
        >
      </article>
      <div class="foot">
        <span
          >{{ filtered.length }} 条匹配 ·
          {{
            history ? '仅保留最近 50 条，重启后清空' : '每 2 秒刷新 · 上行指客户端发往后端'
          }}</span
        >
        <v-pagination
          v-if="filtered.length > size"
          v-model="page"
          :length="Math.ceil(filtered.length / size)"
          :total-visible="5"
          density="compact"
        />
      </div>
    </template>
  </div>
</template>
<style scoped>
.flows {
  display: grid;
  gap: 10px;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr);
}
.live-head,
.live-head span,
.metrics span,
.filter-line,
.criteria,
.tabs,
.tabs button,
.service,
.route-head,
.route-head span,
.node,
.transfer,
.transfer span,
.foot,
.blank-route {
  display: flex;
  align-items: center;
  gap: 8px;
}
.live-head,
.filter-line,
.foot,
.transfer {
  justify-content: space-between;
  flex-wrap: wrap;
}
.live-head {
  font-size: 12px;
  color: var(--muted);
  padding-inline: 2px;
}
.metrics {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  padding: 12px 0;
}
.metrics div {
  padding: 0 16px;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 3px 14px;
  border-left: 1px solid var(--line);
}
.metrics div:first-child {
  border-left: 0;
}
.metrics span {
  font-size: 13px;
  color: var(--sub);
}
.metrics svg,
.up svg {
  color: var(--purple);
}
.metrics div:last-child svg,
.downlink svg {
  color: var(--good);
}
.metrics strong {
  font-size: 19px;
  white-space: nowrap;
  display: block;
  margin-top: 0;
  line-height: 1.3;
}
.metrics small {
  font-size: 12px;
  font-weight: 400;
  margin-left: 4px;
}
.filter-line {
  margin: 0;
  gap: 12px;
}
.criteria {
  flex-wrap: wrap;
}
.search,
.service {
  background: rgb(var(--v-theme-surface));
  height: 33px;
}
.search {
  width: 215px;
}
.service {
  position: relative;
  border: 1px solid var(--line);
  border-radius: 9px;
  color: var(--sub);
}
.service select {
  appearance: none;
  width: 124px;
  font-size: 13px;
  cursor: pointer;
  padding: 6px 26px 6px 10px;
  text-overflow: ellipsis;
}
.service option {
  background: rgb(var(--v-theme-surface));
  color: var(--ink);
}
.service svg {
  position: absolute;
  right: 9px;
  pointer-events: none;
}
.tabs {
  gap: 18px;
}
.tabs button {
  color: var(--sub);
  height: 34px;
  border-bottom: 2px solid transparent;
  font-weight: 550;
}
.tabs b {
  color: inherit;
  padding: 1px 6px;
  border-radius: 6px;
  background: var(--line);
  font-size: 12px;
}
.tabs .pick {
  color: var(--purple);
  border-color: currentColor;
}
.pick b {
  background: #8d72fb1f;
}
.route-card {
  overflow: hidden;
}
.route-head {
  width: 100%;
  text-align: left;
  color: var(--muted);
  padding: 9px 14px;
  font-size: 13px;
  gap: 11px;
}
.route-head:hover {
  background: var(--tint);
}
.route-head strong {
  font-size: 14px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.route-head .sky {
  color: var(--sky);
  background: #3685ec18;
}
.route-id,
.age,
.expand,
.status {
  white-space: nowrap;
}
.status {
  margin-left: auto;
}
.age {
  color: var(--sub);
  padding-right: 12px;
  border-right: 1px solid var(--line);
}
.expand {
  color: var(--purple);
}
.route-head[aria-expanded='true'] .expand svg {
  transform: rotate(180deg);
}
.road {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(66px, 12%) minmax(0, 1fr) minmax(66px, 12%) minmax(
      0,
      1fr
    );
  align-items: center;
  padding: 0 14px;
}
.node {
  padding: 8px 12px;
  border: 1px solid var(--line);
  border-radius: 9px;
  gap: 10px;
  min-height: 76px;
  overflow-wrap: anywhere;
}
.node > div {
  min-width: 0;
}
.peer {
  display: flex;
  align-items: center;
  gap: 3px 8px;
  flex-wrap: wrap;
}
.geo {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px 6px;
  border-radius: 5px;
  font-size: 12px;
  color: var(--sky);
  background: #3685ec12;
}
.glyph {
  display: grid;
  place-items: center;
  border-radius: 8px;
  width: 31px;
  height: 31px;
  flex-shrink: 0;
  color: var(--sky);
  background: #3685ec14;
}
.hub {
  border-color: color-mix(in srgb, var(--purple) 48%, transparent);
  background: color-mix(in srgb, var(--purple) 5%, transparent);
}
.hub .glyph {
  background: #6953e8;
  color: white;
}
.target .glyph {
  color: var(--good);
  background: #0dbea918;
}
.node strong,
.node code {
  display: block;
  margin-top: 0;
}
.node strong {
  font-size: 14px;
}
.node code {
  color: var(--sub);
  font:
    12px/1.5 Consolas,
    monospace;
}
.wire {
  position: relative;
  height: 2px;
  background: color-mix(in srgb, currentColor 32%, transparent);
  color: var(--purple);
}
.second {
  color: var(--good);
}
.wire span {
  position: absolute;
  bottom: 9px;
  width: 100%;
  font-size: 12px;
  text-align: center;
}
.wire:after,
.wire:before {
  content: '';
  position: absolute;
  width: 6px;
  height: 6px;
  top: -2px;
  border-radius: 100%;
  background: currentColor;
}
.wire:before {
  left: -3px;
}
.wire:after {
  right: -3px;
}

.wire i {
  display: none;
  position: absolute;
  inset: 0;
  pointer-events: none;
}
.wire i::after {
  content: '';
  position: absolute;
  top: 50%;
  left: 0;
  width: 6px;
  height: 6px;
  transform: translate(-50%, -50%);
  border-radius: 50%;
  background: currentColor;
  box-shadow: 0 0 6px currentColor;
}
.flow-detail {
  display: grid;
  grid-template-rows: 1fr;
}
.flow-detail > div {
  overflow: hidden;
  min-height: 0;
}
.route-card.open {
  border-color: color-mix(in srgb, var(--purple) 32%, var(--line));
}
@media (prefers-reduced-motion: no-preference) {
  .wire.upstream i:first-of-type,
  .wire.downstream i:last-of-type {
    display: block;
    animation: pass 2.1s linear infinite;
  }
  .wire.downstream i:last-of-type {
    animation-direction: reverse;
    animation-delay: -0.4s;
  }
  @keyframes pass {
    0% {
      transform: translateX(0);
      opacity: 0;
    }
    15%,
    85% {
      opacity: 1;
    }
    100% {
      transform: translateX(100%);
      opacity: 0;
    }
  }
  .expand svg {
    transition: transform 0.23s ease;
  }
  .ratio i {
    transition: width 0.55s ease-out;
  }
  .route-card {
    animation: arrive 0.22s ease-out;
    transition: border-color 0.2s;
  }
  .reveal-enter-active,
  .reveal-leave-active {
    transition:
      grid-template-rows 0.23s ease,
      opacity 0.2s;
  }
  .reveal-enter-from,
  .reveal-leave-to {
    grid-template-rows: 0fr;
    opacity: 0;
  }
  .tabs button {
    transition:
      color 0.16s,
      border-color 0.18s;
  }
  .live-head .status-dot:not(.down) {
    animation: signal 2.4s ease-out infinite;
  }
  @keyframes signal {
    0% {
      box-shadow: 0 0 0 0 #18bb8860;
    }
    70%,
    100% {
      box-shadow: 0 0 0 6px transparent;
    }
  }
}
@media (min-width: 1260px) {
  .route-card dl {
    grid-template-columns: minmax(0, 1.2fr) repeat(3, minmax(0, 1fr));
  }
}
@media (max-width: 800px) and (prefers-reduced-motion: no-preference) {
  .wire.upstream i:first-of-type,
  .wire.downstream i:last-of-type {
    animation-name: vertical-pass;
  }
  .wire i::after {
    left: 50%;
    top: 0;
  }
  @keyframes vertical-pass {
    0% {
      transform: translateY(0);
      opacity: 0;
    }
    20%,
    80% {
      opacity: 1;
    }
    100% {
      transform: translateY(100%);
      opacity: 0;
    }
  }
}
.transfer {
  font-size: 13px;
  color: var(--sub);
  padding: 9px 14px;
  gap: 20px;
}
.ratio {
  height: 4px;
  background: var(--aqua);
  border-radius: 5px;
  flex: 1;
  overflow: hidden;
}
.ratio i {
  display: block;
  height: 100%;
  background: var(--purple);
}
dl {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
  padding: 9px 14px;
  background: color-mix(in srgb, var(--tint) 58%, transparent);
  border-top: 1px solid var(--line);
}
dt,
.foot,
.vacant p {
  font-size: 12px;
  color: var(--muted);
}
dd {
  font-size: 13px;
  color: var(--ink);
  overflow-wrap: anywhere;
  margin-top: 1px;
}
.vacant {
  padding: 36px 16px;
  display: grid;
  justify-items: center;
  gap: 9px;
  text-align: center;
}
.blank-route {
  color: var(--purple);
  margin-bottom: 8px;
}
.blank-route i {
  width: 42px;
  border-top: 2px dotted var(--line);
}
@media (max-width: 1180px) {
  .node {
    padding: 7px 9px;
    gap: 9px;
  }
  .glyph {
    width: 29px;
    height: 32px;
    border-radius: 8px;
  }
  .metrics div {
    padding: 0 12px;
    gap: 2px 8px;
  }
  .metrics strong {
    font-size: 17px;
  }
}
@media (max-width: 800px) {
  .criteria {
    flex: 1 1 100%;
  }
  .search {
    flex: 1 1 170px;
  }
  .service select {
    width: 114px;
  }
  .metrics {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px 0;
    padding: 10px 0;
  }
  .metrics div:nth-child(odd) {
    border: 0;
  }
  .metrics strong {
    font-size: 17px;
  }
  .road {
    grid-template-columns: minmax(0, 1fr);
    padding: 0 10px;
  }
  .node {
    min-height: 0;
    padding: 6px 10px;
    gap: 9px;
  }
  .node strong,
  .node code {
    display: inline-block;
    margin: 0 10px 0 0;
    vertical-align: middle;
  }
  .node small {
    display: block;
  }
  .node strong {
    font-size: 14px;
  }
  .wire {
    height: 21px;
    width: 2px;
    margin-left: 24px;
  }
  .wire span {
    width: max-content;
    left: 12px;
    bottom: 1px;
  }
  .wire:before,
  .wire:after {
    left: -2px;
  }
  .wire:after {
    top: auto;
    bottom: -2px;
  }
  .ratio,
  .route-id {
    display: none;
  }
  .route-head {
    gap: 7px;
    font-size: 12px;
    padding: 9px 10px;
  }
  .route-head strong {
    font-size: 14px;
  }
  .route-head .age {
    display: none;
  }
  .transfer {
    padding: 9px 10px;
    gap: 10px;
    font-size: 12px;
  }
  .transfer span {
    display: grid;
    grid-template-columns: auto auto 1fr;
    gap: 3px;
  }
  .transfer small {
    grid-column: 2/-1;
  }
  dl > div:first-child {
    grid-column: 1 / -1;
  }
  dl {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    padding: 9px 10px;
  }
}
@media (max-width: 1259px) {
  .metrics div {
    flex-direction: column;
    align-items: flex-start;
  }
}
@media (max-width: 600px) {
  .criteria .search {
    flex: 1 1 100%;
  }
  .service {
    flex: 1;
    min-width: 0;
  }
  .service select {
    width: 100%;
  }
}
</style>
