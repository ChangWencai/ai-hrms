<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as payrollApi from '@/api/payroll'
import { useEmploymentDirectory } from '@/composables/useEmploymentDirectory'
import { localDateString } from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import StatusTag from '@/components/StatusTag.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import type { RegionalContributionRule } from '@/api/types'
import { metaOf, PAYROLL_STATUS_META } from '@/utils/status'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const {
  canReadDirectory: canReadEmployeeDirectory,
  employments,
  loading: employeeLoading,
  unavailable: employeeLookupUnavailable,
  load: loadEmployments,
} = useEmploymentDirectory(tenantId)
const activeTab = ref('rules')

const rules = ref<RegionalContributionRule[]>([])
const loading = ref(false)
const localError = ref<ApiError | null>(null)
const submitting = ref(false)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await payrollApi.listRegionalContributionRules(tenantId.value)
    rules.value = result.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

/** 新建地区规则的编辑状态 */
const editingRule = ref(false)
const ruleForm = ref({
  regionCode: '310000',
  ruleCode: 'social_insurance',
  baseMin: '7000',
  baseMax: '36000',
  pensionEmployee: '8',
  pensionEmployer: '16',
  medicalEmployee: '2',
  medicalEmployer: '9.5',
  unemploymentEmployee: '0.5',
  unemploymentEmployer: '0.5',
  housingEmployee: '7',
  housingEmployer: '7',
  effectiveFrom: '',
})

function startRule(): void {
  ruleForm.value.effectiveFrom = localDateString()
  editingRule.value = true
}

async function saveRule(): Promise<void> {
  if (submitting.value) return
  submitting.value = true
  try {
    await payrollApi.createRegionalContributionRule(tenantId.value, {
      regionCode: ruleForm.value.regionCode,
      ruleCode: ruleForm.value.ruleCode,
      effectiveFrom: ruleForm.value.effectiveFrom,
      parameters: {
        baseMin: ruleForm.value.baseMin,
        baseMax: ruleForm.value.baseMax,
        pension: {
          employeeRate: ruleForm.value.pensionEmployee,
          employerRate: ruleForm.value.pensionEmployer,
        },
        medical: {
          employeeRate: ruleForm.value.medicalEmployee,
          employerRate: ruleForm.value.medicalEmployer,
        },
        unemployment: {
          employeeRate: ruleForm.value.unemploymentEmployee,
          employerRate: ruleForm.value.unemploymentEmployer,
        },
        housingFund: {
          employeeRate: ruleForm.value.housingEmployee,
          employerRate: ruleForm.value.housingEmployer,
        },
      },
    })
    ElMessage.success('地区社保规则已保存')
    editingRule.value = false
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  }
}

/** 员工社保档案 */
const editingProfile = ref(false)
const profileForm = ref({
  employmentId: '',
  regionCode: '310000',
  baseAmount: '',
  housingFundBase: '',
  validFrom: '',
})

function startProfile(): void {
  profileForm.value = {
    employmentId: '',
    regionCode: ruleForm.value.regionCode,
    baseAmount: '',
    housingFundBase: '',
    validFrom: localDateString(),
  }
  editingProfile.value = true
  if (canReadEmployeeDirectory.value) {
    void loadEmployments()
  }
}

