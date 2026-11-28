<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import * as platformApi from '@/api/platform'
import * as billingApi from '@/api/billing'
import { ElMessage } from 'element-plus'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate } from '@/utils/format'
import { PLATFORM_TENANT_STATUS_META, metaOf } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { PlatformTenant } from '@/api/types'
import type { BillingPlan } from '@/api/billing'

const router = useRouter()
const tenants = ref<PlatformTenant[]>([])
const loading = ref(false)
const error = ref<ApiError | null>(null)

const summary = computed(() => ({
  total: tenants.value.length,
  active: tenants.value.filter((item) => item.status === 'active').length,
  trial: tenants.value.filter((item) => item.status === 'trial').length,
  suspended: tenants.value.filter((item) => item.status === 'suspended').length,
}))

// ---- 套餐与订阅 ----
const activeTab = ref('tenants')
const plans = ref<BillingPlan[]>([])
const plansLoading = ref(false)
const planDialog = ref(false)
const planSaving = ref(false)
const editingPlan = ref<BillingPlan | null>(null)
const planForm = ref({ code: '', name: '', description: '', monthlyPriceCents: 0, seatQuota: 0, aiTokenQuota: 0 })
const subscriptionDialog = ref(false)
const subscriptionTarget = ref<PlatformTenant | null>(null)
const subscriptionForm = ref({ planId: '', startsOn: '', endsOn: '', seatCount: 0 })

async function loadPlans(): Promise<void> {
  plansLoading.value = true
  try {
    plans.value = (await billingApi.listBillingPlans()).items
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    plansLoading.value = false
  }
}

function openPlanDialog(plan?: BillingPlan): void {
  editingPlan.value = plan ?? null
  planForm.value = plan
    ? {
        code: plan.planCode,
        name: plan.name,
        description: plan.description ?? '',
        monthlyPriceCents: plan.monthlyPriceCents,
        seatQuota: plan.seatQuota ?? 0,
        aiTokenQuota: plan.aiTokenQuota ?? 0,
      }
    : { code: '', name: '', description: '', monthlyPriceCents: 0, seatQuota: 0, aiTokenQuota: 0 }
  planDialog.value = true
}

async function savePlan(): Promise<void> {
  planSaving.value = true
  try {
    if (editingPlan.value) {
      await billingApi.updateBillingPlan(editingPlan.value.planId, {
        name: planForm.value.name,
        description: planForm.value.description,
        monthlyPriceCents: planForm.value.monthlyPriceCents,
        seatQuota: planForm.value.seatQuota || undefined,
        aiTokenQuota: planForm.value.aiTokenQuota || undefined,
      })
      ElMessage.success('套餐已更新')
    } else {
      await billingApi.createBillingPlan({
        code: planForm.value.code,
        name: planForm.value.name,
        description: planForm.value.description,
        monthlyPriceCents: planForm.value.monthlyPriceCents,
        seatQuota: planForm.value.seatQuota || undefined,
        aiTokenQuota: planForm.value.aiTokenQuota || undefined,
      })
      ElMessage.success('套餐已创建')
    }
    planDialog.value = false
    await loadPlans()
  } catch (caught) {
    ElMessage.error(toApiError(caught).detail)
  } finally {
    planSaving.value = false
  }
}

async function disablePlan(plan: BillingPlan): Promise<void> {
  try {
    await billingApi.updateBillingPlan(plan.planId, { status: plan.status === 'active' ? 'inactive' : 'active' })
    ElMessage.success(plan.status === 'active' ? '套餐已停用' : '套餐已启用')
    await loadPlans()
  } catch (caught) {
    ElMessage.error(toApiError(caught).detail)
  }
}

function openSubscription(tenant: PlatformTenant): void {
  subscriptionTarget.value = tenant
  subscriptionForm.value = { planId: plans.value[0]?.planId ?? '', startsOn: '', endsOn: '', seatCount: tenant.memberCount }
  subscriptionDialog.value = true
}

async function assignSubscription(): Promise<void> {
  if (!subscriptionTarget.value) return
  planSaving.value = true
  try {
    await billingApi.assignTenantSubscription(subscriptionTarget.value.tenantId, {
      planId: subscriptionForm.value.planId,
      startsOn: subscriptionForm.value.startsOn || undefined,
      endsOn: subscriptionForm.value.endsOn || undefined,
      seatCount: subscriptionForm.value.seatCount || undefined,
    })
    subscriptionDialog.value = false
    ElMessage.success('订阅已设置')
    await load()
  } catch (caught) {
    ElMessage.error(toApiError(caught).detail)
  } finally {
    planSaving.value = false
  }
}

function switchTab(tab: string): void {
  if (tab === 'plans' && plans.value.length === 0) void loadPlans()
}

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const response = await platformApi.listPlatformTenants()
    tenants.value = response.items
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

function openUsage(tenantId: string): void {
  void router.push({ name: 'platform-usage', query: { tenantId } })
}

onMounted(load)
</script>

