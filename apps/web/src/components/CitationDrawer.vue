<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import * as knowledgeApi from '@/api/knowledge'
import { formatDate } from '@/utils/format'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import type { Citation, CitationDetail } from '@/api/types'

const props = defineProps<{
  modelValue: boolean
  citation: Citation | null
}>()

const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const route = useRoute()
const detail = ref<CitationDetail | null>(null)
const error = ref<ApiError | null>(null)
const loading = ref(false)

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})

async function load(): Promise<void> {
  if (!props.citation || !tenantId.value) return
  loading.value = true
  error.value = null
  detail.value = null
  try {
    // 打开引用时按 citationId 重新授权读取
    detail.value = await knowledgeApi.getCitation(tenantId.value, props.citation.citationId)
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.modelValue, props.citation?.citationId],
  () => {
    if (props.modelValue) void load()
  },
  { immediate: true },
)
</script>

<template>
  <el-drawer v-model="visible" title="引用来源" direction="rtl" size="420px">
    <div v-if="loading" class="section-stack">
      <el-skeleton :rows="4" animated />
    </div>
    <el-alert v-else-if="error" :title="error.userMessage" type="error" :closable="false" show-icon />
    <div v-else-if="detail && !detail.canView" class="section-stack">
      <el-alert :title="detail.reason ?? '该来源当前不可查看。'" type="warning" :closable="false" show-icon />
      <p class="muted small">来源可能已撤回、过期或撤销授权。请重新检索或联系 HR。</p>
    </div>
    <div v-else-if="detail" class="section-stack">
      <div>
        <h3>{{ detail.title }}</h3>
        <p class="muted small">
          版本 v{{ detail.documentVersion }}
          <span v-if="detail.section"> · {{ detail.section }}</span>
          <span v-if="detail.page"> · 第 {{ detail.page }} 页</span>
        </p>
        <p v-if="detail.effectiveFrom" class="muted small">生效日期 {{ formatDate(detail.effectiveFrom) }}</p>
      </div>
      <blockquote class="excerpt">{{ detail.excerpt }}</blockquote>
      <p class="muted small">
        引用仅在当前授权范围内有效；文档撤权后旧片段会被关闭，不再作为回答依据。
      </p>
    </div>
    <el-empty v-else description="未选择引用" :image-size="64" />
  </el-drawer>
</template>

<style scoped>
.excerpt {
  margin: 0;
  padding: 12px 14px;
  border-left: 3px solid var(--aihr-primary);
  background: var(--aihr-primary-soft);
  border-radius: 8px;
  font-size: 15px;
}
</style>
