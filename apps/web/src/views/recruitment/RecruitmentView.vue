<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as recruitmentApi from '@/api/recruitment'
import * as orgApi from '@/api/org'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import CandidateResumeDialog from '@/features/recruitment/CandidateResumeDialog.vue'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import type { ApiError } from '@/utils/apiError'
import type { Candidate, JobOffer, RecruitmentApplication, RecruitmentInterview, Requisition } from '@/api/types'
import StatusTag from '@/components/StatusTag.vue'
import { metaOf, RECRUITMENT_OFFER_STATUS_META, RECRUITMENT_STATUS_META } from '@/utils/status'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const session = useSessionStore()
const candidateForResume = ref<Candidate | null>(null)
const canWriteCandidate = computed(() => session.can('recruitment.candidate.write'))
const loading = ref(false)
const localError = ref<ApiError | null>(null)
const requisitions = ref<Requisition[]>([])
const candidates = ref<Candidate[]>([])
const applications = ref<RecruitmentApplication[]>([])
const activeTab = ref('applications')

/** 宽屏:点行右侧就地展开申请摘要,不再直接打开抽屉。 */
const wide = ref(false)
const selectedApplication = ref<RecruitmentApplication | null>(null)
let wideQuery: MediaQueryList | null = null

function handleWideChange(event: MediaQueryListEvent): void {
  wide.value = event.matches
  if (!event.matches) selectedApplication.value = null
}

function selectApplication(row: RecruitmentApplication): void {
  if (wide.value) selectedApplication.value = row
}

function rowClassName({ row }: { row: RecruitmentApplication }): string {
  return row.applicationId === selectedApplication.value?.applicationId ? 'is-selected' : ''
}
const requisitionDialog = ref(false)
const candidateDialog = ref(false)
const saving = ref(false)
const requisitionForm = ref({ departmentId: '', positionId: '', headcount: 1, targetStartOn: '', salaryMin: '', salaryMax: '', requirements: '' })
const departments = ref<{ departmentId: string; name: string }[]>([])
const positions = ref<{ positionId: string; title: string }[]>([])
const candidateForm = ref({ fullName: '', phone: '', email: '', currentCompany: '', currentTitle: '' })

