<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as riskApi from '@/api/risk'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate } from '@/utils/format'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))

const result = ref<riskApi.RiskScanResult | null>(null)
const loading = ref(false)
const localError = ref<ApiError | null>(null)
const range = ref({ from: '', to: '' })

const severityMeta: Record<string, { label: string; type: 'danger' | 'warning' | 'info' }> = {
  high: { label: '高', type: 'danger' },
  medium: { label: '中', type: 'warning' },
  low: { label: '低', type: 'info' },
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    result.value = await riskApi.listRiskInsights(tenantId.value, {
      from: range.value.from || undefined,
      to: range.value.to || undefined,
    })
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="risk-view">
    <PageHeader
      title="主动风险提醒"
      description="从既有数据中聚合需要人工排查的信号。每项都展示依据，并说明结论的不确定性。"
    />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-card shadow="never" class="risk-view__filter filter-panel">
      <div class="risk-view__range filter-grid">
        <div class="filter-field">
          <label for="risk-from">开始日期</label>
          <el-date-picker id="risk-from" v-model="range.from" type="date" format="YYYY-MM-DD" value-format="YYYY-MM-DD" placeholder="选择日期" />
        </div>
        <div class="filter-field">
          <label for="risk-to">结束日期</label>
          <el-date-picker id="risk-to" v-model="range.to" type="date" format="YYYY-MM-DD" value-format="YYYY-MM-DD" placeholder="选择日期" />
        </div>
        <div class="filter-actions">
          <el-button type="primary" :loading="loading" @click="load">扫描风险</el-button>
        </div>
      </div>
      <p v-if="result" class="risk-view__period muted small">
        本次扫描范围：{{ formatDate(result.from) }} 至 {{ formatDate(result.to) }}
      </p>
    </el-card>

    <el-skeleton v-if="loading" :rows="4" animated />

    <template v-else-if="result">
      <el-alert type="info" :closable="false" show-icon :title="result.notes" class="risk-view__notes" />

      <EmptyState
        v-if="result.items.length === 0"
        title="没有达到阈值的风险信号"
        description="可以调整观察期后重新扫描。"
      />

      <el-card v-for="item in result.items" :key="item.riskId" shadow="never" class="risk-view__item">
        <template #header>
          <div class="risk-view__header">
            <span>{{ item.title }}</span>
            <el-tag :type="severityMeta[item.severity]?.type ?? 'info'" size="small">
              {{ severityMeta[item.severity]?.label ?? item.severity }}
            </el-tag>
          </div>
        </template>

        <dl class="risk-view__evidence">
          <div v-for="evidence in item.evidence" :key="evidence.label">
            <dt>{{ evidence.label }}</dt>
            <dd>{{ evidence.value }}</dd>
          </div>
        </dl>

        <p class="risk-view__suggestion"><strong>建议：</strong>{{ item.suggestion }}</p>
        <p class="risk-view__uncertainty"><strong>不确定性：</strong>{{ item.uncertainty }}</p>
      </el-card>
    </template>
  </div>
</template>

<style scoped>
.risk-view__filter {
  margin-bottom: 16px;
}

.risk-view__range {
  grid-template-columns: repeat(2, minmax(0, 12rem)) max-content;
}

.risk-view__period {
  margin-top: 12px;
}

@container (max-width: 31rem) {
  .risk-view__range {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .risk-view__range .filter-actions {
    grid-column: 1 / -1;
  }

  .risk-view__range .el-button {
    flex: 1;
  }
}

@container (max-width: 21rem) {
  .risk-view__range {
    grid-template-columns: minmax(0, 1fr);
  }
}

.risk-view__notes {
  margin-bottom: 16px;
}

.risk-view__item {
  margin-bottom: 12px;
}

.risk-view__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.risk-view__evidence {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 28px;
  margin: 0 0 12px;
}

.risk-view__evidence dt {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

.risk-view__evidence dd {
  margin: 0;
  font-weight: 600;
}

.risk-view__suggestion,
.risk-view__uncertainty {
  margin: 0 0 6px;
  font-size: 13px;
  line-height: 1.6;
}
</style>
