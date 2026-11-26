<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import * as knowledgeApi from '@/api/knowledge'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate, formatDateTime } from '@/utils/format'
import { DOCUMENT_STATUS_META, INDEX_STATUS_META } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import type { KnowledgeDocument } from '@/api/types'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const document = ref<KnowledgeDocument | null>(null)
const loading = ref(false)
const error = ref<ApiError | null>(null)

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})
const documentId = computed(() => {
  const value = route.params.documentId
  return typeof value === 'string' ? value : ''
})
const canManage = computed(() => session.can('knowledge.document.manage'))

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    document.value = await knowledgeApi.getDocument(tenantId.value, documentId.value)
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <el-breadcrumb separator="/">
      <el-breadcrumb-item :to="{ name: 'knowledge', params: { tenantId } }">知识库</el-breadcrumb-item>
      <el-breadcrumb-item>文档详情</el-breadcrumb-item>
    </el-breadcrumb>

    <ErrorNotice :error="error" :on-retry="load" />

    <div v-if="document" class="section-stack">
      <section class="card">
        <PageHeader :title="document.title" :description="document.knowledgeBaseName + ' · v' + document.version">
          <template #actions>
            <StatusTag :meta="DOCUMENT_STATUS_META[document.status]" />
            <StatusTag :meta="INDEX_STATUS_META[document.indexStatus]" />
            <el-button @click="load">刷新</el-button>
          </template>
        </PageHeader>

        <dl class="detail-grid">
          <div><dt>可见范围</dt><dd>{{ document.aclSummary }}</dd></div>
          <div><dt>生效日期</dt><dd>{{ formatDate(document.effectiveFrom) }}</dd></div>
          <div><dt>失效日期</dt><dd>{{ document.effectiveTo ? formatDate(document.effectiveTo) : '长期有效' }}</dd></div>
          <div><dt>更新时间</dt><dd>{{ formatDateTime(document.updatedAt) }}</dd></div>
          <div><dt>文件对象</dt><dd class="mono">{{ document.fileObjectId ?? '—' }}</dd></div>
        </dl>

        <el-alert
          v-if="document.failureReason"
          :title="'处理失败：' + document.failureReason"
          type="error"
          :closable="false"
          show-icon
          class="doc-alert"
        />
        <el-alert
          v-else-if="document.status !== 'ready'"
          title="文档尚未就绪：处理完成且索引就绪后才会作为回答引用。"
          type="info"
          :closable="false"
          show-icon
          class="doc-alert"
        />
      </section>

      <section class="card">
        <div class="card-title">可用动作</div>
        <div v-if="document.allowedActions.length === 0" class="muted small">当前状态没有可用动作</div>
        <div class="inline-actions">
          <el-button
            v-for="action in document.allowedActions"
            v-show="canManage"
            :key="action"
            size="small"
            plain
            @click="router.push({ name: 'knowledge', params: { tenantId } })"
          >
            {{ action }}
          </el-button>
        </div>
        <p class="muted small">引用打开时会按 citationId 重新鉴权；来源撤回或撤权后旧片段不再展示。</p>
      </section>
    </div>

    <el-skeleton v-else-if="loading" :rows="5" animated />
  </div>
</template>

<style scoped>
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

.doc-alert {
  margin-top: 12px;
}
</style>