async function saveProfile(): Promise<void> {
  if (submitting.value) return
  if (!profileForm.value.employmentId || !profileForm.value.baseAmount) {
    localError.value = toApiError(new Error('用工关系与缴费基数均为必填'))
    return
  }
  submitting.value = true
  try {
    await payrollApi.setStatutoryProfile(tenantId.value, {
      employmentId: profileForm.value.employmentId,
      regionCode: profileForm.value.regionCode,
      baseAmount: profileForm.value.baseAmount,
      housingFundBase: profileForm.value.housingFundBase || profileForm.value.baseAmount,
      validFrom: profileForm.value.validFrom,
    })
    ElMessage.success('社保档案已保存')
    editingProfile.value = false
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    submitting.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="statutory-view">
    <PageHeader title="社保公积金" description="维护地区缴费规则与员工社保档案；工资核算按生效规则计算五险一金。" />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <el-tabs v-else v-model="activeTab">
      <el-tab-pane label="地区规则" name="rules">
        <el-card shadow="never">
          <template #header>
            <div class="statutory-view__header">
              <span>地区缴费规则</span>
              <el-button size="small" type="primary" @click="startRule">新增规则</el-button>
            </div>
          </template>

          <el-form v-if="editingRule" label-width="130px" class="statutory-view__form">
            <el-form-item label="地区代码">
              <el-input v-model="ruleForm.regionCode" placeholder="如 310000" />
            </el-form-item>
            <el-form-item label="基数下限 / 上限">
              <div class="statutory-view__paired-fields">
                <el-input v-model="ruleForm.baseMin" placeholder="下限" aria-label="缴费基数下限" />
                <el-input v-model="ruleForm.baseMax" placeholder="上限" aria-label="缴费基数上限" />
              </div>
            </el-form-item>
            <el-form-item label="养老 个人/单位">
              <div class="statutory-view__paired-fields">
                <el-input v-model="ruleForm.pensionEmployee" placeholder="个人 %" aria-label="养老个人缴费比例" />
                <el-input v-model="ruleForm.pensionEmployer" placeholder="单位 %" aria-label="养老单位缴费比例" />
              </div>
            </el-form-item>
            <el-form-item label="医疗 个人/单位">
              <div class="statutory-view__paired-fields">
                <el-input v-model="ruleForm.medicalEmployee" placeholder="个人 %" aria-label="医疗个人缴费比例" />
                <el-input v-model="ruleForm.medicalEmployer" placeholder="单位 %" aria-label="医疗单位缴费比例" />
              </div>
            </el-form-item>
            <el-form-item label="失业 个人/单位">
              <div class="statutory-view__paired-fields">
                <el-input v-model="ruleForm.unemploymentEmployee" placeholder="个人 %" aria-label="失业个人缴费比例" />
                <el-input v-model="ruleForm.unemploymentEmployer" placeholder="单位 %" aria-label="失业单位缴费比例" />
              </div>
            </el-form-item>
            <el-form-item label="公积金 个人/单位">
              <div class="statutory-view__paired-fields">
                <el-input v-model="ruleForm.housingEmployee" placeholder="个人 %" aria-label="公积金个人缴费比例" />
                <el-input v-model="ruleForm.housingEmployer" placeholder="单位 %" aria-label="公积金单位缴费比例" />
              </div>
            </el-form-item>
            <el-form-item label="生效日期">
              <el-date-picker
                v-model="ruleForm.effectiveFrom"
                type="date"
                format="YYYY-MM-DD"
                value-format="YYYY-MM-DD"
                placeholder="选择生效日期"
                style="width: 100%"
              />
            </el-form-item>
            <el-form-item class="form-actions">
              <el-button type="primary" :loading="submitting" @click="saveRule">保存</el-button>
              <el-button @click="editingRule = false">取消</el-button>
            </el-form-item>
          </el-form>

          <EmptyState v-if="rules.length === 0" title="暂无地区规则" description="没有地区规则时无法计算五险一金。" />
          <el-table v-else :data="rules" size="small">
            <el-table-column prop="regionCode" label="地区" width="120" />
            <el-table-column prop="ruleCode" label="规则" width="180" />
            <el-table-column prop="versionNo" label="版本" width="90" />
            <el-table-column label="基数范围" width="200">
              <template #default="{ row }">{{ row.parameters.baseMin }} – {{ row.parameters.baseMax }}</template>
            </el-table-column>
            <el-table-column prop="effectiveFrom" label="生效日期" width="140" />
            <el-table-column label="状态">
              <template #default="{ row }">
                <StatusTag :meta="metaOf(PAYROLL_STATUS_META, row.status)" size="small" />
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="员工社保档案" name="profiles">
        <el-card shadow="never">
          <template #header>
            <div class="statutory-view__header">
              <span>员工社保档案</span>
              <el-button size="small" type="primary" @click="startProfile">新增档案</el-button>
            </div>
          </template>

          <el-form v-if="editingProfile" label-width="110px" class="statutory-view__form">
            <el-form-item label="员工">
              <el-select
                v-if="canReadEmployeeDirectory && !employeeLookupUnavailable"
                v-model="profileForm.employmentId"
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
              <el-input v-else v-model="profileForm.employmentId" placeholder="输入用工关系编号" />
              <p v-if="employeeLookupUnavailable && canReadEmployeeDirectory" class="statutory-view__hint">
                员工列表暂不可用，请输入用工关系编号。
              </p>
            </el-form-item>
            <el-form-item label="地区代码">
              <el-input v-model="profileForm.regionCode" />
            </el-form-item>
            <el-form-item label="缴费基数">
              <el-input v-model="profileForm.baseAmount" placeholder="如 15000.00" />
            </el-form-item>
            <el-form-item label="公积金基数">
              <el-input v-model="profileForm.housingFundBase" placeholder="留空则同缴费基数" />
            </el-form-item>
            <el-form-item label="生效日期">
              <el-date-picker
                v-model="profileForm.validFrom"
                type="date"
                format="YYYY-MM-DD"
                value-format="YYYY-MM-DD"
                placeholder="选择生效日期"
                style="width: 100%"
              />
            </el-form-item>
            <el-form-item class="form-actions">
              <el-button type="primary" :loading="submitting" @click="saveProfile">保存</el-button>
              <el-button @click="editingProfile = false">取消</el-button>
            </el-form-item>
          </el-form>

          <EmptyState title="档案按员工设置" description="员工没有社保档案时，工资核算不计算五险一金。" />
        </el-card>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<style scoped>
.statutory-view__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.statutory-view__form {
  margin-bottom: 16px;
}

.statutory-view__paired-fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  width: min(100%, 320px);
  min-width: 0;
}

.statutory-view__hint {
  margin: 6px 0 0;
  color: var(--ui-ink-soft);
  font-size: 12px;
}

@media (max-width: 600px) {
  .statutory-view__form :deep(.el-form-item) {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    margin-bottom: 16px;
  }

  .statutory-view__form :deep(.el-form-item__label) {
    width: auto !important;
    height: auto;
    margin: 0 0 5px;
    padding: 0;
    line-height: 1.5;
    text-align: left;
  }

  .statutory-view__form :deep(.el-form-item__content) {
    min-width: 0;
    margin-left: 0 !important;
  }

  .statutory-view__paired-fields {
    width: 100%;
  }

  .statutory-view__form :deep(.form-actions .el-form-item__content),
  .statutory-view__form :deep(.form-actions .el-button) {
    width: 100%;
    min-height: 44px;
  }
}
</style>
