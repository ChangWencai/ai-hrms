<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as certificateApi from '@/api/certificates'
import { useSessionStore } from '@/stores/session'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'

/**
 * 人事侧证明开具:员工在自助端提交申请后,由具备 employee.document.write
 * 的成员在此开具或驳回。开具与驳回都只允许处理 submitted 状态的申请。
 */
const session = useSessionStore()
const tenantId = computed(() => session.tenantId ?? '')
const loading = ref(false)
const saving = ref(false)
const localError = ref<ApiError | null>(null)
const items = ref<certificateApi.CertificateRequestRecord[]>([])
const statusFilter = ref<certificateApi.CertificateStatus | ''>('submitted')
const issueDialog = ref(false)
const activeRequest = ref<certificateApi.CertificateRequestRecord | null>(null)
const issueForm = ref({ validFrom: '', validTo: '' })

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
    const response = await certificateApi.listCertificateRequests(
      tenantId.value,
      statusFilter.value === '' ? undefined : statusFilter.value,
    )
    items.value = response.items ?? []
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

function openIssue(item: certificateApi.CertificateRequestRecord): void {
  activeRequest.value = item
  issueForm.value = { validFrom: '', validTo: '' }
  issueDialog.value = true
}

async function issue(): Promise<void> {
  if (!activeRequest.value) return
  saving.value = true
  try {
    await certificateApi.issueCertificate(tenantId.value, activeRequest.value.requestId, {
      validFrom: issueForm.value.validFrom || undefined,
      validTo: issueForm.value.validTo || undefined,
    })
    issueDialog.value = false
    ElMessage.success('证明已开具')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

async function reject(item: certificateApi.CertificateRequestRecord): Promise<void> {
  try {
    const result = await ElMessageBox.prompt('请填写驳回原因，员工会在自助端看到该说明。', '驳回证明申请', {
      confirmButtonText: '驳回',
      cancelButtonText: '取消',
      inputPlaceholder: '例如：用途说明不完整',
      inputValidator: (value: string) => (value?.trim() ? true : '驳回原因不能为空'),
    })
    await certificateApi.rejectCertificate(tenantId.value, item.requestId, result.value.trim())
    ElMessage.success('已驳回')
    await load()
  } catch (error) {
    // 用户取消时 ElMessageBox 会 reject 字符串 'cancel'，不视为错误。
    if (error === 'cancel' || error === 'close') return
    ElMessage.error(toApiError(error).detail)
  }
}

onMounted(load)
</script>

<template>
  <section class="page">
    <PageHeader title="证明开具" description="为员工开具在职、收入、离职等证明，或驳回不符合条件的申请。">
      <template #actions>
        <el-select v-model="statusFilter" size="small" placeholder="全部状态" clearable @change="load">
          <el-option label="待开具" value="submitted" />
          <el-option label="已开具" value="issued" />
          <el-option label="已驳回" value="rejected" />
        </el-select>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />

    <el-card shadow="never" class="block">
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
        <el-table-column label="操作" width="150">
          <template #default="{ row }">
            <template v-if="row.status === 'submitted'">
              <el-button link type="primary" @click="openIssue(row)">开具</el-button>
              <el-button link type="danger" @click="reject(row)">驳回</el-button>
            </template>
            <span v-else class="hint">已处理</span>
          </template>
        </el-table-column>
      </el-table>
      <EmptyState v-if="!loading && items.length === 0" description="当前筛选条件下没有证明申请" />
    </el-card>

    <el-dialog v-model="issueDialog" title="开具证明" width="480px">
      <el-form label-width="96px">
        <el-form-item label="生效日期">
          <el-date-picker v-model="issueForm.validFrom" type="date" value-format="YYYY-MM-DD" placeholder="选填" />
        </el-form-item>
        <el-form-item label="失效日期">
          <el-date-picker v-model="issueForm.validTo" type="date" value-format="YYYY-MM-DD" placeholder="选填，留空表示长期" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="issueDialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="issue">确认开具</el-button>
      </template>
    </el-dialog>
  </section>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.block {
  width: 100%;
}
.hint {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
</style>
