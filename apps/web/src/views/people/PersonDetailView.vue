<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as employeeApi from '@/api/employees'
import * as orgApi from '@/api/org'
import { useSessionStore } from '@/stores/session'
import { toApiError, versionConflictMessage } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate, localDateString } from '@/utils/format'
import { EMPLOYMENT_STATUS_META } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import SensitiveValue from '@/components/SensitiveValue.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { EmployeeProfile } from '@/api/types'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()

const profile = ref<EmployeeProfile | null>(null)
const loading = ref(false)
const error = ref<ApiError | null>(null)
const selectedEmploymentId = ref<string>(
  typeof route.query.employmentId === 'string' ? route.query.employmentId : '',
)
const editVisible = ref(false)
const saving = ref(false)
const conflictVisible = ref(false)
const conflictMessage = ref('')
const editForm = reactive({ displayName: '', phone: '', email: '', emergencyContact: '' })

// 任职变动:调岗/调部门/晋升/汇报关系变更。变更不覆盖历史,旧任职自动关闭。
const changeVisible = ref(false)
const changeSaving = ref(false)
const changeForm = reactive({
  departmentId: '',
  positionId: '',
  jobLevelId: '',
  effectiveFrom: '',
  changeReasonCode: 'transfer',
  reason: '',
})
const departments = ref<{ id: string; name: string }[]>([])
const positions = ref<{ id: string; name: string }[]>([])

async function openChangeDialog(): Promise<void> {
  changeForm.departmentId = ''
  changeForm.positionId = ''
  changeForm.jobLevelId = ''
  changeForm.changeReasonCode = 'transfer'
  changeForm.reason = ''
  const tomorrow = new Date()
  tomorrow.setDate(tomorrow.getDate() + 1)
  changeForm.effectiveFrom = localDateString(tomorrow)
  changeVisible.value = true
  try {
    const [deptResult, posResult] = await Promise.all([
      orgApi.getDepartments(tenantId.value),
      orgApi.getPositions(tenantId.value),
    ])
    departments.value = deptResult.items.map((item) => ({ id: item.departmentId, name: item.name }))
    positions.value = posResult.items.map((item) => ({ id: item.positionId, name: item.name }))
  } catch {
    // 选项加载失败不阻塞弹窗,用户仍可只改职级或汇报关系。
    departments.value = []
    positions.value = []
  }
}

async function submitChange(): Promise<void> {
  if (!selectedEmploymentId.value) {
    ElMessage.error('请先选择要办理异动的用工关系')
    return
  }
  if (changeSaving.value) return
  changeSaving.value = true
  try {
    const result = await employeeApi.changeAssignment(tenantId.value, selectedEmploymentId.value, {
      departmentId: changeForm.departmentId || undefined,
      positionId: changeForm.positionId || undefined,
      jobLevelId: changeForm.jobLevelId || undefined,
      effectiveFrom: changeForm.effectiveFrom || undefined,
      changeReasonCode: changeForm.changeReasonCode,
      reason: changeForm.reason || undefined,
    })
    ElMessage.success('异动已生效,原任职关闭于 ' + (result.previousClosedOn ?? '生效日前一天'))
    changeVisible.value = false
    await load()
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  } finally {
    changeSaving.value = false
  }
}

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})
const employeeId = computed(() => {
  const value = route.params.employeeId
  return typeof value === 'string' ? value : ''
})
const canWrite = computed(() => session.can('employee.profile.write'))
const multiEmployment = computed(() => (profile.value?.employments.length ?? 0) > 1)

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    profile.value = await employeeApi.getEmployee(
      tenantId.value,
      employeeId.value,
      selectedEmploymentId.value || undefined,
    )
    if (!selectedEmploymentId.value && profile.value.employments.length === 1) {
      selectedEmploymentId.value = profile.value.employments[0].employmentId
      profile.value = await employeeApi.getEmployee(tenantId.value, employeeId.value, selectedEmploymentId.value)
    }
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

async function changeEmployment(employmentId: string): Promise<void> {
  selectedEmploymentId.value = employmentId
  await router.replace({ query: { employmentId } })
  await load()
}

function openEdit(): void {
  if (!profile.value) return
  Object.assign(editForm, {
    displayName: profile.value.displayName,
    phone: '',
    email: '',
    emergencyContact: '',
  })
  editVisible.value = true
}

