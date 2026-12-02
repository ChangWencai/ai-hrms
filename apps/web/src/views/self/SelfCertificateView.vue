<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import * as certificateApi from '@/api/certificates'
import { useSessionStore } from '@/stores/session'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'

const session = useSessionStore()
const tenantId = computed(() => session.tenantId ?? '')
const loading = ref(false)
const submitting = ref(false)
const localError = ref<ApiError | null>(null)
const items = ref<certificateApi.CertificateRequestRecord[]>([])
const form = ref({ certificateType: 'employment_proof', purpose: '' })

const statusLabels: Record<string, string> = {
  submitted: '待开具',
  issued: '已开具',
  rejected: '已驳回',
}

const typeLabels: Record<string, string> = {
  employment_proof: '在职证明',
  salary_proof: '收入证明',
  resignation_proof: '离职证明',
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const response = await certificateApi.listCertificateRequests(tenantId.value)
    items.value = response.items ?? []
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function submit(): Promise<void> {
  if (!tenantId.value) return
  if (!form.value.certificateType) {
    ElMessage.warning('请选择证明类型')
    return
  }
  submitting.value = true
  try {
    await certificateApi.requestCertificate(tenantId.value, {
      certificateType: form.value.certificateType,
      purpose: form.value.purpose || undefined,
    })
    ElMessage.success('证明申请已提交')
    form.value.purpose = ''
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
  <section class="page">
    <PageHeader title="证明申请" description="申请在职、收入等证明，由人事开具后在此查看。" />
    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-card shadow="never" class="block">
      <template #header>提交申请</template>
      <el-form class="certificate-form" label-position="top">
        <el-form-item label="证明类型">
          <el-select v-model="form.certificateType" placeholder="请选择">
            <el-option label="在职证明" value="employment_proof" />
            <el-option label="收入证明" value="salary_proof" />
            <el-option label="离职证明" value="resignation_proof" />
          </el-select>
        </el-form-item>
        <el-form-item label="用途说明">
          <el-input v-model="form.purpose" maxlength="200" show-word-limit placeholder="例如：签证办理" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="submitting" @click="submit">提交申请</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never" class="block">
      <template #header>我的申请</template>
      <el-table v-loading="loading" :data="items" empty-text="暂无证明申请">
        <el-table-column label="类型" min-width="120">
          <template #default="{ row }">{{ typeLabels[row.certificateType] ?? row.certificateType }}</template>
        </el-table-column>
        <el-table-column label="用途" prop="purpose" min-width="140" />
        <el-table-column label="状态" min-width="100">
          <template #default="{ row }">{{ statusLabels[row.status] ?? row.status }}</template>
        </el-table-column>
        <el-table-column label="证明编号" prop="issuedNo" min-width="150" />
        <el-table-column label="有效期" min-width="180">
          <template #default="{ row }">
            <span v-if="row.validFrom">{{ row.validFrom }} 至 {{ row.validTo ?? '长期' }}</span>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column label="驳回原因" prop="rejectedReason" min-width="160" />
      </el-table>
      <EmptyState v-if="!loading && items.length === 0" description="还没有提交过证明申请" />
    </el-card>
  </section>
</template>

<style scoped>
.page { display: flex; flex-direction: column; gap: 16px; }
.block { width: 100%; }

.certificate-form {
  max-width: 560px;
}

.certificate-form :deep(.el-select),
.certificate-form :deep(.el-input) {
  width: 100%;
}

@media (max-width: 600px) {
  .certificate-form :deep(.el-form-item) {
    margin-bottom: 16px;
  }

  .certificate-form :deep(.el-button) {
    width: 100%;
  }
}
</style>
