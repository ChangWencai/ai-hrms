<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as payrollApi from '@/api/payroll'
import { useEmploymentDirectory } from '@/composables/useEmploymentDirectory'
import { localDateString } from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import StatusTag from '@/components/StatusTag.vue'
import { toApiError } from '@/utils/apiError'
import { metaOf, PAYROLL_STATUS_META } from '@/utils/status'
import type { ApiError } from '@/utils/apiError'
import type { CompensationRecord, PayStructure } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const {
  canReadDirectory: canReadEmployeeDirectory,
  employments,
  loading: employeeLoading,
  unavailable: employeeLookupUnavailable,
  load: loadEmployments,
} = useEmploymentDirectory(tenantId)
const activeTab = ref('structures')

const structures = ref<PayStructure[]>([])
const records = ref<CompensationRecord[]>([])
const employmentLabels = computed(() => Object.fromEntries(
  employments.value.map((item) => [item.employmentId, item.label]),
))
const loading = ref(false)
const localError = ref<ApiError | null>(null)
const submitting = ref(false)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const [structureResult, recordResult] = await Promise.all([
      payrollApi.listPayStructures(tenantId.value),
      payrollApi.listCompensationRecords(tenantId.value),
    ])
    structures.value = structureResult.items
    records.value = recordResult.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function addStructure(): Promise<void> {
  const { value } = await ElMessageBox.prompt('请输入薪资结构名称', '新建薪资结构', { inputPlaceholder: '如：标准月薪结构' })
  const name = String(value ?? '').trim()
  if (!name) return
  const code = 'ps' + String(Date.now()).slice(-6)
  const today = localDateString()
  try {
    await payrollApi.createPayStructure(tenantId.value, { code, name, effectiveFrom: today })
    ElMessage.success('已创建草稿结构，请启用后使用')
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  }
}

async function activate(structure: PayStructure): Promise<void> {
  try {
    await payrollApi.activatePayStructure(tenantId.value, structure.structureId)
    ElMessage.success('已启用')
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  }
}

/** 薪酬档案：从表单读取用工关系、结构与基本工资 */
const editing = ref(false)
const form = ref({ employmentId: '', structureId: '', baseAmount: '', validFrom: '' })

async function startRecord(): Promise<void> {
  form.value = {
    employmentId: '',
    structureId: structures.value.find((item) => item.status === 'active')?.structureId ?? '',
    baseAmount: '',
    validFrom: localDateString(),
  }
  editing.value = true
  if (canReadEmployeeDirectory.value) {
    await loadEmployments()
  }
}

async function saveRecord(): Promise<void> {
  if (submitting.value) return
  if (!form.value.employmentId || !form.value.structureId || !form.value.baseAmount || !form.value.validFrom) {
    localError.value = toApiError(new Error('员工、薪资结构、基本工资与生效日期均为必填'))
    return
  }
  submitting.value = true
  try {
    await payrollApi.createCompensationRecord(tenantId.value, {
      employmentId: form.value.employmentId,
      structureId: form.value.structureId,
      components: [
        { code: 'base', name: '基本工资', type: 'earning', amount: form.value.baseAmount },
      ],
      currency: 'CNY',
      validFrom: form.value.validFrom,
      changeReason: '初始化薪酬档案',
    })
    ElMessage.success('薪酬档案已保存')
    editing.value = false
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    submitting.value = false
  }
}

/** 薪酬构成摘要 */
function componentSummary(record: CompensationRecord): string {
  return (record.components ?? []).map((item) => item.name + ' ' + item.amount).join('；')
}

onMounted(load)
</script>

