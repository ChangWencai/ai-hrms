<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Search } from '@element-plus/icons-vue'
import * as knowledgeApi from '@/api/knowledge'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'
import type { ApiError } from '@/utils/apiError'
import { formatDate } from '@/utils/format'
import PageHeader from '@/components/PageHeader.vue'
import CitationDrawer from '@/components/CitationDrawer.vue'
import type { Citation } from '@/api/types'

const session = useSessionStore()
const query = ref('')
const citations = ref<Citation[]>([])
const searched = ref(false)
const loading = ref(false)
const error = ref<ApiError | null>(null)
const drawerOpen = ref(false)
const activeCitation = ref<Citation | null>(null)

const tenantId = computed(() => session.tenantId ?? '')
const examples = ['年假可以结转吗', '病假需要什么材料', '差旅报销时限']

async function search(): Promise<void> {
  if (!query.value.trim()) return
  loading.value = true
  error.value = null
  searched.value = true
  try {
    const response = await knowledgeApi.searchKnowledge(tenantId.value, { query: query.value.trim() })
    citations.value = response.items
  } catch (caught) {
    error.value = toApiError(caught)
  } finally {
    loading.value = false
  }
}

function openCitation(citation: Citation): void {
  activeCitation.value = citation
  drawerOpen.value = true
}

function fill(text: string): void {
  query.value = text
  void search()
}

onMounted(() => undefined)
</script>

<template>
  <div class="page">
    <PageHeader title="问制度" description="按授权范围检索已生效且索引就绪的制度文档；回答附文档、版本与章节。" />

    <section class="card">
      <el-input
        v-model="query"
        size="large"
        placeholder="例如：年假可以结转到明年吗？"
        clearable
        @keyup.enter="search"
      >
        <template #append>
          <el-button :icon="Search" :loading="loading" @click="search">检索</el-button>
        </template>
      </el-input>
      <div class="examples">
        <el-button v-for="example in examples" :key="example" size="small" plain @click="fill(example)">{{ example }}</el-button>
      </div>
    </section>

    <el-alert v-if="error" :title="error.userMessage" type="error" :closable="false" show-icon />

    <section v-if="searched && citations.length > 0" class="card">
      <div class="card-title">
        <span>找到 {{ citations.length }} 条可用引用</span>
        <span class="muted small">点击重新鉴权后打开来源</span>
      </div>
      <ul class="citation-list">
        <li v-for="citation in citations" :key="citation.citationId" class="citation-item" @click="openCitation(citation)">
          <div class="citation-head">
            <strong>{{ citation.title }}</strong>
            <span class="muted small">v{{ citation.documentVersion }}</span>
          </div>
          <p class="muted small">
            <span v-if="citation.section">{{ citation.section }}</span>
            <span v-if="citation.page"> · 第 {{ citation.page }} 页</span>
            <span v-if="citation.effectiveFrom"> · 生效 {{ formatDate(citation.effectiveFrom) }}</span>
          </p>
          <p class="excerpt">{{ citation.excerpt }}</p>
        </li>
      </ul>
    </section>

    <section v-else-if="searched && !loading" class="card">
      <el-empty description="没有找到有效依据" :image-size="72">
        <div class="stack-actions">
          <el-button type="primary" plain @click="query = ''; searched = false">换个问法</el-button>
          <p class="muted small">也可以直接联系 HR 确认；未索引、无证据或来源撤回时不会给出推断结论。</p>
        </div>
      </el-empty>
    </section>

    <CitationDrawer v-model="drawerOpen" :citation="activeCitation" />
  </div>
</template>

<style scoped>
.examples {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 10px;
}

.citation-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.citation-item {
  border: 1px solid var(--aihr-border);
  border-radius: 10px;
  padding: 12px;
  cursor: pointer;
}

.citation-item:hover {
  border-color: var(--aihr-primary);
}

.citation-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.excerpt {
  margin-top: 6px;
  font-size: 14px;
  color: var(--aihr-text-muted);
}
</style>
