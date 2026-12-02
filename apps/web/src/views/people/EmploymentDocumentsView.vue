<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as casesApi from '@/api/cases'
import { useEmploymentDirectory } from '@/composables/useEmploymentDirectory'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import StatusTag from '@/components/StatusTag.vue'
import { toApiError } from '@/utils/apiError'
import { localDateString } from '@/utils/format'
import type { ApiError } from '@/utils/apiError'
import type { EmploymentDocument } from '@/api/types'
import { DOCUMENT_STATUS_META, metaOf } from '@/utils/status'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const {
  canReadDirectory,
  employments,
  loading: employeeLoading,
  unavailable: employeeLookupUnavailable,
  load: loadEmployments,
} = useEmploymentDirectory(tenantId)
const employmentId = ref('')
const employmentIdsText = ref('')
const attachmentEmploymentId = ref('')
const employmentLabels = computed(() => Object.fromEntries(
  employments.value.map((item) => [item.employmentId, item.label]),
))
const documents = ref<EmploymentDocument[]>([])
const expiring = ref<EmploymentDocument[]>([])
const loading = ref(false)
const localError = ref<ApiError | null>(null)
const submitting = ref(false)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    expiring.value = (await casesApi.listExpiringEmploymentDocuments(tenantId.value)).items
    const selectedEmploymentId = employmentId.value.trim() || employmentIdsText.value.trim()
    if (selectedEmploymentId) {
      employmentId.value = selectedEmploymentId
      documents.value = (await casesApi.listEmploymentDocuments(tenantId.value, selectedEmploymentId)).items
    } else {
      documents.value = []
    }
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

/** 归档材料表单 */
const editing = ref(false)
const form = ref({ fileObjectId: '', documentType: 'contract', documentNo: '', signedOn: '', validFrom: '', validTo: '' })

function startAttach(): void {
  const selectedEmploymentId = employmentId.value.trim() || employmentIdsText.value.trim()
  if (!selectedEmploymentId) {
    localError.value = toApiError(new Error('请先选择或输入用工关系'))
    return
  }
  employmentId.value = selectedEmploymentId
  attachmentEmploymentId.value = selectedEmploymentId
  const today = localDateString()
  form.value = { fileObjectId: '', documentType: 'contract', documentNo: '', signedOn: today, validFrom: today, validTo: '' }
  editing.value = true
}

async function save(): Promise<void> {
  if (submitting.value) return
  if (!form.value.fileObjectId.trim()) {
    localError.value = toApiError(new Error('文件对象 ID 为必填'))
    return
  }
  submitting.value = true
  try {
    await casesApi.attachEmploymentDocument(tenantId.value, {
      employmentId: attachmentEmploymentId.value,
      fileObjectId: form.value.fileObjectId.trim(),
      documentType: form.value.documentType,
      documentNo: form.value.documentNo || undefined,
      signedOn: form.value.signedOn || undefined,
      validFrom: form.value.validFrom || undefined,
      validTo: form.value.validTo || undefined,
    })
    ElMessage.success('材料已归档')
    employmentId.value = attachmentEmploymentId.value
    editing.value = false
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    submitting.value = false
  }
}

onMounted(() => {
  void load()
  if (canReadDirectory.value) void loadEmployments()
})
</script>