<template>
  <div class="page">
    <PageHeader title="租户" description="平台身份查看租户状态、套餐与基础资源用量；平台身份没有企业人事权限。">
      <template #actions>
        <el-button @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <div class="summary-cards">
      <div class="card stat"><span class="muted small">租户总数</span><strong>{{ summary.total }}</strong></div>
      <div class="card stat"><span class="muted small">正常</span><strong>{{ summary.active }}</strong></div>
      <div class="card stat"><span class="muted small">试用中</span><strong>{{ summary.trial }}</strong></div>
      <div class="card stat"><span class="muted small">已暂停</span><strong>{{ summary.suspended }}</strong></div>
    </div>

    <ErrorNotice :error="error" :on-retry="load" />

    <el-tabs v-model="activeTab" @tab-change="switchTab">
      <el-tab-pane label="租户" name="tenants">
    <div class="card">
      <div class="table-scroll">
        <el-table :data="tenants" v-loading="loading" size="small" row-key="tenantId">
          <el-table-column prop="name" label="企业" min-width="160" />
          <el-table-column prop="plan" label="套餐" min-width="150" />
          <el-table-column label="状态" width="120">
            <template #default="{ row }"><StatusTag :meta="metaOf(PLATFORM_TENANT_STATUS_META, row.status)" /></template>
          </el-table-column>
          <el-table-column label="成员 / 员工" width="130">
            <template #default="{ row }">{{ row.memberCount }} / {{ row.employeeCount }}</template>
          </el-table-column>
          <el-table-column label="创建时间" width="120">
            <template #default="{ row }">{{ formatDate(row.createdAt) }}</template>
          </el-table-column>
          <el-table-column label="试用到期" width="120">
            <template #default="{ row }">{{ row.trialEndsOn ? formatDate(row.trialEndsOn) : '—' }}</template>
          </el-table-column>
          <el-table-column label="操作" width="180" fixed="right">
            <template #default="{ row }">
              <el-button text size="small" type="primary" @click="openUsage(row.tenantId)">查看用量</el-button>
              <el-button text size="small" @click="openSubscription(row)">设置订阅</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>
      </el-tab-pane>

      <el-tab-pane label="套餐" name="plans">
        <div class="card">
          <div class="toolbar">
            <el-button size="small" type="primary" @click="openPlanDialog()">新建套餐</el-button>
            <el-button size="small" @click="loadPlans">刷新</el-button>
          </div>
          <EmptyState v-if="!plansLoading && plans.length === 0" title="暂无套餐" description="创建套餐后可为租户设置订阅。" />
          <el-table v-else :data="plans" v-loading="plansLoading" size="small">
            <el-table-column prop="planCode" label="代码" width="140" />
            <el-table-column prop="name" label="名称" min-width="140" />
            <el-table-column label="月费(元)" width="110">
              <template #default="{ row }">{{ (row.monthlyPriceCents / 100).toFixed(2) }}</template>
            </el-table-column>
            <el-table-column prop="seatQuota" label="席位数" width="100" />
            <el-table-column prop="aiTokenQuota" label="AI 额度" width="120" />
            <el-table-column prop="status" label="状态" width="100" />
            <el-table-column label="操作" width="130">
              <template #default="{ row }">
                <el-button link type="primary" @click="openPlanDialog(row)">编辑</el-button>
                <el-button link :type="row.status === 'active' ? 'danger' : 'success'" @click="disablePlan(row)">
                  {{ row.status === 'active' ? '停用' : '启用' }}
                </el-button>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="planDialog" :title="editingPlan ? '编辑套餐' : '新建套餐'" width="520px">
      <el-form label-width="110px">
        <el-form-item label="套餐代码">
          <el-input v-model="planForm.code" :disabled="!!editingPlan" placeholder="如 pro" />
        </el-form-item>
        <el-form-item label="名称"><el-input v-model="planForm.name" /></el-form-item>
        <el-form-item label="说明"><el-input v-model="planForm.description" type="textarea" :rows="2" /></el-form-item>
        <el-form-item label="月费(分)">
          <el-input-number v-model="planForm.monthlyPriceCents" :min="0" :step="1000" />
        </el-form-item>
        <el-form-item label="席位数">
          <el-input-number v-model="planForm.seatQuota" :min="0" />
        </el-form-item>
        <el-form-item label="AI 额度">
          <el-input-number v-model="planForm.aiTokenQuota" :min="0" :step="1000" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="planDialog = false">取消</el-button>
        <el-button type="primary" :loading="planSaving" :disabled="!planForm.name || (!editingPlan && !planForm.code)" @click="savePlan">
          保存
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="subscriptionDialog" title="设置租户订阅" width="480px">
      <el-form label-width="110px">
        <el-form-item label="租户">{{ subscriptionTarget?.name }}</el-form-item>
        <el-form-item label="套餐">
          <el-select v-model="subscriptionForm.planId" placeholder="选择套餐">
            <el-option
              v-for="plan in plans"
              :key="plan.planId"
              :label="plan.name + ' · ' + (plan.monthlyPriceCents / 100).toFixed(2) + ' 元/月'"
              :value="plan.planId"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="开始日期">
          <el-date-picker v-model="subscriptionForm.startsOn" type="date" value-format="YYYY-MM-DD" placeholder="默认今天" />
        </el-form-item>
        <el-form-item label="结束日期">
          <el-date-picker v-model="subscriptionForm.endsOn" type="date" value-format="YYYY-MM-DD" placeholder="默认一年后" />
        </el-form-item>
        <el-form-item label="席位">
          <el-input-number v-model="subscriptionForm.seatCount" :min="0" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="subscriptionDialog = false">取消</el-button>
        <el-button type="primary" :loading="planSaving" :disabled="!subscriptionForm.planId" @click="assignSubscription">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.summary-cards {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  gap: 12px;
}

.stat {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.stat strong {
  font-size: 22px;
}

.toolbar {
  display: flex;
  gap: 8px;
  margin-bottom: 12px;
}
</style>