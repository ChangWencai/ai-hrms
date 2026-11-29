<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as settingsApi from '@/api/settings'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { AiFeatureToggle } from '@/api/types'
import type { AiSettings } from '@/api/settings'

const route = useRoute()
const settings = ref<AiSettings | null>(null)
const features = ref<AiFeatureToggle[]>([])
const allowedCategories = ref<string[]>([])
const loading = ref(false)
const saving = ref(false)
const error = ref<ApiError | null>(null)

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})

const categoryOptions = settingsApi.aiDataCategories()
let loadRequest = 0

function apply(response: AiSettings): void {
  settings.value = response
  features.value = response.features.map((item) => ({ ...item }))
  allowedCategories.value = [...response.allowedDataCategories]
}

async function load(): Promise<void> {
  const request = ++loadRequest
  loading.value = true
  error.value = null
  try {
    const response = await settingsApi.getAiSettings(tenantId.value)
    if (request === loadRequest) apply(response)
  } catch (caught) {
    if (request === loadRequest) error.value = toApiError(caught)
  } finally {
    if (request === loadRequest) loading.value = false
  }
}

async function save(): Promise<void> {
  if (!settings.value || loading.value || saving.value) return
  const request = loadRequest
  saving.value = true
  try {
    const updated = await settingsApi.updateAiSettings(
      tenantId.value,
      {
        ...settings.value,
        features: features.value,
        allowedDataCategories: allowedCategories.value,
      },
    )
    if (request !== loadRequest) return
    apply(updated)
    ElMessage.success('AI 配置已保存')
  } catch (caught) {
    if (request !== loadRequest) return
    const apiError = toApiError(caught)
    if (apiError.isVersionConflict) await load()
    ElMessage.error(apiError.userMessage)
  } finally {
    saving.value = false
  }
}

watch(tenantId, () => {
  settings.value = null
  void load()
}, { immediate: true })
</script>

<template>
  <div class="page">
    <PageHeader title="AI 配置" description="查看当前模型配置，管理 AI 功能和允许的数据分类。">
      <template #actions>
        <el-button type="primary" :loading="saving" :disabled="!settings || loading" @click="save">保存配置</el-button>
        <el-button :disabled="saving || loading" @click="load">刷新</el-button>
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
            <span>{{ settings.modelName || settings.modelConfigId || '未指定模型配置' }}</span>
          </el-form-item>
        </el-form>
      </section>

      <section class="card">
        <div class="card-title">AI 能力开关</div>
        <div v-if="features.length" class="feature-list">
          <div v-for="feature in features" :key="feature.code" class="feature-row">
            <div>
              <strong>{{ feature.name }}</strong>
              <p class="muted small mono">{{ feature.code }}</p>
            </div>
            <el-switch v-model="feature.enabled" :disabled="saving || loading" />
          </div>
        </div>
        <p v-else class="muted small">暂无已配置的功能开关。</p>
      </section>

      <section class="card">
        <div class="card-title">允许的数据分类</div>
        <el-checkbox-group v-model="allowedCategories" :disabled="saving || loading">
          <el-checkbox v-for="option in categoryOptions" :key="option.value" :value="option.value" :label="option.value">
            {{ option.label }}
          </el-checkbox>
        </el-checkbox-group>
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
