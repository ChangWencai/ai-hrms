<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import * as knowledgeApi from '@/api/knowledge'
import { useSessionStore } from '@/stores/session'
import { useCursorList } from '@/composables/useCursorList'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate, formatDateTime, formatFileSize } from '@/utils/format'
import { DOCUMENT_STATUS_META, INDEX_STATUS_META, metaOf } from '@/utils/status'
import StatusTag from '@/components/StatusTag.vue'
import PageHeader from '@/components/PageHeader.vue'
import ErrorNotice from '@/components/ErrorNotice.vue'
import CursorPager from '@/components/CursorPager.vue'
import type { KnowledgeBase, KnowledgeDocument } from '@/api/types'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()

const bases = ref<KnowledgeBase[]>([])
const selectedBaseId = ref('')
const uploadVisible = ref(false)
const aclVisible = ref(false)
const aclTarget = ref<KnowledgeDocument | null>(null)
const saving = ref(false)
const uploadForm = ref({
  title: '',
  fileName: '',
  fileSize: 0,
  mimeType: 'application/pdf',
  visibility: 'all_members' as 'all_members' | 'department' | 'roles',
  effectiveFrom: new Date().toISOString().slice(0, 10),
})
const aclForm = ref({ subjectType: 'members' as 'members' | 'roles' | 'departments', subjectIdsText: '' })
const localError = ref<ApiError | null>(null)

const tenantId = computed(() => {
  const value = route.params.tenantId
  return typeof value === 'string' ? value : ''
})
const canManage = computed(() => session.can('knowledge.document.manage'))

const list = useCursorList<KnowledgeDocument>({
  pageSize: 20,
  fetchPage: ({ cursor, pageSize }) =>
    knowledgeApi.listDocuments(tenantId.value, {
      cursor,
      pageSize,
      knowledgeBaseId: selectedBaseId.value || undefined,
    }),
})

async function load(): Promise<void> {
  list.reset()
  await list.loadFirst()
}

async function loadBases(): Promise<void> {
  try {
    const response = await knowledgeApi.listKnowledgeBases(tenantId.value)
    bases.value = response.items
    if (!selectedBaseId.value && bases.value.length > 0) selectedBaseId.value = bases.value[0].knowledgeBaseId
  } catch (caught) {
    localError.value = toApiError(caught)
  }
}

function pickFile(event: Event): void {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  uploadForm.value.fileName = file.name
  uploadForm.value.fileSize = file.size
  uploadForm.value.mimeType = file.type || 'application/octet-stream'
  if (!uploadForm.value.title) uploadForm.value.title = file.name.replace(/\.[^.]+$/, '')
  input.value = ''
}

async function submitUpload(): Promise<void> {
  if (!uploadForm.value.title || !uploadForm.value.fileName) {
    ElMessage.warning('请选择文件并填写标题')
    return
  }
  saving.value = true
  try {
    const receipt = await knowledgeApi.uploadDocument(tenantId.value, {
      knowledgeBaseId: selectedBaseId.value,
      title: uploadForm.value.title,
      fileName: uploadForm.value.fileName,
      fileSize: uploadForm.value.fileSize,
      mimeType: uploadForm.value.mimeType,
      visibility: uploadForm.value.visibility,
      effectiveFrom: uploadForm.value.effectiveFrom,
    })
    // 同一回执中的 documentId 与 fileObjectId 完成直传闭环
    await knowledgeApi.finalizeDocument(tenantId.value, receipt.documentId, {
      contentSha256: 'mock-sha256-' + uploadForm.value.fileSize,
      mimeType: uploadForm.value.mimeType,
      size: uploadForm.value.fileSize,
    })
    ElMessage.success('已上传并进入解析队列')
    uploadVisible.value = false
    uploadForm.value = { ...uploadForm.value, title: '', fileName: '', fileSize: 0 }
    await load()
  } catch (caught) {
    localError.value = toApiError(caught)
    ElMessage.error(localError.value.userMessage)
  } finally {
    saving.value = false
  }
}

async function retry(document: KnowledgeDocument): Promise<void> {
  try {
    await knowledgeApi.retryDocument(tenantId.value, document.documentId)
    ElMessage.success('已重新进入处理队列')
    await load()
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  }
}

function openAcl(document: KnowledgeDocument): void {
  aclTarget.value = document
  aclForm.value = { subjectType: 'members', subjectIdsText: '' }
  aclVisible.value = true
}

async function saveAcl(): Promise<void> {
  if (!aclTarget.value) return
  saving.value = true
  try {
    const subjectIds = aclForm.value.subjectIdsText
      .split(/[,，\s]+/)
      .map((item) => item.trim())
      .filter(Boolean)
    await knowledgeApi.replaceDocumentAcl(tenantId.value, aclTarget.value.documentId, {
      subjectType: aclForm.value.subjectType,
      subjectIds,
    })
    ElMessage.success('可见范围已替换，旧引用立即失效')
    aclVisible.value = false
    await load()
  } catch (caught) {
    ElMessage.error(toApiError(caught).userMessage)
  } finally {
    saving.value = false
  }
}

watch(selectedBaseId, () => {
  void load()
})

onMounted(async () => {
  await loadBases()
  await load()
})
</script>

