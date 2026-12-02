<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import * as orgApi from '@/api/org'
import * as attendanceApi from '@/api/attendance'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import StatusTag from '@/components/StatusTag.vue'
import { toApiError } from '@/utils/apiError'
import { metaOf, ORGANIZATION_STATUS_META } from '@/utils/status'
import type { ApiError } from '@/utils/apiError'
import type { JobLevel, LeaveTypeConfig, LegalEntity } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const activeTab = ref('entities')

const entities = ref<LegalEntity[]>([])
const jobLevels = ref<JobLevel[]>([])
const leaveTypes = ref<LeaveTypeConfig[]>([])
const loading = ref(false)
const localError = ref<ApiError | null>(null)

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const [entityResult, levelResult, leaveResult] = await Promise.all([
      orgApi.listLegalEntities(tenantId.value),
      orgApi.listJobLevels(tenantId.value),
      attendanceApi.listLeaveTypes(tenantId.value),
    ])
    entities.value = entityResult.items
    jobLevels.value = levelResult.items
    leaveTypes.value = leaveResult.items
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

async function addEntity(): Promise<void> {
  const { value } = await ElMessageBox.prompt('请输入法人主体名称', '新增法人主体', { inputPlaceholder: '如：星海科技（上海）有限公司' })
  const name = String(value ?? '').trim()
  if (!name) return
  const code = 'LE' + String(Date.now()).slice(-6)
  try {
    await orgApi.createLegalEntity(tenantId.value, { code, name })
    ElMessage.success('已新增法人主体')
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  }
}

async function disableEntity(entity: LegalEntity): Promise<void> {
  // 停用法人主体会影响挂靠其上的用工关系,属于不可轻触的业务操作,先确认。
  try {
    await ElMessageBox.confirm(
      `停用后「${entity.name}」将不能再用于新建用工关系,已有关系不受影响。确认停用?`,
      '停用法人主体',
      { type: 'warning', confirmButtonText: '停用', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  try {
    await orgApi.updateLegalEntity(tenantId.value, entity.id, { status: 'inactive' })
    ElMessage.success('已停用')
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  }
}

async function addJobLevel(): Promise<void> {
  const { value } = await ElMessageBox.prompt('请输入职级名称', '新增职级', { inputPlaceholder: '如：P6' })
  const name = String(value ?? '').trim()
  if (!name) return
  const code = 'JL' + String(Date.now()).slice(-6)
  try {
    await orgApi.createJobLevel(tenantId.value, { code, name, rankOrder: jobLevels.value.length + 1 })
    ElMessage.success('已新增职级')
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  }
}

async function editJobLevel(row: JobLevel): Promise<void> {
  const { value } = await ElMessageBox.prompt('修改职级名称', '编辑职级 ' + row.code, {
    inputValue: row.name,
    inputPlaceholder: '职级名称',
  })
  const name = String(value ?? '').trim()
  if (!name || name === row.name) return
  try {
    await orgApi.updateJobLevel(tenantId.value, row.id, { name })
    ElMessage.success('职级已更新')
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  }
}

async function disableJobLevel(row: JobLevel): Promise<void> {
  try {
    await ElMessageBox.confirm('停用后新任职不能再选择该职级，已有任职不受影响。确认停用？', '停用职级', {
      type: 'warning',
      confirmButtonText: '停用',
      cancelButtonText: '取消',
    })
    await orgApi.updateJobLevel(tenantId.value, row.id, { status: 'inactive' })
    ElMessage.success('已停用')
    await load()
  } catch (error) {
    if (error === 'cancel' || error === 'close') return
    localError.value = toApiError(error)
  }
}

async function addLeaveType(): Promise<void> {
  const { value } = await ElMessageBox.prompt('请输入假期类型名称', '新增假期类型', { inputPlaceholder: '如：调休' })
  const name = String(value ?? '').trim()
  if (!name) return
  const code = 'lt' + String(Date.now()).slice(-6)
  try {
    await attendanceApi.createLeaveType(tenantId.value, { code, name, unitCode: 'day', paid: true })
    ElMessage.success('已新增假期类型')
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  }
}

onMounted(load)
</script>

<template>
  <div class="org-settings-view">
    <PageHeader title="组织基础配置" description="维护法人主体、职级与假期类型；这些配置是员工入职与假勤流程的前提。">
      <template #actions>
        <el-button size="small" @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <el-tabs v-else v-model="activeTab">
      <el-tab-pane label="法人主体" name="entities">
        <el-card shadow="never">
          <template #header>
            <div class="org-settings-view__header">
              <span>法人主体</span>
              <el-button size="small" type="primary" @click="addEntity">新增</el-button>
            </div>
          </template>
          <EmptyState v-if="entities.length === 0" title="暂无法人主体" description="员工用工关系必须挂在法人主体下。" />
          <el-table v-else :data="entities" size="small">
            <el-table-column prop="code" label="编码" width="180" />
            <el-table-column prop="name" label="名称" />
            <el-table-column label="状态" width="120">
              <template #default="{ row }"><StatusTag :meta="metaOf(ORGANIZATION_STATUS_META, row.status)" size="small" /></template>
            </el-table-column>
            <el-table-column label="操作" width="120">
              <template #default="{ row }">
                <el-button v-if="row.status === 'active'" text type="danger" size="small" @click="disableEntity(row)">停用</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="职级" name="levels">
        <el-card shadow="never">
          <template #header>
            <div class="org-settings-view__header">
              <span>职级</span>
              <el-button size="small" type="primary" @click="addJobLevel">新增</el-button>
            </div>
          </template>
          <EmptyState v-if="jobLevels.length === 0" title="暂无职级" description="职级用于薪酬带宽与任职关系配置。" />
          <el-table v-else :data="jobLevels" size="small">
            <el-table-column prop="code" label="编码" width="180" />
            <el-table-column prop="name" label="名称" />
            <el-table-column prop="rankOrder" label="排序" width="100" />
            <el-table-column label="状态" width="120">
              <template #default="{ row }"><StatusTag :meta="metaOf(ORGANIZATION_STATUS_META, row.status)" size="small" /></template>
            </el-table-column>
            <el-table-column label="操作" width="130">
              <template #default="{ row }">
                <el-button link type="primary" @click="editJobLevel(row)">编辑</el-button>
                <el-button v-if="row.status === 'active'" link type="danger" @click="disableJobLevel(row)">停用</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="假期类型" name="leave">
        <el-card shadow="never">
          <template #header>
            <div class="org-settings-view__header">
              <span>假期类型</span>
              <el-button size="small" type="primary" @click="addLeaveType">新增</el-button>
            </div>
          </template>
          <EmptyState v-if="leaveTypes.length === 0" title="暂无假期类型" description="请假申请需要选择假期类型。" />
          <el-table v-else :data="leaveTypes" size="small">
            <el-table-column prop="code" label="编码" width="160" />
            <el-table-column prop="name" label="名称" />
            <el-table-column prop="unitCode" label="单位" width="100" />
            <el-table-column label="带薪" width="100">
              <template #default="{ row }">{{ row.paid ? '是' : '否' }}</template>
            </el-table-column>
            <el-table-column label="状态" width="120">
              <template #default="{ row }"><StatusTag :meta="metaOf(ORGANIZATION_STATUS_META, row.status)" size="small" /></template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<style scoped>
.org-settings-view__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
</style>
