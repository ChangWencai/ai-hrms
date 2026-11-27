<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as casesApi from '@/api/cases'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import type { EmploymentDocument } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const employmentId = ref('')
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
    if (employmentId.value.trim()) {
      documents.value = (await casesApi.listEmploymentDocuments(tenantId.value, employmentId.value.trim())).items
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
  if (!employmentId.value.trim()) {
    localError.value = toApiError(new Error('请先输入用工关系 ID'))
    return
  }
  const today = new Date().toISOString().slice(0, 10)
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
      employmentId: employmentId.value.trim(),
      fileObjectId: form.value.fileObjectId.trim(),
      documentType: form.value.documentType,
      documentNo: form.value.documentNo || undefined,
      signedOn: form.value.signedOn || undefined,
      validFrom: form.value.validFrom || undefined,
      validTo: form.value.validTo || undefined,
    })
    ElMessage.success('材料已归档')
    editing.value = false
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    submitting.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="employment-doc-view">
    <PageHeader title="员工材料" description="归档与查询员工合同、证明等材料；即将到期的材料会单独提示。" />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-card shadow="never" class="employment-doc-view__search">
      <el-input v-model="employmentId" placeholder="输入用工关系 ID 查询该员工材料" style="max-width: 320px" />
      <el-button type="primary" @click="load">查询</el-button>
      <el-button @click="startAttach">归档材料</el-button>
    </el-card>

    <el-form v-if="editing" label-width="120px" class="employment-doc-view__form">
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
        <el-input v-model="form.signedOn" placeholder="YYYY-MM-DD" />
      </el-form-item>
      <el-form-item label="有效期">
        <el-input v-model="form.validFrom" placeholder="起 YYYY-MM-DD" style="width: 160px" />
        <el-input v-model="form.validTo" placeholder="止 YYYY-MM-DD" style="width: 160px; margin-left: 8px" />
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
          <el-table-column prop="employmentId" label="用工关系" width="180" />
          <el-table-column prop="documentType" label="类型" width="140" />
          <el-table-column prop="validTo" label="到期日" />
        </el-table>
      </el-card>

      <el-card shadow="never">
        <template #header><span>员工材料</span></template>
        <EmptyState v-if="documents.length === 0" title="暂无材料" description="输入用工关系 ID 查询，或归档新的材料。" />
        <el-table v-else :data="documents" size="small">
          <el-table-column prop="documentType" label="类型" width="140" />
          <el-table-column prop="documentNo" label="编号" width="180" />
          <el-table-column prop="signedOn" label="签署日期" width="140" />
          <el-table-column label="有效期" width="220">
            <template #default="{ row }">{{ row.validFrom || '-' }} ~ {{ row.validTo || '-' }}</template>
          </el-table-column>
          <el-table-column prop="status" label="状态" />
        </el-table>
      </el-card>
    </template>
  </div>
</template>

<style scoped>
.employment-doc-view__search {
  display: flex;
  gap: 8px;
  margin-bottom: 16px;
}

.employment-doc-view__form {
  margin-bottom: 16px;
}

.employment-doc-view__alert {
  margin-bottom: 16px;
}
</style>
