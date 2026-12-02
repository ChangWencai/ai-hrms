<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import * as settingsApi from '@/api/settings'
import { useCursorList } from '@/composables/useCursorList'
import { formatDateTime } from '@/utils/format'
import { OUTCOME_META } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import CursorPager from '@/components/CursorPager.vue'
import type { AuditEvent } from '@/api/types'

const route = useRoute()
const actionCode = ref('')
const outcome = ref('')
const category = ref('')
const from = ref('')
const to = ref('')

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})

const list = useCursorList<AuditEvent>({
  pageSize: 20,
  fetchPage: ({ cursor, pageSize }) =>
    settingsApi.listAuditEvents(tenantId.value, {
      cursor,
      pageSize,
      actionCode: actionCode.value || undefined,
      outcome: outcome.value || undefined,
      category: category.value || undefined,
      from: from.value || undefined,
      to: to.value || undefined,
    }),
})

const outcomeOptions = [
  { label: '全部结果', value: '' },
  { label: '成功', value: 'success' },
  { label: '拒绝', value: 'denied' },
  { label: '失败', value: 'failed' },
]
const categoryOptions = [
  { label: '全部分类', value: '' },
  { label: 'AI', value: 'ai' },
  { label: '工作流', value: 'workflow' },
  { label: '知识库', value: 'knowledge' },
  { label: '数据访问', value: 'data_access' },
  { label: '权限', value: 'permission' },
]

async function reload(): Promise<void> {
  list.reset()
  await list.loadFirst()
}

function clearFilters(): void {
  actionCode.value = ''
  outcome.value = ''
  category.value = ''
  from.value = ''
  to.value = ''
  void reload()
}

onMounted(reload)
</script>

<template>
  <div class="page">
    <PageHeader title="AI 审计" description="按时间、动作、结果与分类查询授权范围内的脱敏摘要；不返回密文、完整 Prompt 或工具原始参数。">
      <template #actions>
        <el-button @click="reload">刷新</el-button>
      </template>
    </PageHeader>

    <div class="card filter-panel">
      <div class="filters filter-grid">
        <div class="filter-field">
          <label for="audit-from">开始时间</label>
          <el-date-picker id="audit-from" v-model="from" type="datetime" placeholder="选择日期和时间" value-format="YYYY-MM-DDTHH:mm:ss[Z]" @change="reload" />
        </div>
        <div class="filter-field">
          <label for="audit-to">结束时间</label>
          <el-date-picker id="audit-to" v-model="to" type="datetime" placeholder="选择日期和时间" value-format="YYYY-MM-DDTHH:mm:ss[Z]" @change="reload" />
        </div>
        <div class="filter-field">
          <label for="audit-action">动作代码</label>
          <el-input id="audit-action" v-model="actionCode" placeholder="例如 ai.run" clearable @keyup.enter="reload" @clear="reload" />
        </div>
        <div class="filter-field">
          <label for="audit-outcome">结果</label>
          <el-select id="audit-outcome" v-model="outcome" placeholder="全部结果" @change="reload">
            <el-option v-for="option in outcomeOptions" :key="option.value" :label="option.label" :value="option.value" />
          </el-select>
        </div>
        <div class="filter-field">
          <label for="audit-category">分类</label>
          <el-select id="audit-category" v-model="category" placeholder="全部分类" @change="reload">
            <el-option v-for="option in categoryOptions" :key="option.value" :label="option.label" :value="option.value" />
          </el-select>
        </div>
        <div class="filter-actions">
          <el-button type="primary" :loading="list.loading.value" @click="reload">查询</el-button>
          <el-button text @click="clearFilters">清空筛选</el-button>
        </div>
      </div>

      <ErrorNotice :error="list.error.value" :on-retry="reload" />

      <div class="table-scroll">
        <el-table :data="list.items.value" v-loading="list.loading.value" size="small" row-key="eventId">
          <template #empty>没有符合条件的审计记录</template>
          <el-table-column label="时间" width="160">
            <template #default="{ row }">{{ formatDateTime(row.occurredAt) }}</template>
          </el-table-column>
          <el-table-column label="操作者" width="150">
            <template #default="{ row }">
              <div>{{ row.actorName }}</div>
              <span class="muted small">{{ row.actorRole }}</span>
            </template>
          </el-table-column>
          <el-table-column label="动作" min-width="170">
            <template #default="{ row }">
              <div>{{ row.actionLabel }}</div>
              <span class="muted small mono">{{ row.actionCode }}</span>
            </template>
          </el-table-column>
          <el-table-column label="结果" width="100">
            <template #default="{ row }"><StatusTag :meta="OUTCOME_META[row.outcome] ?? { label: row.outcome, tone: 'neutral', icon: 'info' }" /></template>
          </el-table-column>
          <el-table-column prop="resourceLabel" label="资源" width="140" />
          <el-table-column prop="summary" label="脱敏摘要" min-width="260" />
          <el-table-column label="关联 ID" width="160">
            <template #default="{ row }"><span class="mono muted">{{ row.traceId }}</span></template>
          </el-table-column>
        </el-table>
      </div>
      <CursorPager :has-more="list.hasMore.value" :loading="list.loading.value" :loaded="list.loaded.value" @more="list.loadMore" />
    </div>
  </div>
</template>

<style scoped>
.filters {
  grid-template-columns: repeat(2, minmax(12.5rem, 1.35fr)) minmax(9rem, 1fr) repeat(2, minmax(6rem, .75fr)) max-content;
  margin-bottom: 16px;
}

@container (max-width: 66rem) {
  .filters {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@container (max-width: 40rem) {
  .filters {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .filters .filter-actions {
    grid-column: 1 / -1;
  }
}

@container (max-width: 27rem) {
  .filters .filter-field:has(.el-input) {
    grid-column: 1 / -1;
  }

  .filters .el-button--primary {
    flex: 1;
  }
}
</style>