async function save(): Promise<void> {
  if (!profile.value) return
  saving.value = true
  try {
    const contact: { phone?: string; email?: string; emergencyContact?: string } = {}
    // 只提交可写且有变化的字段；掩码只读，不回写
    if (editForm.phone) contact.phone = editForm.phone
    if (editForm.email) contact.email = editForm.email
    if (editForm.emergencyContact) contact.emergencyContact = editForm.emergencyContact
    profile.value = await employeeApi.updateEmployee(
      tenantId.value,
      employeeId.value,
      { displayName: editForm.displayName, ...(Object.keys(contact).length > 0 ? { contact } : {}) },
      profile.value.version,
      selectedEmploymentId.value || undefined,
    )
    editVisible.value = false
    ElMessage.success('档案已保存')
  } catch (caught) {
    const apiError = toApiError(caught)
    if (apiError.isVersionConflict) {
      conflictMessage.value = versionConflictMessage(apiError)
      conflictVisible.value = true
    } else {
      ElMessage.error(apiError.fieldErrors.length > 0 ? apiError.fieldErrors[0].message : apiError.userMessage)
    }
  } finally {
    saving.value = false
  }
}

async function reloadAfterConflict(): Promise<void> {
  conflictVisible.value = false
  editVisible.value = false
  await load()
  ElMessage.info('已加载最新版本，请比较后重新编辑')
}

watch(selectedEmploymentId, () => {
  void load()
})

onMounted(load)
</script>

