<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as settingsApi from '@/api/settings'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { AiFeatureToggle, AiTenantSettings } from '@/api/types'

const route = useRoute()
const settings = ref<AiTenantSettings | null>(null)
const features = ref<AiFeatureToggle[]>([])
const allowedCategories = ref<string[]>([])
const loading = ref(false)
const saving = ref(false)
const error = ref<ApiError | null>(null)

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})

const CATEGORY_OPTIONS = [
  { value: 'public_policy', label: '公开制度' },
  { value: 'leave_balance', label: '本人假期余额' },
  { value: 'org_directory', label: '组织与目录' },
  { value: 'salary', label: '薪酬（需单独授权）' },
  { value: 'id_documents', label: '证件（需单独授权）' },
]

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const response = await settingsApi.getAiSettings(tenantId.value)
    settings.value = response
    features.value = response.features.map((item) => ({ ...item }))
    allowedCategories.value = [...response.allowedDataCategories]
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

async function save(): Promise<void> {
  if (!settings.value) return
  saving.value = true
  try {
    const updated = await settingsApi.updateAiSettings(
      tenantId.value,
      {
        features: features.value,
        allowedDataCategories: allowedCategories.value,
      },
      settings.value.version,
    )
    settings.value = updated
    ElMessage.success('AI 配置已保存')
  } catch (caught) {
    const apiError = toApiError(caught)
    if (apiError.isVersionConflict) await load()
    ElMessage.error(apiError.userMessage)
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <PageHeader title="AI 配置" description="只配置已批准的模型与可用能力；不返回供应商密钥或 secret_ref。">
      <template #actions>
        <el-button type="primary" :loading="saving" @click="save">保存配置</el-button>
        <el-button @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <ErrorNotice :error="error" :on-retry="load" />

    <div v-if="settings" class="section-stack">
      <section class="card">
        <div class="card-title">
          <span>模型</span>
          <span class="muted small">当前版本 v{{ settings.version }}</span>
        </div>
        <el-form label-position="top">
          <el-form-item label="已批准模型">
            <el-select v-model="settings.modelConfigId" style="max-width: 360px" disabled>
              <el-option :label="settings.modelName" :value="settings.modelConfigId" />
            </el-select>
            <p class="muted small">模型由平台统一接入，企业只能选择已批准配置。</p>
          </el-form-item>
        </el-form>
      </section>

      <section class="card">
        <div class="card-title">AI 能力开关</div>
        <div class="feature-list">
          <div v-for="feature in features" :key="feature.code" class="feature-row">
            <div>
              <strong>{{ feature.name }}</strong>
              <p class="muted small mono">{{ feature.code }}</p>
            </div>
            <el-switch v-model="feature.enabled" />
          </div>
        </div>
        <p class="muted small">
          L1 查询自动执行，L2 生成标注「AI 草稿」，L3 写入需用户确认，L4 走独立审批，L5 由人决定。
        </p>
      </section>

      <section class="card">
        <div class="card-title">允许的数据分类</div>
        <el-checkbox-group v-model="allowedCategories">
          <el-checkbox v-for="option in CATEGORY_OPTIONS" :key="option.value" :value="option.value" :label="option.value">
            {{ option.label }}
          </el-checkbox>
        </el-checkbox-group>
        <p class="muted small">薪酬与证件分类需要单独授权；未勾选时 AI 工具不会读取对应字段。</p>
      </section>
    </div>

    <el-skeleton v-else-if="loading" :rows="5" animated />
  </div>
</template>

<style scoped>
.feature-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-bottom: 12px;
}

.feature-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-bottom: 1px solid var(--aihr-border);
  padding-bottom: 8px;
}

.feature-row:last-child {
  border-bottom: none;
}
</style>
