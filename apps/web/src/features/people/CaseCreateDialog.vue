<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { createCase, listCasePositions } from '@/api/cases'
import { listEmployees } from '@/api/employees'
import { getDepartments, listJobLevels, listLegalEntities } from '@/api/org'
import { listMembers } from '@/api/settings'
import type { CaseType, EmployeeDirectoryItem, LifecycleCase } from '@/api/types'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { useSessionStore } from '@/stores/session'
import { ApiError, toApiError } from '@/utils/apiError'
import { createIdempotencyKey } from '@/utils/id'

const props = defineProps<{ tenantId: string; type: CaseType }>()
const visible = defineModel<boolean>({ required: true })
const emit = defineEmits<{ created: [item: LifecycleCase] }>()
const session = useSessionStore()
const labels = { onboarding: '发起入职', probation: '发起转正', offboarding: '发起离职' }
const employmentTypes = { full_time: '全职', part_time: '兼职', intern: '实习', contract: '合同制', dispatch: '劳务派遣' }
const emptyForm = () => ({ existing: false, personId: '', name: '', workEmail: '', phone: '', employmentNo: '',
  employmentType: 'full_time', legalEntityId: '', departmentId: '', positionId: '', jobLevelId: '', managerId: '',
  date: '', probationEndsOn: '', evaluation: '', reviewerId: '', reasonCode: '', reason: '' })
const form = ref(emptyForm())
const lookupError = ref<ApiError | null>(null)
const saveError = ref<ApiError | null>(null)
const loading = ref(false)
const saving = ref(false)
const employees = ref<EmployeeDirectoryItem[]>([])
type Option = { id: string; name: string }
const organizations = ref<{ entities: Option[]; departments: Option[]; positions: Option[]; levels: Option[] }>()
const members = ref<Option[]>([])
const people = computed(() => Array.from(new Map(employees.value.map((item) => [item.employeeId, item])).values()))
const eligible = computed(() => employees.value.filter((item) => props.type === 'probation'
  ? item.employmentStatus === 'probation' : item.employmentStatus !== 'terminated'))
let request = { body: '', key: '' }
let lookupSequence = 0

async function loadOptions(): Promise<void> {
  const sequence = ++lookupSequence
  const { tenantId, type } = props
  loading.value = true
  lookupError.value = null
  try {
    const loadEmployees = async () => {
      if (!session.can('employee.profile.read')) return []
      const rows: EmployeeDirectoryItem[] = []
      let cursor: string | null = null
      do {
        const response = await listEmployees(tenantId, { cursor, pageSize: 100, status: type === 'probation' ? 'probation' : undefined })
        rows.push(...response.items)
        cursor = response.page.nextCursor
      } while (cursor && sequence === lookupSequence)
      return rows
    }
    const loadOrgs = async () => {
      if (type !== 'onboarding') return undefined
      const [entities, departments, positions, levels] = await Promise.all([
        listLegalEntities(tenantId), getDepartments(tenantId), listCasePositions(tenantId),
        session.can('org.job_level.read') ? listJobLevels(tenantId) : { items: [] },
      ])
      return { entities: entities.items.filter((item) => item.status === 'active'),
        departments: departments.items.filter((item) => item.status === 'active').map((item) => ({ id: item.departmentId, name: item.path || item.name })),
        positions, levels: levels.items.filter((item) => item.status === 'active') }
    }
    const loadMembers = async () => {
      const options: Option[] = []
      if (type !== 'probation' || !session.can('tenant.member.read')) return options
      let cursor: string | undefined
      do {
        const response = await listMembers(tenantId, cursor)
        options.push(...response.items.filter((item) => item.status === 'active').map((item) => ({ id: item.membershipId, name: item.displayName })))
        cursor = response.page.nextCursor ?? undefined
      } while (cursor && sequence === lookupSequence)
      return options
    }
    const [employeeRows, orgs, reviewers] = await Promise.all([loadEmployees(), loadOrgs(), loadMembers()])
    if (sequence !== lookupSequence) return
    employees.value = employeeRows
    organizations.value = orgs
    members.value = reviewers
  } catch (error) {
    if (sequence === lookupSequence) lookupError.value = toApiError(error)
  } finally {
    if (sequence === lookupSequence) loading.value = false
  }
}

