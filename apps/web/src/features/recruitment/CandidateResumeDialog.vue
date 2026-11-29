<script setup lang="ts">
import { onMounted, ref } from 'vue'
import * as api from '@/api/recruitment'
import type { CandidateResume, ResumeParse } from '@/api/recruitment'
import { toApiError } from '@/utils/apiError'
import type { Candidate } from '@/api/types'

const props = defineProps<{ tenantId: string; candidate: Candidate; canWrite: boolean }>()
const emit = defineEmits<{ close: [] }>()
const documents = ref<CandidateResume[]>([])
const parse = ref<ResumeParse | null>(null)
const selected = ref('')
const file = ref<File | null>(null)
const busy = ref(false)
const error = ref('')

async function run(action: () => Promise<void>): Promise<void> {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try { await action() } catch (cause) { error.value = toApiError(cause).detail } finally { busy.value = false }
}

async function select(id: string): Promise<void> {
  selected.value = id
  parse.value = null
  if (id) {
    const result = await api.listResumeParses(props.tenantId, id)
    parse.value = result.items[0] ?? null
  }
}

async function load(): Promise<void> {
  await run(async () => {
    const { items } = await api.listCandidateResumes(props.tenantId, props.candidate.candidateId)
    documents.value = items.filter((item) => item.documentType === 'resume')
    await select(documents.value[0]?.documentId ?? '')
  })
}

function pick(event: Event): void {
  const input = event.target as HTMLInputElement
  file.value = input.files?.[0] ?? null
  input.value = ''
}

async function upload(): Promise<void> {
  if (!file.value || !props.canWrite) return
  const original = file.value
  await run(async () => {
    const doc = await api.uploadCandidateResume(props.tenantId, props.candidate.candidateId, original)
    documents.value = [doc, ...documents.value]
    file.value = null
    selected.value = doc.documentId
    parse.value = null
    parse.value = await api.extractResume(props.tenantId, doc.documentId)
  })
}

async function extract(): Promise<void> {
  if (!selected.value || !props.canWrite) return
  await run(async () => { parse.value = await api.extractResume(props.tenantId, selected.value) })
}

async function review(): Promise<void> {
  if (!parse.value || !props.canWrite) return
  const id = parse.value.parseId
  await run(async () => { parse.value = await api.reviewResumeParse(props.tenantId, id) })
}

function readable(raw?: string): string {
  if (!raw) return '无'
  try { return JSON.stringify(JSON.parse(raw), null, 2) } catch { return raw }
}

onMounted(load)
</script>

<template>
  <el-dialog :model-value="true" :title="`${candidate.fullName} · 私有简历`" width="min(640px, 94vw)" @update:model-value="(open: boolean) => { if (!open) emit('close') }">
    <p>原件不会进入知识库。请核对提取结果和原文证据；复核不会改写候选人档案。</p>
    <el-alert v-if="error" :title="error" type="error" :closable="false" role="alert" />
    <div v-if="canWrite" class="resume-actions">
      <label>选择简历（PDF、DOCX、TXT，最大 10 MiB） <input type="file" accept=".pdf,.docx,.txt" :disabled="busy" @change="pick" /></label>
      <el-button type="primary" :disabled="!file || busy" @click="upload">上传并提取</el-button>
      <span v-if="file">{{ file.name }}</span>
    </div>
    <div v-if="documents.length" class="resume-actions">
      <el-select :model-value="selected" aria-label="简历附件" :disabled="busy" @change="(id: string) => run(() => select(id))">
        <el-option v-for="doc in documents" :key="doc.documentId" :label="`${doc.createdAt.slice(0, 16).replace('T', ' ')} · ${doc.documentId}`" :value="doc.documentId" />
      </el-select>
      <el-button v-if="canWrite && !parse" :disabled="!selected || busy" @click="extract">提取／重试</el-button>
    </div>
    <p v-else-if="!busy">暂无简历附件。</p>
    <p v-if="busy" role="status">正在处理…</p>
    <template v-if="parse">
      <p>{{ parse.status === 'reviewed' ? '已人工复核' : '待人工复核' }}</p>
      <details open><summary>提取字段</summary><pre>{{ readable(parse.parsedData) }}</pre></details>
      <details><summary>原文证据</summary><pre>{{ readable(parse.evidence) }}</pre></details>
      <el-button v-if="canWrite && parse.status === 'completed'" :disabled="busy" @click="review">标记为已复核</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.resume-actions { display: flex; gap: 12px; flex-wrap: wrap; align-items: center; margin: 12px 0; }
.resume-actions label { display: grid; gap: 6px; }
pre { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 16rem; overflow: auto; }
</style>