<template>
  <div class="employment-doc-view">
    <PageHeader title="员工材料" description="归档与查询员工合同、证明等材料；即将到期的材料会单独提示。" />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-card shadow="never" class="employment-doc-view__search">
      <el-select
        v-if="canReadDirectory && !employeeLookupUnavailable"
        v-model="employmentId"
        filterable
        clearable
        :loading="employeeLoading"
        :disabled="employeeLoading"
        placeholder="搜索姓名、工号或部门"
        class="employment-doc-view__employee"
      >
        <el-option v-for="item in employments" :key="item.employmentId" :label="item.label" :value="item.employmentId" />
      </el-select>
      <template v-else>
        <el-input v-model="employmentIdsText" placeholder="输入用工关系编号查询材料" class="employment-doc-view__employee" />
        <span v-if="employeeLookupUnavailable && canReadDirectory" class="employment-doc-view__hint">
          员工列表暂不可用，请输入用工关系编号。
        </span>
      </template>
      <el-button type="primary" @click="load">查询</el-button>
      <el-button @click="startAttach">归档材料</el-button>
    </el-card>

    <el-form v-if="editing" label-width="120px" class="employment-doc-view__form">
      <el-form-item label="归档员工">
        <span class="employment-doc-view__target">
          {{ employmentLabels[attachmentEmploymentId] ?? attachmentEmploymentId }}
        </span>
      </el-form-item>
      <el-form-item label="文件对象 ID">
        <el-input v-model="form.fileObjectId" placeholder="上传后返回的 fileObjectId" />
      </el-form-item>
      <el-form-item label="材料类型">
        <el-select v-model="form.documentType" style="width: 100%">
          <el-option label="劳动合同" value="contract" />
          <el-option label="保密协议" value="nda" />
          <el-option label="学历证明" value="education" />
          <el-option label="其他" value="other" />
        </el-select>
      </el-form-item>
      <el-form-item label="编号">
        <el-input v-model="form.documentNo" />
      </el-form-item>
      <el-form-item label="签署日期">
        <el-date-picker
          v-model="form.signedOn"
          type="date"
          format="YYYY-MM-DD"
          value-format="YYYY-MM-DD"
          placeholder="选择签署日期"
        />
      </el-form-item>
      <el-form-item label="有效期">
        <div class="employment-doc-view__date-range">
          <el-date-picker
            v-model="form.validFrom"
            type="date"
            format="YYYY-MM-DD"
            value-format="YYYY-MM-DD"
            placeholder="开始日期"
          />
          <el-date-picker
            v-model="form.validTo"
            type="date"
            format="YYYY-MM-DD"
            value-format="YYYY-MM-DD"
            placeholder="结束日期"
          />
        </div>
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :loading="submitting" @click="save">保存</el-button>
        <el-button @click="editing = false">取消</el-button>
      </el-form-item>
    </el-form>

    <el-skeleton v-if="loading" :rows="3" animated />
    <template v-else>
      <el-card v-if="expiring.length > 0" shadow="never" class="employment-doc-view__alert">
        <template #header><span>即将到期（{{ expiring.length }}）</span></template>
        <el-table :data="expiring" size="small">
          <el-table-column label="员工" min-width="220">
            <template #default="{ row }">{{ employmentLabels[row.employmentId] ?? row.employmentId }}</template>
          </el-table-column>
          <el-table-column prop="documentType" label="类型" width="140" />
          <el-table-column prop="validTo" label="到期日" />
        </el-table>
      </el-card>

      <el-card shadow="never">
        <template #header><span>员工材料</span></template>
        <EmptyState v-if="documents.length === 0" title="暂无材料" description="选择或输入用工关系查询，或归档新的材料。" />
        <el-table v-else :data="documents" size="small">
          <el-table-column prop="documentType" label="类型" width="140" />
          <el-table-column prop="documentNo" label="编号" width="180" />
          <el-table-column prop="signedOn" label="签署日期" width="140" />
          <el-table-column label="有效期" width="220">
            <template #default="{ row }">{{ row.validFrom || '-' }} ~ {{ row.validTo || '-' }}</template>
          </el-table-column>
          <el-table-column label="状态" width="120">
            <template #default="{ row }">
              <StatusTag :meta="metaOf(DOCUMENT_STATUS_META, row.status)" size="small" />
            </template>
          </el-table-column>
        </el-table>
      </el-card>
    </template>
  </div>
</template>

<style scoped>
.employment-doc-view__search {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}

.employment-doc-view__employee {
  width: 320px;
  max-width: 100%;
}

.employment-doc-view__hint {
  color: var(--ui-ink-soft);
  font-size: 12px;
}

.employment-doc-view__form {
  margin-bottom: 16px;
}

.employment-doc-view__date-range {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  width: min(100%, 420px);
  min-width: 0;
}

.employment-doc-view__date-range :deep(.el-date-editor) {
  width: 100%;
}

.employment-doc-view__target {
  min-height: 38px;
  display: inline-flex;
  align-items: center;
  color: var(--ui-ink);
  font-weight: 500;
}

@media (max-width: 600px) {
  .employment-doc-view__date-range {
    grid-template-columns: minmax(0, 1fr);
    width: 100%;
  }
}

.employment-doc-view__alert {
  margin-bottom: 16px;
}
</style>