watch([visible, () => props.tenantId, () => props.type], ([open]) => {
  if (!open) { lookupSequence++; return }
  form.value = emptyForm()
  employees.value = []
  organizations.value = undefined
  members.value = []
  saveError.value = null
  request = { body: '', key: '' }
  void loadOptions()
})

function keyFor(body: object): string {
  const serialized = JSON.stringify(body)
  if (request.body !== serialized) request = { body: serialized, key: createIdempotencyKey() }
  return request.key
}

async function save(): Promise<void> {
  if (loading.value || saving.value || lookupError.value || !session.can('employee.lifecycle.manage')) return
  const { tenantId, type } = props
  const f = form.value
  saveError.value = null
  saving.value = true
  try {
    let result: LifecycleCase
    if (type === 'onboarding') {
      if (!(f.existing ? f.personId : f.name.trim()) || !f.legalEntityId || !f.departmentId || !f.positionId || !f.date) {
        throw new ApiError({ status: 422, detail: '请填写员工、法人主体、部门、岗位和预计入职日期。' })
      }
      if (f.probationEndsOn && f.probationEndsOn <= f.date) throw new ApiError({ status: 422, detail: '试用期结束日期必须晚于入职日期。' })
      const person = f.existing ? { employeeId: f.personId } : { newEmployee: {
        displayName: f.name.trim(), workEmail: f.workEmail.trim() || undefined, phone: f.phone.trim() || undefined,
      } }
      const body = { ...person, legalEntityId: f.legalEntityId, departmentId: f.departmentId, positionId: f.positionId,
        jobLevelId: f.jobLevelId || undefined, managerEmploymentId: f.managerId || undefined,
        employmentNo: f.employmentNo.trim() || undefined, employmentType: f.employmentType, targetStartOn: f.date,
        probationEndsOn: f.probationEndsOn || undefined }
      result = await createCase(tenantId, type, body, keyFor(body))
    } else if (type === 'probation') {
      if (!f.personId || !f.date) throw new ApiError({ status: 422, detail: '请选择试用期用工关系并填写评价截止日期。' })
      const body = { employmentId: f.personId, dueOn: f.date, reviewerMembershipId: f.reviewerId || undefined, evaluation: f.evaluation.trim() || undefined }
      result = await createCase(tenantId, type, body, keyFor(body))
    } else {
      if (!f.personId || !f.date) throw new ApiError({ status: 422, detail: '请选择用工关系并填写申请离职日。' })
      const selected = eligible.value.find((item) => item.employmentId === f.personId)
      if (selected && f.date < selected.hiredOn) throw new ApiError({ status: 422, detail: '离职日不能早于入职日。' })
      const body = { employmentId: f.personId, requestedLastDay: f.date, reasonCode: f.reasonCode || undefined, reason: f.reason.trim() || undefined }
      result = await createCase(tenantId, type, body, keyFor(body))
    }
    if (tenantId !== props.tenantId || type !== props.type || !visible.value) return
    visible.value = false
    emit('created', result)
  } catch (error) {
    if (tenantId === props.tenantId && type === props.type) saveError.value = toApiError(error)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-dialog v-model="visible" :title="labels[type]" width="min(560px, 94vw)" :show-close="!saving"
    :close-on-click-modal="false" :close-on-press-escape="!saving">
    <ErrorNotice v-if="lookupError" :error="lookupError" :on-retry="loadOptions" />
    <ErrorNotice v-if="saveError" :error="saveError" />
    <el-form v-loading="loading" label-position="top" @submit.prevent="save">
      <template v-if="type === 'onboarding'">
        <el-form-item v-if="session.can('employee.profile.read')" label="员工来源">
          <el-radio-group v-model="form.existing" @change="form.personId = ''">
            <el-radio :value="false">新建员工档案</el-radio><el-radio :value="true">已有员工（含再入职）</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="form.existing" label="已有员工" required>
          <el-select v-model="form.personId" filterable>
            <el-option v-for="person in people" :key="person.employeeId" :label="`${person.displayName} · ${person.employeeNumber}`" :value="person.employeeId" />
          </el-select>
        </el-form-item>
        <template v-else>
          <el-form-item label="员工姓名" required><el-input v-model="form.name" /></el-form-item>
          <el-form-item label="工作邮箱"><el-input v-model="form.workEmail" type="email" /></el-form-item>
          <el-form-item label="手机号"><el-input v-model="form.phone" type="tel" /></el-form-item>
        </template>
        <el-form-item label="法人主体" required><el-select v-model="form.legalEntityId" filterable>
          <el-option v-for="item in organizations?.entities" :key="item.id" :label="item.name" :value="item.id" />
        </el-select></el-form-item>
        <el-form-item label="部门" required><el-select v-model="form.departmentId" filterable>
          <el-option v-for="item in organizations?.departments" :key="item.id" :label="item.name" :value="item.id" />
        </el-select></el-form-item>
        <el-form-item label="岗位" required><el-select v-model="form.positionId" filterable>
          <el-option v-for="item in organizations?.positions" :key="item.id" :label="item.name" :value="item.id" />
        </el-select></el-form-item>
        <el-form-item v-if="organizations?.levels.length" label="职级"><el-select v-model="form.jobLevelId" clearable filterable>
          <el-option v-for="item in organizations.levels" :key="item.id" :label="item.name" :value="item.id" />
        </el-select></el-form-item>
        <el-form-item v-if="employees.length" label="直属上级"><el-select v-model="form.managerId" clearable filterable>
          <el-option v-for="item in eligible" :key="item.employmentId" :label="`${item.displayName} · ${item.employeeNumber}`" :value="item.employmentId" />
        </el-select></el-form-item>
        <el-form-item label="工号（留空由系统生成）"><el-input v-model="form.employmentNo" /></el-form-item>
        <el-form-item label="用工类型" required><el-select v-model="form.employmentType">
          <el-option v-for="(label, value) in employmentTypes" :key="value" :label="label" :value="value" />
        </el-select></el-form-item>
        <el-form-item label="试用期结束日期"><el-date-picker v-model="form.probationEndsOn" value-format="YYYY-MM-DD" /></el-form-item>
      </template>
      <el-form-item v-else label="员工用工关系" required>
        <el-select v-model="form.personId" filterable :no-data-text="type === 'probation' ? '暂无试用期用工关系' : '暂无可选用工关系'">
          <el-option v-for="item in eligible" :key="item.employmentId" :label="`${item.displayName} · ${item.employeeNumber} · ${item.legalEntityName}`" :value="item.employmentId" />
        </el-select>
      </el-form-item>
      <el-form-item :label="type === 'onboarding' ? '预计入职日期' : type === 'probation' ? '评价截止日期' : '申请离职日'" required>
        <el-date-picker v-model="form.date" value-format="YYYY-MM-DD" />
      </el-form-item>
      <template v-if="type === 'probation'">
        <el-form-item v-if="members.length" label="评价人（默认当前经办人）"><el-select v-model="form.reviewerId" clearable filterable>
          <el-option v-for="item in members" :key="item.id" :label="item.name" :value="item.id" />
        </el-select></el-form-item>
        <el-form-item label="试用期评价"><el-input v-model="form.evaluation" type="textarea" /></el-form-item>
      </template>
      <template v-if="type === 'offboarding'">
        <el-form-item label="离职原因"><el-select v-model="form.reasonCode" clearable>
          <el-option label="个人原因" value="voluntary" /><el-option label="合同到期" value="contract_end" />
          <el-option label="公司原因" value="involuntary" />
        </el-select></el-form-item>
        <el-form-item label="原因说明"><el-input v-model="form.reason" type="textarea" /></el-form-item>
      </template>
    </el-form>
    <template #footer>
      <el-button :disabled="saving" @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="saving" :disabled="loading || !!lookupError" @click="save">创建草稿</el-button>
    </template>
  </el-dialog>
</template>