<template>
  <div class="page">
    <el-breadcrumb separator="/">
      <el-breadcrumb-item :to="{ name: 'people', params: { tenantId } }">员工目录</el-breadcrumb-item>
      <el-breadcrumb-item>员工档案</el-breadcrumb-item>
    </el-breadcrumb>

    <ErrorNotice :error="error" :on-retry="load" />

    <div v-if="profile" class="section-stack">
      <section class="card">
        <PageHeader :title="profile.displayName" description="个人详情聚合资料，关系级字段按显式选择的用工关系展示。">
          <template #actions>
            <el-button v-if="canWrite" @click="openEdit">编辑普通资料</el-button>
            <el-button @click="router.push('/t/' + tenantId + '/people/cases?type=probation')">发起转正</el-button>
            <el-button @click="router.push('/t/' + tenantId + '/people/cases?type=offboarding')">发起离职</el-button>
          </template>
        </PageHeader>

        <el-alert
          v-if="multiEmployment"
          title="该员工有多段用工关系，请显式选择后再查看工号、法人主体、部门与岗位。"
          type="info"
          :closable="false"
          show-icon
          class="employment-alert"
        />

        <div class="employment-switcher">
          <el-select
            v-model="selectedEmploymentId"
            placeholder="选择用工关系"
            clearable
            style="max-width: 360px"
            @change="changeEmployment"
          >
            <el-option
              v-for="employment in profile.employments"
              :key="employment.employmentId"
              :label="employment.legalEntityName + ' · ' + employment.employmentNumber + ' · ' + employment.status"
              :value="employment.employmentId"
            />
          </el-select>
          <StatusTag
            v-if="profile.employments.find((item) => item.employmentId === selectedEmploymentId)"
            :meta="EMPLOYMENT_STATUS_META[profile.employments.find((item) => item.employmentId === selectedEmploymentId)!.status]"
          />
        </div>

        <dl class="profile-grid">
          <div><dt>工号</dt><dd>{{ profile.employeeNumber ?? '请选择用工关系' }}</dd></div>
          <div><dt>法人主体</dt><dd>{{ profile.legalEntityName ?? '—' }}</dd></div>
          <div><dt>部门</dt><dd>{{ profile.departmentName ?? '—' }}</dd></div>
          <div><dt>岗位</dt><dd>{{ profile.positionName ?? '—' }}</dd></div>
          <div><dt>入职日期</dt><dd>{{ profile.hiredOn ? formatDate(profile.hiredOn) : '—' }}</dd></div>
          <div><dt>档案版本</dt><dd>v{{ profile.version }}</dd></div>
        </dl>
      </section>

      <section class="card">
        <div class="card-title">联系与受限字段</div>
        <dl class="profile-grid">
          <div><dt>手机号</dt><dd><SensitiveValue :field="profile.contact.phone" /></dd></div>
          <div><dt>工作邮箱</dt><dd><SensitiveValue :field="profile.contact.email" /></dd></div>
          <div><dt>紧急联系人</dt><dd><SensitiveValue :field="profile.contact.emergencyContact" /></dd></div>
          <div><dt>证件号</dt><dd><SensitiveValue :field="profile.sensitive.idCardNumber" /></dd></div>
          <div><dt>银行卡</dt><dd><SensitiveValue :field="profile.sensitive.bankAccount" /></dd></div>
          <div><dt>薪酬等级</dt><dd><SensitiveValue :field="profile.sensitive.salaryBand" /></dd></div>
        </dl>
        <p class="muted small">掩码字段只读；保存时不会把掩码字符串回写成真实值。</p>
      </section>

      <section class="card">
        <div class="card-title">
          <span>任职历史</span>
          <el-button v-if="session.can('employee.lifecycle.manage')" size="small" type="primary" @click="openChangeDialog">
            办理异动
          </el-button>
        </div>
        <div class="table-scroll">
          <el-table :data="profile.assignments" size="small">
            <el-table-column prop="departmentName" label="部门" min-width="120" />
            <el-table-column prop="positionName" label="岗位" min-width="120" />
            <el-table-column prop="managerName" label="上级" width="110">
              <template #default="{ row }">{{ row.managerName ?? '—' }}</template>
            </el-table-column>
            <el-table-column label="生效期" min-width="180">
              <template #default="{ row }">
                {{ formatDate(row.effectiveFrom) }} 至 {{ row.effectiveTo ? formatDate(row.effectiveTo) : '至今' }}
              </template>
            </el-table-column>
          </el-table>
        </div>
        <p class="muted small">历史任职按生效日展示；再入职会新增用工关系并保留前一段经历。</p>
      </section>
    </div>

    <el-skeleton v-else-if="loading" :rows="6" animated />

    <el-dialog v-model="changeVisible" title="办理任职变动" width="520px">
      <el-alert
        type="info"
        :closable="false"
        show-icon
        title="异动不会覆盖历史:原任职会在生效日前一天关闭,新任职从生效日开始。"
      />
      <el-form label-width="110px" class="change-form">
        <el-form-item label="生效日期">
          <el-date-picker
            v-model="changeForm.effectiveFrom"
            type="date"
            format="YYYY-MM-DD"
            value-format="YYYY-MM-DD"
            placeholder="选择生效日期"
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item label="变动原因">
          <el-select v-model="changeForm.changeReasonCode" style="width: 100%">
            <el-option label="调部门" value="transfer" />
            <el-option label="晋升" value="promotion" />
            <el-option label="降级" value="demotion" />
            <el-option label="调岗" value="position" />
            <el-option label="汇报关系变更" value="manager" />
            <el-option label="组织调整" value="organization" />
          </el-select>
        </el-form-item>
        <el-form-item label="目标部门">
          <el-select v-model="changeForm.departmentId" clearable placeholder="留空表示不变" style="width: 100%">
            <el-option v-for="item in departments" :key="item.id" :label="item.name" :value="item.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="目标岗位">
          <el-select v-model="changeForm.positionId" clearable placeholder="留空表示不变" style="width: 100%">
            <el-option v-for="item in positions" :key="item.id" :label="item.name" :value="item.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="变动说明">
          <el-input v-model="changeForm.reason" type="textarea" :rows="2" placeholder="记录变动依据,便于日后追溯" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="changeVisible = false">取消</el-button>
        <el-button type="primary" :loading="changeSaving" @click="submitChange">提交异动</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="editVisible" title="编辑普通资料" width="480px">
      <el-form label-position="top">
        <el-form-item label="姓名"><el-input v-model="editForm.displayName" maxlength="20" /></el-form-item>
        <el-form-item label="手机号">
          <el-input v-model="editForm.phone" placeholder="留空不修改；掩码值不会回写" />
        </el-form-item>
        <el-form-item label="工作邮箱">
          <el-input v-model="editForm.email" placeholder="留空不修改" />
        </el-form-item>
        <el-form-item label="紧急联系人">
          <el-input v-model="editForm.emergencyContact" placeholder="留空不修改" />
        </el-form-item>
      </el-form>
      <p class="muted small">只提交可写且有变化的字段；涉及敏感档案调整按策略进入审批。</p>
      <template #footer>
        <el-button @click="editVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存修改</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="conflictVisible" title="数据已被其他人修改" width="480px">
      <p>{{ conflictMessage }}</p>
      <p class="muted small">加载新版本后会展示你仍可编辑的字段；冲突时不覆盖他人修改。</p>
      <template #footer>
        <el-button @click="conflictVisible = false">保留当前编辑稍后再试</el-button>
        <el-button type="primary" @click="reloadAfterConflict">加载最新版本</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.employment-alert {
  margin-bottom: 12px;
}

.employment-switcher {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 16px;
}

.profile-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 14px 24px;
  margin: 0;
}

.profile-grid dt {
  font-size: 12px;
  color: var(--aihr-text-muted);
}

.profile-grid dd {
  margin: 2px 0 0;
  font-weight: 500;
  word-break: break-word;
}
</style>
