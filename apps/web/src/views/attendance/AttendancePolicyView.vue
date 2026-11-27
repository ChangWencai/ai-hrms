<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as attendanceApi from '@/api/attendance'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import type { AttendancePolicy } from '@/api/types'

const route = useRoute()
const tenantId = computed(() => String(route.params.tenantId ?? ''))
const policies = ref<AttendancePolicy[]>([])
const loading = ref(false)
const publishing = ref(false)
const localError = ref<ApiError | null>(null)

/** 发布新版本的编辑状态 */
const editing = ref(false)
const form = ref({ workStart: '09:00', workEnd: '18:00', timezone: 'Asia/Shanghai', effectiveFrom: '' })

async function load(): Promise<void> {
  if (!tenantId.value) return
  loading.value = true
  localError.value = null
  try {
    const result = await attendanceApi.listAttendancePolicies(tenantId.value)
    policies.value = result.items
    const current = result.items[0]?.currentVersion
    if (current) {
      form.value.workStart = current.rules.workStart
      form.value.workEnd = current.rules.workEnd
      form.value.timezone = current.rules.timezone
    }
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    loading.value = false
  }
}

function startEdit(): void {
  const today = new Date().toISOString().slice(0, 10)
  form.value.effectiveFrom = form.value.effectiveFrom || today
  editing.value = true
}

async function publish(): Promise<void> {
  const policy = policies.value[0]
  if (!policy) return
  publishing.value = true
  localError.value = null
  try {
    const current = policy.currentVersion?.rules
    await attendanceApi.publishAttendancePolicyVersion(tenantId.value, policy.policyId, {
      rules: {
        timezone: form.value.timezone,
        workdays: current?.workdays ?? [1, 2, 3, 4, 5],
        workStart: form.value.workStart,
        workEnd: form.value.workEnd,
        breakStart: current?.breakStart,
        breakEnd: current?.breakEnd,
      },
      effectiveFrom: form.value.effectiveFrom,
    })
    ElMessage.success('新规则版本已发布')
    editing.value = false
    await load()
  } catch (error) {
    localError.value = toApiError(error)
  } finally {
    publishing.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="attendance-policy-view">
    <PageHeader title="考勤规则" description="查看当前生效规则并发布新版本；版本按生效日期替换，历史版本保留。" />

    <ErrorNotice v-if="localError" :error="localError" @retry="load" />
    <el-skeleton v-else-if="loading" :rows="4" animated />

    <el-card v-else shadow="never">
      <EmptyState v-if="policies.length === 0" title="暂无考勤规则" description="租户初始化时会自动生成默认规则。" />
      <template v-else>
        <div class="attendance-policy-view__current">
          <div>
            <div class="attendance-policy-view__label">当前版本</div>
            <div>{{ policies[0].currentVersion?.rules.workStart }} – {{ policies[0].currentVersion?.rules.workEnd }}
              （{{ policies[0].currentVersion?.rules.timezone }}）</div>
            <div class="attendance-policy-view__hint">生效日期：{{ policies[0].currentVersion?.effectiveFrom }}</div>
          </div>
          <el-button type="primary" size="small" @click="startEdit">发布新版本</el-button>
        </div>

        <el-form v-if="editing" label-width="120px" class="attendance-policy-view__form">
          <el-form-item label="上班时间">
            <el-input v-model="form.workStart" placeholder="09:00" />
          </el-form-item>
          <el-form-item label="下班时间">
            <el-input v-model="form.workEnd" placeholder="18:00" />
          </el-form-item>
          <el-form-item label="时区">
            <el-input v-model="form.timezone" placeholder="Asia/Shanghai" />
          </el-form-item>
          <el-form-item label="生效日期">
            <el-input v-model="form.effectiveFrom" placeholder="YYYY-MM-DD" />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="publishing" @click="publish">确认发布</el-button>
            <el-button @click="editing = false">取消</el-button>
          </el-form-item>
        </el-form>

        <el-table :data="policies[0]?.versions ?? []" size="small">
          <el-table-column prop="versionNo" label="版本" width="90" />
          <el-table-column label="工作时间" width="180">
            <template #default="{ row }">{{ row.rules.workStart }} – {{ row.rules.workEnd }}</template>
          </el-table-column>
          <el-table-column prop="rules.timezone" label="时区" width="180" />
          <el-table-column prop="effectiveFrom" label="生效日期" width="140" />
          <el-table-column prop="effectiveTo" label="失效日期" />
        </el-table>
      </template>
    </el-card>
  </div>
</template>

<style scoped>
.attendance-policy-view__current {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: 16px;
}

.attendance-policy-view__label {
  font-weight: 600;
  margin-bottom: 4px;
}

.attendance-policy-view__hint {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

.attendance-policy-view__form {
  margin-bottom: 16px;
}
</style>
