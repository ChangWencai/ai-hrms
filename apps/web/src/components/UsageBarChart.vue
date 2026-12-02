<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { BarChart } from 'echarts/charts'
import { GridComponent, TooltipComponent } from 'echarts/components'
import { init, use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import type { ECharts } from 'echarts/core'

use([BarChart, GridComponent, TooltipComponent, CanvasRenderer])

const props = defineProps<{
  labels: string[]
  values: number[]
  title: string
  unit?: string
}>()

const chartRef = ref<HTMLDivElement | null>(null)
let chart: ECharts | null = null

const option = computed(() => ({
  title: { text: props.title, left: 0, textStyle: { fontSize: 14, color: '#1f2937', fontWeight: 500 } },
  tooltip: {
    trigger: 'axis',
    valueFormatter: (value: unknown) => String(value) + (props.unit ?? ''),
  },
  grid: { left: 8, right: 12, top: 40, bottom: 8, containLabel: true },
  xAxis: {
    type: 'category',
    data: props.labels,
    axisLine: { lineStyle: { color: '#e4e7ec' } },
    axisLabel: { color: '#667085' },
  },
  yAxis: {
    type: 'value',
    splitLine: { lineStyle: { color: '#f2f4f7' } },
    axisLabel: { color: '#667085' },
  },
  series: [
    {
      type: 'bar',
      data: props.values,
      barMaxWidth: 28,
      itemStyle: { color: '#2563eb', borderRadius: [6, 6, 0, 0] },
    },
  ],
}))

function resize(): void {
  chart?.resize()
}

onMounted(() => {
  if (!chartRef.value) return
  chart = init(chartRef.value)
  chart.setOption(option.value)
  window.addEventListener('resize', resize)
})

watch(option, (next) => {
  chart?.setOption(next, true)
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', resize)
  chart?.dispose()
  chart = null
})
</script>

<template>
  <div ref="chartRef" class="usage-chart" role="img" :aria-label="title + ' 柱状图，等价数据见下方表格'" />
</template>

<style scoped>
.usage-chart {
  width: 100%;
  height: 240px;
  min-width: 0;
}
</style>