<template>
  <div class="page">
    <PageHeader title="企业知识库" description="上传版本、设置可见范围与生效日后，处理完成且索引就绪才可作为有效引用。">
      <template #actions>
        <el-button v-if="canManage" type="primary" @click="uploadVisible = true">上传文档</el-button>
        <el-button @click="load">刷新状态</el-button>
      </template>
    </PageHeader>

    <ErrorNotice :error="list.error.value ?? localError" :on-retry="load" />

    <div class="card">
      <div class="filters">
        <el-select v-model="selectedBaseId" placeholder="选择知识库" style="max-width: 220px">
          <el-option v-for="base in bases" :key="base.knowledgeBaseId" :label="base.name" :value="base.knowledgeBaseId" />
        </el-select>
        <span class="muted small">处理状态分开展示传输、解析、索引与可检索结果；未就绪的文档不会成为引用。</span>
      </div>

      <div class="table-scroll">
        <el-table :data="list.items.value" v-loading="list.loading.value" size="small" row-key="documentId">
          <el-table-column label="文档" min-width="220">
            <template #default="{ row }">
              <div class="doc-title">{{ row.title }}</div>
              <span class="muted small">v{{ row.version }} · {{ formatDateTime(row.updatedAt) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="处理状态" width="120">
            <template #default="{ row }"><StatusTag :meta="metaOf(DOCUMENT_STATUS_META, row.status)" size="small" /></template>
          </el-table-column>
          <el-table-column label="索引" width="110">
            <template #default="{ row }"><StatusTag :meta="metaOf(INDEX_STATUS_META, row.indexStatus)" size="small" /></template>
          </el-table-column>
          <el-table-column prop="aclSummary" label="可见范围" min-width="140" />
          <el-table-column label="生效期" width="180">
            <template #default="{ row }">
              {{ formatDate(row.effectiveFrom) }}<span v-if="row.effectiveTo"> 至 {{ formatDate(row.effectiveTo) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="失败原因" min-width="160">
            <template #default="{ row }">
              <span v-if="row.failureReason" class="failure">{{ row.failureReason }}</span>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="190" fixed="right">
            <template #default="{ row }">
              <el-button text size="small" type="primary" @click="router.push({ name: 'knowledge-document', params: { tenantId, documentId: row.documentId } })">详情</el-button>
              <el-button v-if="canManage && row.status === 'failed'" text size="small" @click="retry(row)">重试</el-button>
              <el-button v-if="canManage" text size="small" @click="openAcl(row)">权限</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <el-empty v-if="!list.loading.value && list.items.value.length === 0" description="还没有文档" :image-size="72" />
      <CursorPager :has-more="list.hasMore.value" :loading="list.loading.value" :loaded="list.loaded.value" @more="list.loadMore" />
    </div>

    <el-dialog v-model="uploadVisible" title="上传文档" width="560px">
      <el-form label-position="top">
        <el-form-item label="知识库">
          <el-select v-model="selectedBaseId" style="width: 100%">
            <el-option v-for="base in bases" :key="base.knowledgeBaseId" :label="base.name" :value="base.knowledgeBaseId" />
          </el-select>
        </el-form-item>
        <el-form-item label="文件">
          <input type="file" accept=".pdf,.docx,.xlsx,.txt,.md" @change="pickFile" />
          <p v-if="uploadForm.fileName" class="muted small">
            {{ uploadForm.fileName }} · {{ formatFileSize(uploadForm.fileSize) }}
          </p>
        </el-form-item>
        <el-form-item label="文档标题"><el-input v-model="uploadForm.title" maxlength="60" /></el-form-item>
        <el-form-item label="可见范围">
          <el-select v-model="uploadForm.visibility" style="width: 100%">
            <el-option label="全员可见" value="all_members" />
            <el-option label="指定部门" value="department" />
            <el-option label="指定角色" value="roles" />
          </el-select>
        </el-form-item>
        <el-form-item label="生效日期">
          <el-date-picker v-model="uploadForm.effectiveFrom" type="date" value-format="YYYY-MM-DD" style="width: 100%" />
        </el-form-item>
      </el-form>
      <p class="muted small">上传使用短时直传地址，finalize 后进入隔离解析与索引；处理中就绪前不会被检索。</p>
      <template #footer>
        <el-button @click="uploadVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitUpload">上传并提交解析</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="aclVisible" title="替换文档可见范围" width="520px">
      <p v-if="aclTarget" class="muted small">{{ aclTarget.title }}</p>
      <el-form label-position="top">
        <el-form-item label="主体类型">
          <el-select v-model="aclForm.subjectType" style="width: 100%">
            <el-option label="成员" value="members" />
            <el-option label="角色" value="roles" />
            <el-option label="部门" value="departments" />
          </el-select>
        </el-form-item>
        <el-form-item label="主体 ID（逗号或空格分隔）">
          <el-input v-model="aclForm.subjectIdsText" placeholder="例如 mem_101_hr, mem_102_mgr" />
        </el-form-item>
      </el-form>
      <el-alert title="ACL 完整替换会立即提升权限版本，旧引用失效。" type="warning" :closable="false" show-icon />
      <template #footer>
        <el-button @click="aclVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveAcl">替换可见范围</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
}

.doc-title {
  font-weight: 500;
}

.failure {
  color: #b91c1c;
  font-size: 13px;
}
</style>