<template>
  <div class="payroll-config-view">
    <PageHeader title="薪酬配置" description="维护薪资结构与员工薪酬档案；工资核算以启用结构与有效档案为准。">
      <template #actions>
        <el-button size="small" @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <el-tabs v-else v-model="activeTab">
      <el-tab-pane label="薪资结构" name="structures">
        <el-card shadow="never">
          <template #header>
            <div class="payroll-config-view__header">
              <span>薪资结构</span>
              <el-button size="small" type="primary" @click="addStructure">新建</el-button>
            </div>
          </template>
          <EmptyState v-if="structures.length === 0" title="暂无薪资结构" description="工资核算需要一个已启用的薪资结构。" />
          <el-table v-else :data="structures" size="small">
            <el-table-column prop="code" label="编码" width="160" />
            <el-table-column prop="name" label="名称" />
            <el-table-column prop="versionNo" label="版本" width="90" />
            <el-table-column label="状态" width="120">
              <template #default="{ row }">
                <StatusTag :meta="metaOf(PAYROLL_STATUS_META, row.status)" size="small" />
              </template>
            </el-table-column>
            <el-table-column label="操作" width="120">
              <template #default="{ row }">
                <el-button v-if="row.status !== 'active'" text type="primary" size="small" @click="activate(row)">启用</el-button>
                <span v-else class="payroll-config-view__active">已启用</span>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="薪酬档案" name="records">
        <el-card shadow="never">
          <template #header>
            <div class="payroll-config-view__header">
              <span>薪酬档案</span>
              <el-button size="small" type="primary" @click="startRecord">新增</el-button>
            </div>
          </template>

          <el-form v-if="editing" label-width="110px" class="payroll-config-view__form">
            <el-form-item label="员工" required>
              <el-select
                v-if="canReadEmployeeDirectory && !employeeLookupUnavailable"
                v-model="form.employmentId"
                filterable
                :loading="employeeLoading"
                :disabled="employeeLoading"
                placeholder="搜索姓名、工号或部门"
                style="width: 100%"
              >
                <el-option
                  v-for="item in employments"
                  :key="item.employmentId"
                  :label="item.label"
                  :value="item.employmentId"
                />
              </el-select>
              <el-input v-else v-model="form.employmentId" placeholder="输入用工关系编号" />
              <p v-if="employeeLookupUnavailable && canReadEmployeeDirectory" class="payroll-config-view__hint">
                员工列表暂不可用，请输入用工关系编号。
              </p>
            </el-form-item>
            <el-form-item label="薪资结构" required>
              <el-select v-model="form.structureId" placeholder="选择已启用的结构" style="width: 100%">
                <el-option v-for="item in structures" :key="item.structureId" :label="item.name" :value="item.structureId" />
              </el-select>
            </el-form-item>
            <el-form-item label="基本工资" required>
              <el-input v-model="form.baseAmount" placeholder="如 15000.00" />
            </el-form-item>
            <el-form-item label="生效日期" required>
              <el-date-picker
                v-model="form.validFrom"
                type="date"
                format="YYYY-MM-DD"
                value-format="YYYY-MM-DD"
                placeholder="选择生效日期"
                style="width: 100%"
              />
            </el-form-item>
            <el-form-item class="form-actions">
              <el-button
                type="primary"
                :loading="submitting"
                :disabled="!form.employmentId || !form.structureId || !form.baseAmount || !form.validFrom"
                @click="saveRecord"
              >
                保存
              </el-button>
              <el-button @click="editing = false">取消</el-button>
            </el-form-item>
          </el-form>

          <EmptyState v-if="!editing && records.length === 0" title="暂无薪酬档案" description="员工没有有效薪酬档案时无法参与工资核算。" />
          <el-table v-else :data="records" size="small">
            <el-table-column label="员工" min-width="220">
              <template #default="{ row }">{{ employmentLabels[row.employmentId] ?? row.employmentId }}</template>
            </el-table-column>
            <el-table-column prop="currency" label="币种" width="90" />
            <el-table-column prop="validFrom" label="生效日期" width="140" />
            <el-table-column label="状态" width="120">
              <template #default="{ row }">
                <StatusTag :meta="metaOf(PAYROLL_STATUS_META, row.status)" size="small" />
              </template>
            </el-table-column>
            <el-table-column label="构成">
              <template #default="{ row }">
                {{ componentSummary(row) }}
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<style scoped>
.payroll-config-view__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.payroll-config-view__form {
  margin-bottom: 16px;
}

.payroll-config-view__active {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

.payroll-config-view__hint {
  margin: 6px 0 0;
  color: var(--ui-ink-soft);
  font-size: 12px;
}

@media (max-width: 600px) {
  .payroll-config-view__form :deep(.el-form-item) {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    margin-bottom: 16px;
  }

  .payroll-config-view__form :deep(.el-form-item__label) {
    width: auto !important;
    height: auto;
    margin: 0 0 5px;
    padding: 0;
    line-height: 1.5;
    text-align: left;
    justify-content: flex-start;
  }

  .payroll-config-view__form :deep(.el-form-item__content) {
    margin-left: 0 !important;
  }

  .payroll-config-view__form :deep(.form-actions .el-form-item__content),
  .payroll-config-view__form :deep(.form-actions .el-button) {
    width: 100%;
    min-height: 44px;
  }
}
</style>
