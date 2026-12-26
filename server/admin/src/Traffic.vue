<script setup>
import { computed, ref } from 'vue'
import { ArrowUpRight, ArrowDownLeft } from '@lucide/vue'
const props = defineProps({ state: Object })
const span = ref(5),
  index = ref(null)
const fmt = (t) =>
  new Date(t * 1000).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })
const current = computed(() => props.state.history?.at(-1) || { rx: 0, tx: 0 })
const data = computed(() => {
  const count = 60,
    end = props.state.now,
    step = (span.value * 60) / count
  const slots = Array.from({ length: count + 1 }, (_, i) => ({
    time: end - (count - i) * step,
    rx: 0,
    tx: 0,
    n: 0,
  }))
  for (const point of props.state.history || []) {
    const i = count - Math.round((end - point.time) / step)
    if (slots[i]) {
      slots[i].rx += point.rx
      slots[i].tx += point.tx
      slots[i].n++
    }
  }
  return slots.map((p) => ({ ...p, rx: p.rx / (p.n || 1), tx: p.tx / (p.n || 1) }))
})
const max = computed(() => {
  const peak = Math.max(1024, ...data.value.map((s) => Math.max(s.rx, s.tx)))
  const power = 10 ** Math.floor(Math.log10(peak / 1024))
  return Math.ceil(peak / 1024 / power) * power
})
function rate(b) {
  return b >= 1048576 ? (b / 1048576).toFixed(2) + ' MiB/s' : (b / 1024).toFixed(2) + ' KiB/s'
}
function path(field, fill) {
  const points = data.value.flatMap((p, i) =>
    p.n ? [[i * 10, 160 - (p[field] / 1024 / max.value) * 156]] : [],
  )
  if (!points.length) return ''
  return (
    'M' + points.join(' L') + (fill ? ' L' + points.at(-1)[0] + ',160 L' + points[0][0] + ',160 Z' : '')
  )
}
function hover(e) {
  const r = e.currentTarget.getBoundingClientRect()
  index.value = Math.max(0, Math.min(60, Math.round(((e.clientX - r.left) / r.width) * 60)))
}
</script>
<template>
  <section class="panel traffic">
    <div class="panel-head">
      <h2>实时流量</h2>
      <div class="segments">
        <button v-for="m in [5, 15, 60]" :key="m" :class="{ chosen: m === span }" @click="span = m">
          {{ m === 60 ? '1 小时' : m + ' 分钟' }}
        </button>
      </div>
    </div>
    <div class="legend">
      <span
        ><ArrowDownLeft :size="16" color="var(--purple)" />接收
        <strong>{{ rate(current.rx) }}</strong></span
      ><span
        ><ArrowUpRight :size="16" color="var(--aqua)" />发送
        <strong>{{ rate(current.tx) }}</strong></span
      >
    </div>
    <div class="chart">
      <div class="plot" @pointermove="hover" @pointerleave="index = null">
        <div v-for="i in 5" :key="i" class="gridline" :style="{ top: (i - 1) * 25 + '%' }">
          <span>{{ Number(((max * (5 - i)) / 4).toFixed(2)) }}</span>
        </div>
        <svg viewBox="0 0 600 164" preserveAspectRatio="none">
          <defs>
            <linearGradient
              v-for="(color, k) in { rx: '#6a54ee', tx: '#14bda7' }"
              :key="k"
              :id="k"
              x2="0"
              y2="1"
            >
              <stop :stop-color="color" stop-opacity=".22" />
              <stop offset="1" :stop-color="color" stop-opacity=".015" />
            </linearGradient>
          </defs>
          <g v-for="(color, k) in { rx: 'var(--purple)', tx: 'var(--aqua)' }" :key="k">
            <path :d="path(k, true)" :fill="'url(#' + k + ')'" />
            <path
              :d="path(k, false)"
              fill="none"
              :stroke="color"
              stroke-width="2.4"
              vector-effect="non-scaling-stroke"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </g>
        </svg>
        <small v-if="!data.some((p) => p.rx || p.tx)" class="no-traffic">当前时段暂无转发流量</small>
        <template v-if="index !== null">
          <div class="cursor" :style="{ left: (index / 60) * 100 + '%' }"></div>
          <div
            class="tip"
            :style="{
              left: (index / 60) * 100 + '%',
              transform: index > 30 ? 'translateX(-105%)' : 'translateX(5%)',
            }"
          >
            {{ fmt(data[index].time) }}<br />
            <template v-if="data[index].n"
              >接收 {{ rate(data[index].rx) }}<br />发送 {{ rate(data[index].tx) }}</template
            ><template v-else>暂无采样</template>
          </div>
        </template>
      </div>
      <div class="times">
        <span v-for="i in [0, 12, 24, 36, 48, 60]" :key="i">{{ fmt(data[i].time) }}</span>
      </div>
    </div>
  </section>
</template>
