<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as caseApi from '@/api/cases'
import * as workflowApi from '@/api/workflow'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate, formatDateTime } from '@/utils/format'
import { CASE_STATUS_META, INSTANCE_STATUS_META, NODE_STATE_META } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { WorkflowInstance } from '@/api/types'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()

const caseType = computed(() => {
  const value = route.query.type
  return value === 'probation' || value === 'offboarding' ? value : 'onboarding'
})
const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})
const caseId = computed(() => {
  const value = route.params.caseId
  return typeof value === 'string' ? value : ''
})

const detail = ref<Awaited<ReturnType<typeof caseApi.getCase>> | null>(null)
const instance = ref<WorkflowInstance | null>(null)
const loading = ref(false)
const error = ref<ApiError | null>(null)
const submitting = ref(false)

const canWrite = computed(() => session.can('employee.lifecycle.manage'))
const typeLabel = computed(() => (caseType.value === 'onboarding' ? '入职' : caseType.value === 'probation' ? '转正' : '离职'))

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    detail.value = await caseApi.getCase(tenantId.value, caseType.value, caseId.value)
    if (detail.value.workflowInstanceId) {
      instance.value = await workflowApi.getWorkflowInstance(tenantId.value, detail.value.workflowInstanceId)
    } else {
      instance.value = null
    }
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

async function submit(): Promise<void> {
  if (!detail.value) return
  if (detail.value.missingItems.length > 0) {
    await ElMessageBox.confirm(
      '仍缺少：' + detail.value.missingItems.join('、') + '。提交后会进入审批，缺失资料需在完成前补齐。',
      '确认提交' + typeLabel.value + '办理？',
      { confirmButtonText: '确认提交', cancelButtonText: '先去补齐', type: 'warning' },
    ).catch(() => null)
  }
  submitting.value = true
  try {
    detail.value = await caseApi.submitCase(tenantId.value, caseType.value, caseId.value)
    ElMessage.success('已提交，流程启动中')
    await load()
  } catch (caught) {
    const apiError = toApiError(caught)
    if (apiError.isWorkflowBlocked) {
      ElMessage.error('审批流程缺少合格审批人，请联系管理员修复后重试')
    } else if (apiError.isIdempotencyReuse) {
      ElMessage.error('提交内容与之前不同，请刷新后重新提交')
    } else {
      ElMessage.error(apiError.userMessage)
    }
  } finally {
    submitting.value = false
  }
}

async function complete(): Promise<void> {
  if (!detail.value) return
  submitting.value = true
  try {
    detail.value = await caseApi.completeCase(tenantId.value, caseType.value, caseId.value)
    ElMessage.success('办理已完成，员工/用工关系状态已生效')
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  } finally {
    submitting.value = false
  }
}

async function updateOffboardingChecklist(code: string, done: boolean): Promise<void> {
  if (!detail.value || caseType.value !== 'offboarding') return
  submitting.value = true
  try {
    detail.value = await caseApi.updateOffboardingChecklist(
      tenantId.value,
      caseId.value,
      code,
      done,
      detail.value.version,
    )
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
    await load()
  } finally {
    submitting.value = false
  }
}

/** 后端 allowedActions 使用 submit_workflow / update_case / complete_case / retry_workflow_start。 */
function can(action: string): boolean {
  return canWrite.value && (detail.value?.allowedActions.includes(action) ?? false)
}

// ---- 编辑草稿或被退回的办理 ----
const editDialog = ref(false)
const editSaving = ref(false)
const editForm = ref({
  date: '',
  employmentType: '',
  probationEndsOn: '',
  evaluation: '',
  decisionCode: '',
  reasonCode: '',
  reason: '',
})

function openEdit(): void {
  if (!detail.value) return
  editForm.value = {
    date: detail.value.effectiveOn ? detail.value.effectiveOn.slice(0, 10) : '',
    employmentType: '',
    probationEndsOn: '',
    evaluation: '',
    decisionCode: '',
    reasonCode: '',
    reason: '',
  }
  editDialog.value = true
}

function buildUpdateBody(): caseApi.CaseUpdateBody {
  const form = editForm.value
  if (caseType.value === 'onboarding') {
    const body: Extract<caseApi.CaseUpdateBody, { targetStartOn?: string }> = {}
    if (form.date) body.targetStartOn = form.date
    if (form.employmentType) body.employmentType = form.employmentType
    if (form.probationEndsOn) body.probationEndsOn = form.probationEndsOn
    return body
  }
  if (caseType.value === 'probation') {
    const body: Extract<caseApi.CaseUpdateBody, { dueOn?: string }> = {}
    if (form.date) body.dueOn = form.date
    if (form.evaluation) body.evaluation = form.evaluation
    if (form.decisionCode) body.decisionCode = form.decisionCode
    return body
  }
  const body: Extract<caseApi.CaseUpdateBody, { requestedLastDay?: string }> = {}
  if (form.date) body.requestedLastDay = form.date
  if (form.reasonCode) body.reasonCode = form.reasonCode
  if (form.reason) body.reason = form.reason
  return body
}

