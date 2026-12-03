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
const demoOpen = ref(false)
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
  <section class="auth-form">
    <header class="auth-form__head">
      <h1 class="auth-form__title">登录</h1>
      <p class="auth-form__lead">使用手机号登录。属于多家企业的账号，登录后选择要进入的企业。</p>
    </header>

    <el-form ref="formRef" :model="form" :rules="rules" label-position="top" @submit.prevent="submit">
      <el-form-item label="手机号" prop="phone">
        <el-input v-model="form.phone" autocomplete="tel" inputmode="tel" placeholder="请输入手机号" size="large" />
      </el-form-item>
      <el-form-item label="密码" prop="password">
        <el-input
          v-model="form.password"
          type="password"
          show-password
          autocomplete="current-password"
          placeholder="请输入密码"
          size="large"
          @keyup.enter="submit"
        />
      </el-form-item>
      <el-alert v-if="session.error" :title="session.error.userMessage" type="error" :closable="false" show-icon class="auth-form__alert" />
      <el-button type="primary" class="auth-form__submit" size="large" :loading="submitting" @click="submit">登录</el-button>
    </el-form>

    <p class="auth-form__switch">
      <router-link :to="{ name: INVITATION_ROUTE }">受邀加入企业</router-link>
      <span class="auth-form__dot" aria-hidden="true">·</span>
      <router-link to="/register">创建企业</router-link>
    </p>

    <div v-if="showDemo" class="auth-demo">
      <button type="button" class="auth-demo__toggle" :aria-expanded="demoOpen" @click="demoOpen = !demoOpen">
        演示数据（Mock）
        <span class="auth-demo__chevron" :class="{ 'is-open': demoOpen }" aria-hidden="true">▾</span>
      </button>
      <div v-show="demoOpen" class="auth-demo__body">
        <p class="auth-demo__hint">密码统一为 aihr-demo，仅在 VITE_USE_MOCK=true 时有效。</p>
        <div class="auth-demo__list">
          <el-button v-for="account in demoAccounts" :key="account.phone" size="small" plain @click="fill(account)">
            {{ account.label }}
          </el-button>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.auth-demo {
  margin-top: 20px;
  padding-top: 14px;
  border-top: 1px solid var(--line);
}

.auth-demo__toggle {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 0;
  border: 0;
  background: none;
  color: var(--ink-soft);
  font-family: var(--font-ui);
  font-size: 13px;
  cursor: pointer;
}

.auth-demo__toggle:hover {
  color: var(--ink);
}

.auth-demo__chevron {
  display: inline-block;
  transition: transform 0.15s ease;
}

.auth-demo__chevron.is-open {
  transform: rotate(180deg);
}

.auth-demo__body {
  margin-top: 12px;
}

.auth-demo__hint {
  margin: 0 0 10px;
  font-size: 12px;
  color: var(--ink-soft);
}

.auth-demo__list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

@media (prefers-reduced-motion: reduce) {
  .auth-demo__chevron {
    transition: none;
  }
}
</style>
