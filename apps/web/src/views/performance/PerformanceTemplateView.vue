<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as performanceApi from '@/api/performance'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import StatusTag from '@/components/StatusTag.vue'
import { toApiError } from '@/utils/apiError'
import { metaOf, PERFORMANCE_STATUS_META } from '@/utils/status'
import type { ApiError } from '@/utils/apiError'
import type { PerformanceTemplate } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const templates = ref<PerformanceTemplate[]>([])
const loading = ref(false)
const localError = ref<ApiError | null>(null)
const submitting = ref(false)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await performanceApi.listPerformanceTemplates(tenantId.value)
    templates.value = result.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

/** 新建模板表单:默认两个评分项(业绩与价值观) */
const editing = ref(false)
const form = ref({ code: '', name: '', goalWeight: '70', valueWeight: '30' })

function startCreate(): void {
  form.value = { code: 'tpl' + String(Date.now()).slice(-6), name: '', goalWeight: '70', valueWeight: '30' }
  editing.value = true
}

async function save(): Promise<void> {
  if (submitting.value) return
  if (!form.value.name.trim()) {
    localError.value = toApiError(new Error('模板名称为必填'))
    return
  }
  submitting.value = true
  const goalWeight = Number(form.value.goalWeight)
  const valueWeight = Number(form.value.valueWeight)
  if (!Number.isFinite(goalWeight) || !Number.isFinite(valueWeight) || goalWeight + valueWeight !== 100) {
    localError.value = toApiError(new Error('两项权重之和必须为 100'))
    return
  }
  try {
    await performanceApi.createPerformanceTemplate(tenantId.value, {
      code: form.value.code,
      name: form.value.name.trim(),
      sections: [
        { code: 'goals', title: '业绩目标', sectionType: 'goals', weight: goalWeight },
        { code: 'values', title: '价值观', sectionType: 'values', weight: valueWeight },
      ],
    })
    ElMessage.success('绩效模板已创建')
    editing.value = false
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    submitting.value = false
  }
}

/** 评分项摘要 */
function sectionSummary(template: PerformanceTemplate): string {
  return (template.sections ?? [])
    .map((item) => (item.weight === undefined ? item.title : item.title + ' ' + item.weight + '%'))
    .join('；')
}

onMounted(load)
</script>

<template>
  <div class="performance-template-view">
    <PageHeader title="绩效模板" description="维护考核模板与评分项权重；创建绩效评估时需要选择已启用的模板。">
      <template #actions>
        <el-button size="small" @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="3" animated />

    <el-card v-else shadow="never">
      <template #header>
        <div class="performance-template-view__header">
          <span>模板列表</span>
          <el-button size="small" type="primary" @click="startCreate">新建模板</el-button>
        </div>
      </template>

      <el-form v-if="editing" label-width="110px" class="performance-template-view__form">
        <el-form-item label="模板名称">
          <el-input v-model="form.name" placeholder="如：研发团队季度考核" />
        </el-form-item>
        <el-form-item label="业绩权重">
          <el-input v-model="form.goalWeight" style="width: 100px" />
          <span class="performance-template-view__hint">%</span>
        </el-form-item>
        <el-form-item label="价值观权重">
          <el-input v-model="form.valueWeight" style="width: 100px" />
          <span class="performance-template-view__hint">%（两项之和须为 100）</span>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="submitting" @click="save">保存</el-button>
          <el-button @click="editing = false">取消</el-button>
        </el-form-item>
      </el-form>

      <EmptyState v-if="templates.length === 0" title="暂无绩效模板" description="没有模板时无法创建绩效评估。" />
      <el-table v-else :data="templates" size="small">
        <el-table-column prop="code" label="编码" width="160" />
        <el-table-column prop="name" label="名称" />
        <el-table-column prop="versionNo" label="版本" width="90" />
        <el-table-column label="状态" width="120">
          <template #default="{ row }"><StatusTag :meta="metaOf(PERFORMANCE_STATUS_META, row.status)" size="small" /></template>
        </el-table-column>
        <el-table-column label="评分项">
          <template #default="{ row }">
            {{ sectionSummary(row) }}
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<style scoped>
.performance-template-view__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.performance-template-view__form {
  margin-bottom: 16px;
}

.performance-template-view__hint {
  margin-left: 6px;
  color: var(--el-text-color-secondary);
}
</style>