async function saveEdit(): Promise<void> {
  if (!detail.value) return
  editSaving.value = true
  try {
    detail.value = await caseApi.updateCase(
      tenantId.value,
      caseType.value,
      caseId.value,
      buildUpdateBody(),
      detail.value.version,
    )
    editDialog.value = false
    ElMessage.success('已保存')
  } catch (caught) {
    const apiError = toApiError(caught)
    ElMessage.error(apiError.userMessage)
    if (apiError.status === 412) {
      // 版本冲突:重新加载服务端最新版本,避免用旧版本继续覆盖。
      await load()
    }
  } finally {
    editSaving.value = false
  }
}

async function retryWorkflowStart(): Promise<void> {
  if (!detail.value) return
  submitting.value = true
  try {
    detail.value = await caseApi.retryCaseWorkflow(tenantId.value, caseType.value, caseId.value)
    ElMessage.success('已重新提交，流程启动中')
    await load()
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  } finally {
    submitting.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <el-breadcrumb separator="/">
      <el-breadcrumb-item :to="{ name: 'people-cases', params: { tenantId } }">入转离办理</el-breadcrumb-item>
      <el-breadcrumb-item>{{ typeLabel }}详情</el-breadcrumb-item>
    </el-breadcrumb>

    <ErrorNotice :error="error" :on-retry="load" />

    <div v-if="detail" class="section-stack">
      <section class="card">
        <PageHeader :title="typeLabel + '办理 · ' + detail.employeeName" :description="'经办人：' + detail.ownerName">
          <template #actions>
            <StatusTag :meta="CASE_STATUS_META[detail.status]" />
            <el-button v-if="can('update_case')" @click="openEdit">编辑</el-button>
            <el-button v-if="can('submit_workflow')" type="primary" :loading="submitting" @click="submit">
              提交{{ typeLabel }}审批
            </el-button>
            <el-button v-if="can('retry_workflow_start')" type="warning" :loading="submitting" @click="retryWorkflowStart">
              重试启动审批
            </el-button>
            <el-button v-if="can('complete_case')" type="primary" :loading="submitting" @click="complete">
              确认完成办理
            </el-button>
            <el-button @click="load">刷新</el-button>
          </template>
        </PageHeader>

        <el-alert
          v-if="detail.status === 'blocked'"
          title="审批流程待管理员处理：缺少合格审批人，未显示为正常待审批。"
          type="error"
          :closable="false"
          show-icon
          class="blocked-alert"
        />
        <el-alert
          v-else-if="detail.status === 'submitted'"
          :title="'已提交 · 正在启动审批；流程建成后才显示待审批。'"
          type="info"
          :closable="false"
          show-icon
          class="blocked-alert"
        />

        <dl class="detail-grid">
          <div><dt>生效日期</dt><dd>{{ formatDate(detail.effectiveOn) }}</dd></div>
          <div v-for="field in detail.summaryFields" :key="field.label">
            <dt>{{ field.label }}</dt>
            <dd>{{ field.value }}</dd>
          </div>
          <div><dt>更新时间</dt><dd>{{ formatDateTime(detail.updatedAt) }}</dd></div>
        </dl>
      </section>

      <section class="card">
        <div class="card-title">办理清单</div>
        <ul class="checklist">
          <li v-for="item in detail.checklist" :key="item.code" class="check-item">
            <el-icon :class="item.done ? 'done' : 'missing'">
              <CircleCheck v-if="item.done" />
              <CircleClose v-else />
            </el-icon>
            <span>{{ item.label }}</span>
            <el-tag v-if="!item.done && item.required" size="small" type="warning">缺失</el-tag>
            <span v-else-if="!item.required" class="muted small">可选</span>
            <el-button
              v-if="caseType === 'offboarding' && detail.status === 'approved' && canWrite"
              size="small"
              text
              :disabled="submitting"
              @click="updateOffboardingChecklist(item.code, !item.done)"
            >
              {{ item.done ? '撤销完成' : '标记完成' }}
            </el-button>
          </li>
        </ul>
      </section>

      <section v-if="instance" class="card">
        <div class="card-title">
          <span>审批进度</span>
          <StatusTag :meta="INSTANCE_STATUS_META[instance.status] ?? { label: instance.status, tone: 'info', icon: 'info' }" />
        </div>
        <ol class="timeline">
          <li v-for="node in instance.nodes" :key="node.nodeCode" class="timeline-item">
            <div class="node-head">
              <strong>{{ node.nodeName }}</strong>
              <StatusTag :meta="NODE_STATE_META[node.state] ?? { label: node.state, tone: 'info', icon: 'info' }" size="small" />
            </div>
            <p class="muted small">
              {{ node.assigneeName ?? '待分配' }}
              <span v-if="node.decidedAt"> · {{ formatDateTime(node.decidedAt) }}</span>
            </p>
            <p v-if="node.comment" class="comment">意见：{{ node.comment }}</p>
          </li>
        </ol>
        <el-button text type="primary" @click="router.push({ name: 'workflow-instance', params: { tenantId, instanceId: instance.instanceId } })">
          查看完整流程时间线
        </el-button>
      </section>

      <section class="card">
        <div class="card-title">继续操作</div>
        <p class="muted small">
          档案已建、审批未启动等部分完成状态会显示已保存记录与可继续步骤，避免重复建档。审批被驳回时可按节点修订后重新提交。
        </p>
      </section>
    </div>

    <el-skeleton v-else-if="loading" :rows="6" animated />

    <el-dialog v-model="editDialog" :title="'编辑' + typeLabel + '办理'" width="520px">
      <el-form label-width="120px">
        <el-form-item :label="caseType === 'probation' ? '到期日' : caseType === 'offboarding' ? '最后工作日' : '预计入职日'">
          <el-date-picker v-model="editForm.date" type="date" value-format="YYYY-MM-DD" />
        </el-form-item>
        <template v-if="caseType === 'onboarding'">
          <el-form-item label="用工类型">
            <el-select v-model="editForm.employmentType" clearable placeholder="保持不变">
              <el-option label="全职" value="full_time" />
              <el-option label="兼职" value="part_time" />
              <el-option label="实习" value="intern" />
              <el-option label="劳务" value="contractor" />
            </el-select>
          </el-form-item>
          <el-form-item label="试用期结束日">
            <el-date-picker v-model="editForm.probationEndsOn" type="date" value-format="YYYY-MM-DD" placeholder="保持不变" />
          </el-form-item>
        </template>
        <template v-else-if="caseType === 'probation'">
          <el-form-item label="转正结果">
            <el-select v-model="editForm.decisionCode" clearable placeholder="保持不变">
              <el-option label="通过" value="passed" />
              <el-option label="延长试用" value="extended" />
              <el-option label="不通过" value="failed" />
            </el-select>
          </el-form-item>
          <el-form-item label="评价">
            <el-input v-model="editForm.evaluation" type="textarea" :rows="3" placeholder="保持填写的内容会随办理保存" />
          </el-form-item>
        </template>
        <template v-else>
          <el-form-item label="离职原因">
            <el-select v-model="editForm.reasonCode" clearable placeholder="保持不变">
              <el-option label="个人原因" value="voluntary" />
              <el-option label="合同到期" value="contract_end" />
              <el-option label="公司原因" value="involuntary" />
            </el-select>
          </el-form-item>
          <el-form-item label="原因说明">
            <el-input v-model="editForm.reason" type="textarea" :rows="3" placeholder="选填" />
          </el-form-item>
        </template>
      </el-form>
      <template #footer>
        <el-button @click="editDialog = false">取消</el-button>
        <el-button type="primary" :loading="editSaving" @click="saveEdit">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script lang="ts">
import { CircleCheck, CircleClose } from '@element-plus/icons-vue'
export default { components: { CircleCheck, CircleClose } }
</script>

<style scoped>
.blocked-alert {
  margin-bottom: 12px;
}

.detail-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 14px 24px;
  margin: 0;
}

.detail-grid dt {
  font-size: 12px;
  color: var(--aihr-text-muted);
}

.detail-grid dd {
  margin: 2px 0 0;
  font-weight: 500;
}

.checklist {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.check-item {
  display: flex;
  align-items: center;
  gap: 8px;
}

.done {
  color: #15803d;
}

.missing {
  color: #b45309;
}

.timeline {
  list-style: none;
  margin: 0 0 12px;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.timeline-item {
  border-left: 3px solid var(--aihr-border);
  padding-left: 12px;
}

.node-head {
  display: flex;
  align-items: center;
  gap: 8px;
}

.comment {
  margin-top: 4px;
  font-size: 14px;
}
</style>
