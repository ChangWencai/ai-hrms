<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type { FormInstance, FormRules } from 'element-plus'
import { useSessionStore } from '@/stores/session'
import { defaultLanding } from '@/router/landing'
import { mockEnabled } from '@/api/client'
import { INVITATION_ROUTE, readPendingInvitation } from '@/features/invitations/pending'

const router = useRouter()
const route = useRoute()
const session = useSessionStore()
const formRef = ref<FormInstance>()
const submitting = ref(false)

const showDemo = mockEnabled()
const form = reactive({ phone: showDemo ? '13800000000' : '', password: showDemo ? 'aihr-demo' : '' })

const rules: FormRules = {
  phone: [{ required: true, message: '请输入手机号', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }],
}

const demoAccounts = [
  { label: 'HR 管理员（两家企业）', phone: '13800000000', password: 'aihr-demo' },
  { label: '普通员工', phone: '13900000000', password: 'aihr-demo' },
  { label: '部门经理', phone: '13700000000', password: 'aihr-demo' },
  { label: '平台运营', phone: '13600000000', password: 'aihr-demo' },
]

function fill(account: { phone: string; password: string }): void {
  form.phone = account.phone
  form.password = account.password
}

function safeRedirect(): string | null {
  const redirect = route.query.redirect
  if (typeof redirect !== 'string') return null
  if (!redirect.startsWith('/') || /^\/[\/\\]/.test(redirect)) return null
  const target = router.resolve(redirect)
  return target.name === INVITATION_ROUTE ? target.path : redirect
}

async function submit(): Promise<void> {
  if (submitting.value) return
  submitting.value = true
  try {
    const valid = await formRef.value?.validate().catch(() => false)
    if (!valid) return
    await session.login({ phone: form.phone, password: form.password })
    const redirect = safeRedirect()
    const fallback = session.activeMembership || session.isPlatform ? defaultLanding(session) : '/select-tenant'
    await router.replace(redirect ?? (readPendingInvitation() ? { name: INVITATION_ROUTE } : fallback))
  } catch {
    /* 错误由 store.error 展示，保留输入 */
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="card login-card">
    <h1 class="title">登录</h1>
    <p class="muted small">使用手机号登录。多企业成员登录后可选择企业。</p>

    <el-form ref="formRef" :model="form" :rules="rules" label-position="top" @submit.prevent="submit">
      <el-form-item label="手机号" prop="phone">
        <el-input v-model="form.phone" autocomplete="tel" inputmode="tel" placeholder="请输入手机号" />
      </el-form-item>
      <el-form-item label="密码" prop="password">
        <el-input v-model="form.password" type="password" show-password autocomplete="current-password" placeholder="请输入密码" @keyup.enter="submit" />
      </el-form-item>
      <el-alert v-if="session.error" :title="session.error.userMessage" type="error" :closable="false" show-icon class="form-alert" />
      <el-button type="primary" class="submit" :loading="submitting" @click="submit">登录</el-button>
    </el-form>

    <p class="switch">
      <router-link :to="{ name: INVITATION_ROUTE }">受邀加入企业</router-link>
      ·
      <router-link to="/register">创建企业</router-link>
    </p>

    <template v-if="showDemo">
      <el-divider>演示账号（mock 数据）</el-divider>
      <div class="demo-list">
        <el-button v-for="account in demoAccounts" :key="account.phone" size="small" plain @click="fill(account)">
          {{ account.label }}
        </el-button>
      </div>
      <p class="muted small demo-hint">密码统一为 aihr-demo；演示账号仅在 VITE_USE_MOCK=true 时有效。</p>
    </template>
  </section>
</template>

<style scoped>
.login-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.title {
  font-size: 22px;
}

.submit {
  width: 100%;
  margin-top: 4px;
}

.form-alert {
  margin-bottom: 8px;
}

.switch {
  text-align: center;
  font-size: 14px;
}

.demo-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.demo-hint {
  margin-top: 4px;
}
</style>