async function loadOrgOptions(): Promise<void> {
  if (!tenantId.value) return
  try {
    const [departmentResult, positionResult] = await Promise.all([
      orgApi.getDepartments(tenantId.value),
      orgApi.getPositions(tenantId.value),
    ])
    departments.value = departmentResult.items.map((item) => ({ departmentId: item.departmentId, name: item.name }))
    positions.value = positionResult.items.map((item) => ({ positionId: item.positionId, title: item.name }))
  } catch {
    // 组织目录不可读时保留空选项,由后端校验兜底。
  }
}

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const [requisitionResult, candidateResult, applicationResult] = await Promise.all([
      recruitmentApi.listRequisitions(tenantId.value),
      recruitmentApi.listCandidates(tenantId.value),
      recruitmentApi.listApplications(tenantId.value),
    ])
    requisitions.value = requisitionResult.items
    candidates.value = candidateResult.items
    applications.value = applicationResult.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function createRequisition(): Promise<void> {
  saving.value = true
  try {
    await recruitmentApi.createRequisition(tenantId.value, {
      departmentId: requisitionForm.value.departmentId,
      positionId: requisitionForm.value.positionId || undefined,
      headcount: Number(requisitionForm.value.headcount) || 1,
      targetStartOn: requisitionForm.value.targetStartOn || undefined,
      salaryMin: requisitionForm.value.salaryMin || undefined,
      salaryMax: requisitionForm.value.salaryMax || undefined,
      requirements: requisitionForm.value.requirements || undefined,
    })
    requisitionDialog.value = false
    ElMessage.success('招聘需求已创建')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

async function submitRequisition(item: Requisition): Promise<void> {
  try {
    await recruitmentApi.submitRequisition(tenantId.value, item.requisitionId)
    ElMessage.success('招聘需求已提交并发布岗位')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

async function createCandidate(): Promise<void> {
  saving.value = true
  try {
    await recruitmentApi.createCandidate(tenantId.value, {
      fullName: candidateForm.value.fullName,
      phone: candidateForm.value.phone || undefined,
      email: candidateForm.value.email || undefined,
      currentCompany: candidateForm.value.currentCompany || undefined,
      currentTitle: candidateForm.value.currentTitle || undefined,
    })
    candidateDialog.value = false
    ElMessage.success('候选人已登记')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

const interviewDialog = ref(false)
const offerDialog = ref(false)
const applicationDialog = ref(false)
const feedbackDialog = ref(false)
const activeApplication = ref<RecruitmentApplication | null>(null)
const activeInterview = ref<RecruitmentInterview | null>(null)
const interviews = ref<RecruitmentInterview[]>([])
const offers = ref<JobOffer[]>([])
const interviewForm = ref({ round: 1, type: 'video', startAt: '', endAt: '' })
const offerForm = ref({ compensation: '', currency: 'CNY', expiresAt: '' })
const applicationForm = ref({ candidateId: '', requisitionId: '' })
const feedbackForm = ref({ recommendation: 'hire', feedback: '', evidence: '' })

/** 阶段编码 → 中文标签,与后端 stage_code 取值一一对应。 */
const stageLabels: Record<string, string> = {
  applied: '已投递',
  screening: '筛选中',
  interview: '面试中',
  offer: '已发 Offer',
  hired: '已录用',
  rejected: '已拒绝',
}

function stageLabel(stage: string): string {
  return stageLabels[stage] ?? stage
}

/** 把 allowedActions 中的 advance:{stage} 拆成可渲染的流转按钮。 */
function advanceTargets(item: RecruitmentApplication): string[] {
  return item.allowedActions
    .filter((action) => action.startsWith('advance:'))
    .map((action) => action.slice('advance:'.length))
}

async function advanceApplicationTo(item: RecruitmentApplication, stage: string): Promise<void> {
  if (stage === 'rejected') {
    try {
      await ElMessageBox.confirm('拒绝后该申请将结束且不可撤回。确认拒绝?', '拒绝申请', {
        type: 'warning',
        confirmButtonText: '拒绝',
        cancelButtonText: '取消',
      })
    } catch {
      return
    }
  }
  try {
    const updated = await recruitmentApi.advanceApplication(tenantId.value, item.applicationId, { stage })
    ElMessage.success('申请已流转到「' + stageLabel(updated.stage) + '」')
    if (activeApplication.value?.applicationId === updated.applicationId) {
      activeApplication.value = updated
    }
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

async function createApplicationForCandidate(): Promise<void> {
  saving.value = true
  try {
    await recruitmentApi.createApplication(tenantId.value, {
      candidateId: applicationForm.value.candidateId,
      requisitionId: applicationForm.value.requisitionId,
    })
    applicationDialog.value = false
    applicationForm.value = { candidateId: '', requisitionId: '' }
    ElMessage.success('投递已创建')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

function openFeedback(interview: RecruitmentInterview): void {
  activeInterview.value = interview
  feedbackForm.value = { recommendation: 'hire', feedback: '', evidence: '' }
  feedbackDialog.value = true
}

async function submitInterviewFeedback(): Promise<void> {
  if (!activeInterview.value) return
  saving.value = true
  try {
    await recruitmentApi.submitInterviewFeedback(tenantId.value, activeInterview.value.interviewId, {
      recommendation: feedbackForm.value.recommendation,
      feedback: feedbackForm.value.feedback,
      evidence: feedbackForm.value.evidence || undefined,
    })
    feedbackDialog.value = false
    ElMessage.success('面试评价已提交')
    await loadDetail()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

function openApplication(item: RecruitmentApplication): void {
  activeApplication.value = item
  offers.value = []
  interviews.value = []
  void loadDetail()
}

async function loadDetail(): Promise<void> {
  const applicationId = activeApplication.value?.applicationId
  const currentTenant = tenantId.value
  if (!applicationId || !currentTenant) return
  try {
    const [interviewResult, offerResult] = await Promise.all([
      recruitmentApi.listInterviews(currentTenant, applicationId),
      recruitmentApi.listOffers(currentTenant, applicationId),
    ])
    if (tenantId.value === currentTenant && activeApplication.value?.applicationId === applicationId) {
      interviews.value = interviewResult.items
      offers.value = offerResult.items
    }
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

async function scheduleInterview(): Promise<void> {
  if (!activeApplication.value) return
  saving.value = true
  try {
    await recruitmentApi.scheduleInterview(tenantId.value, activeApplication.value.applicationId, {
      round: Number(interviewForm.value.round) || 1,
      type: interviewForm.value.type,
      startAt: interviewForm.value.startAt,
      endAt: interviewForm.value.endAt,
    })
    interviewDialog.value = false
    ElMessage.success('面试已安排')
    await loadDetail()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

async function createOfferForApplication(): Promise<void> {
  const appId = activeApplication.value?.applicationId
  const currentTenant = tenantId.value
  if (!appId || !canWriteCandidate.value || saving.value) return
  saving.value = true
  try {
    const offer = await recruitmentApi.createOffer(currentTenant, appId, {
      compensation: offerForm.value.compensation,
      currency: offerForm.value.currency,
      expiresAt: offerForm.value.expiresAt,
    })
    if (tenantId.value === currentTenant && activeApplication.value?.applicationId === appId) {
      offers.value = [...offers.value, offer]
    }
    offerDialog.value = false
    ElMessage.success('Offer 草稿已创建，请先提交审批')
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

async function submitOfferForApproval(offer: JobOffer): Promise<void> {
  if (saving.value) return
  saving.value = true
  try {
    const updated = await recruitmentApi.submitOffer(tenantId.value, offer.offerId)
    offers.value = offers.value.map((item) => (item.offerId === updated.offerId ? updated : item))
    ElMessage.success('Offer 已提交审批，获批后才能发放')
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  } finally {
    saving.value = false
  }
}

async function issueOffer(offer: JobOffer): Promise<void> {
  try {
    const updated = await recruitmentApi.issueOffer(tenantId.value, offer.offerId)
    offers.value = offers.value.map((item) => (item.offerId === updated.offerId ? updated : item))
    ElMessage.success('Offer 已发放')
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

async function respondOffer(offer: JobOffer, accepted: boolean): Promise<void> {
  // 拒绝 Offer 会终止该候选人的招聘流程且不可撤回,先确认。
  if (!accepted) {
    try {
      await ElMessageBox.confirm('拒绝后该候选人的招聘流程将终止,且不可撤回。确认拒绝?', '拒绝 Offer', {
        type: 'warning',
        confirmButtonText: '拒绝',
        cancelButtonText: '取消',
      })
    } catch {
      return
    }
  }
  try {
    const updated = await recruitmentApi.respondOffer(tenantId.value, offer.offerId, accepted)
    offers.value = offers.value.map((item) => (item.offerId === updated.offerId ? updated : item))
    ElMessage.success(accepted ? '已登记候选人接受 Offer，入职单据将在后台生成' : '候选人已拒绝 Offer')
    await load()
  } catch (error) {
    ElMessage.error(toApiError(error).detail)
  }
}

onMounted(() => {
  wideQuery = window.matchMedia('(min-width: 1280px)')
  wide.value = wideQuery.matches
  wideQuery.addEventListener('change', handleWideChange)
  void load()
  void loadOrgOptions()
})

onBeforeUnmount(() => {
  wideQuery?.removeEventListener('change', handleWideChange)
})
</script>

<template>
  <div class="recruitment-view">
    <PageHeader title="招聘" description="招聘需求、候选人与申请流转">
      <template #actions>
        <el-button size="small" @click="candidateDialog = true">登记候选人</el-button>
        <el-button size="small" :disabled="candidates.length === 0 || requisitions.length === 0" @click="applicationDialog = true">发起投递</el-button>
        <el-button size="small" type="primary" @click="requisitionDialog = true">新建招聘需求</el-button>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />
    <template v-else>
      <el-tabs v-model="activeTab" class="recruitment-tabs">
      <el-tab-pane :label="'招聘需求 ' + requisitions.length" name="requisitions">
      <section class="flat-section">
        <EmptyState v-if="requisitions.length === 0" title="还没有招聘需求" description="创建需求并提交后会自动发布岗位。" />
        <el-table v-else :data="requisitions" size="small">
          <el-table-column prop="requisitionNo" label="需求编号" min-width="160" />
          <el-table-column prop="departmentName" label="部门" min-width="140" />
          <el-table-column prop="headcount" label="人数" min-width="80" />
          <el-table-column prop="salaryRange" label="薪资范围" min-width="160" />
          <el-table-column label="状态" width="120">
            <template #default="{ row }"><StatusTag :meta="metaOf(RECRUITMENT_STATUS_META, row.status)" size="small" /></template>
          </el-table-column>
          <el-table-column label="操作" width="120">
            <template #default="{ row }">
              <el-button v-if="row.allowedActions.includes('submit')" link type="primary" @click="submitRequisition(row)">提交</el-button>
            </template>
          </el-table-column>
        </el-table>
      </section>

      </el-tab-pane>

      <el-tab-pane :label="'候选人 ' + candidates.length" name="candidates">
      <section class="flat-section">
        <EmptyState v-if="candidates.length === 0" title="暂无候选人" description="登记候选人后可发起投递。" />
        <el-table v-else :data="candidates" size="small">
          <el-table-column prop="fullName" label="姓名" min-width="120" />
          <el-table-column prop="currentCompany" label="当前公司" min-width="160" />
          <el-table-column prop="currentTitle" label="当前职位" min-width="140" />
          <el-table-column prop="sourceCode" label="来源" min-width="100" />
          <el-table-column label="状态" width="120">
            <template #default="{ row }"><StatusTag :meta="metaOf(RECRUITMENT_STATUS_META, row.status)" size="small" /></template>
          </el-table-column>
          <el-table-column label="附件" width="100">
            <template #default="{ row }">
              <el-button link type="primary" @click="candidateForResume = row">私有简历</el-button>
            </template>
          </el-table-column>
        </el-table>
      </section>

      </el-tab-pane>

      <el-tab-pane :label="'申请 ' + applications.length" name="applications">
      <div class="applications-layout">
      <section class="flat-section">
        <EmptyState v-if="applications.length === 0" title="暂无申请" description="在候选人详情发起投递后出现在这里。" />
        <el-table
          v-else
          :data="applications"
          size="small"
          :row-class-name="rowClassName"
          @row-click="selectApplication"
        >
          <el-table-column prop="applicationNo" label="申请编号" min-width="160" />
          <el-table-column prop="candidateName" label="候选人" min-width="140" />
          <el-table-column label="阶段" min-width="120">
            <template #default="{ row }">{{ stageLabel(row.stage) }}</template>
          </el-table-column>
          <el-table-column label="状态" width="120">
            <template #default="{ row }"><StatusTag :meta="metaOf(RECRUITMENT_STATUS_META, row.status)" size="small" /></template>
          </el-table-column>
          <el-table-column label="操作" min-width="240">
            <template #default="{ row }">
              <el-button link type="primary" @click="openApplication(row)">详情</el-button>
              <el-button
                v-for="target in advanceTargets(row)"
                :key="target"
                link
                :type="target === 'rejected' ? 'danger' : 'primary'"
                @click="advanceApplicationTo(row, target)"
              >
                {{ target === 'rejected' ? '拒绝' : '转到' + stageLabel(target) }}
              </el-button>
            </template>
          </el-table-column>
        </el-table>
      </section>

      <aside v-if="wide" class="application-detail">
        <template v-if="selectedApplication">
          <h2>{{ selectedApplication.candidateName }}</h2>
          <p class="application-detail__meta">{{ selectedApplication.applicationNo }} · {{ stageLabel(selectedApplication.stage) }}</p>
          <dl>
            <div><dt>阶段</dt><dd>{{ stageLabel(selectedApplication.stage) }}</dd></div>
            <div><dt>状态</dt><dd><StatusTag :meta="metaOf(RECRUITMENT_STATUS_META, selectedApplication.status)" size="small" /></dd></div>
            <div><dt>投递时间</dt><dd>{{ formatDateTime(selectedApplication.appliedAt) }}</dd></div>
          </dl>
          <div class="application-detail__actions">
            <el-button type="primary" @click="openApplication(selectedApplication)">打开完整详情</el-button>
            <el-button
              v-for="target in advanceTargets(selectedApplication)"
              :key="target"
              :type="target === 'rejected' ? 'danger' : 'default'"
              :plain="target === 'rejected'"
              @click="advanceApplicationTo(selectedApplication, target)"
            >
              {{ target === 'rejected' ? '拒绝' : '转到' + stageLabel(target) }}
            </el-button>
          </div>
        </template>
        <p v-else class="application-detail__empty">选择左侧一条申请查看摘要。</p>
      </aside>
      </div>
      </el-tab-pane>
      </el-tabs>

      <el-dialog v-model="requisitionDialog" title="新建招聘需求" width="480px">
        <el-form label-width="96px">
          <el-form-item label="部门">
            <el-select v-model="requisitionForm.departmentId" placeholder="选择用人部门" filterable style="width: 100%">
              <el-option v-for="item in departments" :key="item.departmentId" :label="item.name" :value="item.departmentId" />
            </el-select>
          </el-form-item>
          <el-form-item label="岗位">
            <el-select v-model="requisitionForm.positionId" placeholder="可选，选择招聘岗位" clearable filterable style="width: 100%">
              <el-option v-for="item in positions" :key="item.positionId" :label="item.title" :value="item.positionId" />
            </el-select>
          </el-form-item>
          <el-form-item label="招聘人数"><el-input-number v-model="requisitionForm.headcount" :min="1" :max="100" /></el-form-item>
          <el-form-item label="期望到岗"><el-date-picker v-model="requisitionForm.targetStartOn" type="date" value-format="YYYY-MM-DD" /></el-form-item>
          <el-form-item label="薪资下限"><el-input v-model="requisitionForm.salaryMin" /></el-form-item>
          <el-form-item label="薪资上限"><el-input v-model="requisitionForm.salaryMax" /></el-form-item>
          <el-form-item label="岗位要求"><el-input v-model="requisitionForm.requirements" type="textarea" :rows="2" /></el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="requisitionDialog = false">取消</el-button>
          <el-button type="primary" :loading="saving" @click="createRequisition">创建</el-button>
        </template>
      </el-dialog>

      <el-dialog v-model="candidateDialog" title="登记候选人" width="480px">
        <el-form label-width="96px">
          <el-form-item label="姓名"><el-input v-model="candidateForm.fullName" /></el-form-item>
          <el-form-item label="手机号"><el-input v-model="candidateForm.phone" /></el-form-item>
          <el-form-item label="邮箱"><el-input v-model="candidateForm.email" /></el-form-item>
          <el-form-item label="当前公司"><el-input v-model="candidateForm.currentCompany" /></el-form-item>
          <el-form-item label="当前职位"><el-input v-model="candidateForm.currentTitle" /></el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="candidateDialog = false">取消</el-button>
          <el-button type="primary" :loading="saving" @click="createCandidate">登记</el-button>
        </template>
      </el-dialog>

      <el-dialog v-model="interviewDialog" title="安排面试" width="480px">
        <el-form label-width="96px">
          <el-form-item label="轮次"><el-input-number v-model="interviewForm.round" :min="1" :max="9" /></el-form-item>
          <el-form-item label="类型">
            <el-select v-model="interviewForm.type">
              <el-option label="电话" value="phone" />
              <el-option label="视频" value="video" />
              <el-option label="现场" value="onsite" />
            </el-select>
          </el-form-item>
          <el-form-item label="开始时间"><el-date-picker v-model="interviewForm.startAt" type="datetime" value-format="YYYY-MM-DDTHH:mm:ssZ" /></el-form-item>
          <el-form-item label="结束时间"><el-date-picker v-model="interviewForm.endAt" type="datetime" value-format="YYYY-MM-DDTHH:mm:ssZ" /></el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="interviewDialog = false">取消</el-button>
          <el-button type="primary" :loading="saving" @click="scheduleInterview">安排</el-button>
        </template>
      </el-dialog>

      <el-dialog v-model="offerDialog" title="发起 Offer" width="480px">
        <el-form label-width="96px">
          <el-form-item label="薪资"><el-input v-model="offerForm.compensation" placeholder="25000" /></el-form-item>
          <el-form-item label="币种"><el-input v-model="offerForm.currency" /></el-form-item>
          <el-form-item label="到期日"><el-date-picker v-model="offerForm.expiresAt" type="date" value-format="YYYY-MM-DD" /></el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="offerDialog = false">取消</el-button>
          <el-button type="primary" :loading="saving" @click="createOfferForApplication">创建</el-button>
        </template>
      </el-dialog>

      <el-dialog v-model="applicationDialog" title="发起投递" width="480px">
        <el-form label-width="96px">
          <el-form-item label="候选人">
            <el-select v-model="applicationForm.candidateId" placeholder="选择候选人" filterable>
              <el-option v-for="item in candidates" :key="item.candidateId" :label="item.fullName" :value="item.candidateId" />
            </el-select>
          </el-form-item>
          <el-form-item label="招聘需求">
            <el-select v-model="applicationForm.requisitionId" placeholder="选择已开放的招聘需求" filterable>
              <el-option
                v-for="item in requisitions"
                :key="item.requisitionId"
                :label="item.requisitionNo + ' · ' + item.departmentName"
                :value="item.requisitionId"
                :disabled="item.status !== 'open'"
              />
            </el-select>
          </el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="applicationDialog = false">取消</el-button>
          <el-button
            type="primary"
            :loading="saving"
            :disabled="!applicationForm.candidateId || !applicationForm.requisitionId"
            @click="createApplicationForCandidate"
          >
            创建
          </el-button>
        </template>
      </el-dialog>

      <el-dialog v-model="feedbackDialog" title="面试评价" width="520px">
        <el-form label-width="96px">
          <el-form-item label="评价结论">
            <el-select v-model="feedbackForm.recommendation">
              <el-option label="强烈推荐" value="strong_hire" />
              <el-option label="推荐" value="hire" />
              <el-option label="不推荐" value="no_hire" />
              <el-option label="强烈不推荐" value="strong_no_hire" />
            </el-select>
          </el-form-item>
          <el-form-item label="评价内容">
            <el-input v-model="feedbackForm.feedback" type="textarea" :rows="4" placeholder="记录评价要点" />
          </el-form-item>
          <el-form-item label="依据">
            <el-input v-model="feedbackForm.evidence" type="textarea" :rows="2" placeholder="可引用的具体表现或题目" />
          </el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="feedbackDialog = false">取消</el-button>
          <el-button type="primary" :loading="saving" :disabled="!feedbackForm.feedback.trim()" @click="submitInterviewFeedback">
            提交评价
          </el-button>
        </template>
      </el-dialog>

      <el-drawer :model-value="activeApplication !== null" title="申请详情" size="480px" @close="activeApplication = null">
        <template v-if="activeApplication">
          <p class="recruitment-view__meta">
            申请 {{ activeApplication.applicationNo }} · {{ activeApplication.candidateName }} · 当前阶段 {{ stageLabel(activeApplication.stage) }}
          </p>
          <div class="recruitment-view__actions">
            <el-button size="small" @click="interviewDialog = true">安排面试</el-button>
            <el-button v-if="canWriteCandidate" size="small" type="primary" @click="offerDialog = true">创建 Offer 草稿</el-button>
            <el-button
              v-for="target in advanceTargets(activeApplication)"
              :key="target"
              size="small"
              :type="target === 'rejected' ? 'danger' : 'default'"
              @click="advanceApplicationTo(activeApplication, target)"
            >
              {{ target === 'rejected' ? '拒绝申请' : '转到' + stageLabel(target) }}
            </el-button>
          </div>
          <el-divider>面试</el-divider>
          <EmptyState v-if="interviews.length === 0" title="暂无面试" description="安排面试后显示在这里。" />
          <el-table v-else :data="interviews" size="small">
            <el-table-column prop="round" label="轮次" width="70" />
            <el-table-column prop="type" label="类型" width="90" />
            <el-table-column label="状态" width="120">
              <template #default="{ row }"><StatusTag :meta="metaOf(RECRUITMENT_STATUS_META, row.status)" size="small" /></template>
            </el-table-column>
            <el-table-column label="反馈数" width="90">
              <template #default="{ row }">{{ row.feedback.length }}</template>
            </el-table-column>
            <el-table-column label="操作" width="90">
              <template #default="{ row }">
                <el-button link type="primary" @click="openFeedback(row)">评价</el-button>
              </template>
            </el-table-column>
          </el-table>
          <el-divider>Offer</el-divider>
          <el-button text @click="loadDetail">刷新审批状态</el-button>
          <EmptyState v-if="offers.length === 0" title="暂无 Offer" description="创建草稿、提交审批并发放后，可记录候选人答复。" />
          <el-table v-else :data="offers" size="small">
            <el-table-column prop="offerNo" label="编号" width="140" />
            <el-table-column label="状态" width="110">
              <template #default="{ row }"><StatusTag :meta="metaOf(RECRUITMENT_OFFER_STATUS_META, row.status)" size="small" /></template>
            </el-table-column>
            <el-table-column prop="compensation" label="薪资" width="110" />
            <el-table-column label="操作" min-width="210">
              <template #default="{ row }">
                <el-button v-if="canWriteCandidate && row.allowedActions.includes('submit')" link type="primary" :disabled="saving" @click="submitOfferForApproval(row)">提交审批</el-button>
                <router-link v-if="row.workflowInstanceId && session.can('workflow.instance.read')" :to="{ name: 'workflow-instance', params: { tenantId, instanceId: row.workflowInstanceId } }">查看审批</router-link>
                <el-button v-if="canWriteCandidate && row.allowedActions.includes('issue')" link type="primary" @click="issueOffer(row)">发放</el-button>
                <el-button v-if="canWriteCandidate && row.allowedActions.includes('respond')" link type="success" @click="respondOffer(row, true)">接受</el-button>
                <el-button v-if="canWriteCandidate && row.allowedActions.includes('respond')" link type="danger" @click="respondOffer(row, false)">拒绝</el-button>
              </template>
            </el-table-column>
          </el-table>
        </template>
      </el-drawer>
      <CandidateResumeDialog v-if="candidateForResume" :key="`${tenantId}:${candidateForResume.candidateId}`" :tenant-id="tenantId" :candidate="candidateForResume" :can-write="canWriteCandidate" @close="candidateForResume = null" />
    </template>
  </div>
</template>

<style scoped>
.applications-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 20px;
  align-items: start;
}

@media (min-width: 1280px) {
  .applications-layout {
    grid-template-columns: minmax(0, 1fr) 320px;
  }
}

:deep(.el-table__row) {
  cursor: pointer;
}

:deep(.el-table__row.is-selected) {
  background: var(--ui-accent-soft);
  box-shadow: inset 2px 0 0 var(--ui-accent);
}

.application-detail {
  position: sticky;
  top: 112px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 16px;
  background: var(--ui-surface);
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-radius);
}

.application-detail h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
}

.application-detail__meta {
  margin: 0;
  color: var(--ui-ink-soft);
  font-size: 11.5px;
}

.application-detail dl {
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-top: 10px;
  border-top: 1px solid var(--ui-line);
}

.application-detail dl div {
  display: flex;
  justify-content: space-between;
  gap: 12px;
}

.application-detail dt {
  color: var(--ui-ink-soft);
  font-size: 12.5px;
}

.application-detail dd {
  margin: 0;
  font-size: 12.5px;
}

.application-detail__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding-top: 6px;
}

.application-detail__empty {
  margin: 0;
  color: var(--ui-ink-faint);
  font-size: 12.5px;
  line-height: 1.7;
}

.recruitment-tabs :deep(.el-tabs__header) {
  margin-bottom: 12px;
}

.recruitment-tabs :deep(.el-tabs__item) {
  font-size: 14px;
}

.recruitment-view__actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.recruitment-view__actions .el-button {
  margin-left: 0;
}
</style>
