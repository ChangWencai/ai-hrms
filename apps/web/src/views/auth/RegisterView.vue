<script setup lang="ts">
import { computed, onUnmounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import type { FormInstance, FormRules } from 'element-plus'
import { mockEnabled } from '@/api/client'
import {
  exceedsRegistrationPasswordLimit,
  isRegistrationOwnerName,
  isRegistrationPhone,
  isRegistrationTenantName,
  meetsRegistrationPasswordPolicy,
  MOCK_PHONE_VERIFICATION_CODE,
  normalizeRegistrationPhone,
  registrationMessages,
} from '@/api/registrationValidation'
import { requestPhoneVerification } from '@/api/verification'
import { defaultLanding } from '@/router/landing'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'

const router = useRouter()
const session = useSessionStore()
const isDemo = mockEnabled()
const formRef = ref<FormInstance>()
const submitting = ref(false)
const sending = ref(false)
const sentPhone = ref('')
const sendError = ref('')
const sendRateLimited = ref(false)
const registrationError = ref('')
const resendDelaySeconds = 60
const resendAt = reactive(new Map<string, number>())
const now = ref(Date.now())
let countdownTimer: ReturnType<typeof setInterval> | undefined
let disposed = false

const form = reactive({
  tenantName: '',
  ownerName: '',
  phone: '',
  password: '',
  verificationCode: '',
})
const fieldErrors = ref<Partial<Record<keyof typeof form, string>>>({})
for (const key of Object.keys(form) as (keyof typeof form)[]) {
  watch(() => form[key], () => { delete fieldErrors.value[key] })
}
const normalizedPhone = computed(() => normalizeRegistrationPhone(form.phone))
const codeSent = computed(() => sentPhone.value !== '' && sentPhone.value === normalizedPhone.value)
const maskedPhone = computed(() => normalizedPhone.value.replace(/^(\d{3})\d{4}(\d{4})$/, '$1****$2'))
const secondsRemaining = computed(() =>
  Math.max(0, Math.ceil(((resendAt.get(normalizedPhone.value) ?? 0) - now.value) / 1000)),
)

function stopCountdown(): void {
  clearInterval(countdownTimer)
  countdownTimer = undefined
}

function startCountdown(phone: string, seconds: number): void {
  now.value = Date.now()
  resendAt.set(phone, now.value + seconds * 1000)
  if (countdownTimer !== undefined) return
  countdownTimer = setInterval(() => {
    now.value = Date.now()
    for (const [number, deadline] of resendAt) {
      if (deadline <= now.value) resendAt.delete(number)
    }
    if (!resendAt.size) stopCountdown()
  }, 1000)
}

onUnmounted(() => {
  disposed = true
  stopCountdown()
})

watch(normalizedPhone, () => {
  form.verificationCode = ''
  sentPhone.value = ''
  sendError.value = ''
  sendRateLimited.value = false
})

const rules: FormRules<typeof form> = {
  tenantName: [{ validator: (_rule, value: string) => isRegistrationTenantName(value), message: registrationMessages.tenantName, trigger: 'blur' }],
  ownerName: [{ validator: (_rule, value: string) => isRegistrationOwnerName(value), message: registrationMessages.ownerName, trigger: 'blur' }],
  phone: [{ validator: (_rule, value: string) => isRegistrationPhone(value), message: registrationMessages.phone, trigger: 'blur' }],
  password: [
    { validator: (_rule, value: string) => meetsRegistrationPasswordPolicy(value), message: registrationMessages.password, trigger: 'blur' },
    { validator: (_rule, value: string) => !exceedsRegistrationPasswordLimit(value), message: registrationMessages.passwordMax, trigger: 'blur' },
  ],
  verificationCode: [{ pattern: /^[0-9]{6}$/, required: true, message: '请输入 6 位短信验证码。', trigger: 'blur' }],
}

function errorMessage(caught: unknown): string {
  const error = toApiError(caught)
  return error.fieldErrors[0]?.message ?? error.userMessage
}

async function sendCode(): Promise<void> {
  if (sending.value || submitting.value || secondsRemaining.value > 0) return
  sending.value = true
  sendError.value = ''
  sendRateLimited.value = false
  const phone = normalizedPhone.value
  try {
    if (!(await formRef.value?.validateField('phone').catch(() => false))) return
    await requestPhoneVerification(phone, 'tenant_registration')
    if (disposed) return
    startCountdown(phone, resendDelaySeconds)
    if (phone === normalizedPhone.value) sentPhone.value = phone
  } catch (caught) {
    if (disposed) return
    const error = toApiError(caught)
    if (error.kind === 'rate_limited') {
      startCountdown(phone, error.retryAfterSeconds ?? resendDelaySeconds)
      sendRateLimited.value = true
    } else {
      sendError.value = errorMessage(error)
    }
  } finally {
    sending.value = false
  }
}

async function submit(): Promise<void> {
  if (submitting.value || sending.value) return
  submitting.value = true
  registrationError.value = ''
  fieldErrors.value = {}
  try {
    if (!(await formRef.value?.validate().catch(() => false))) return
    await session.register({ ...form, phone: normalizedPhone.value })
    await router.replace({ path: defaultLanding(session), query: { welcome: '1' } })
  } catch (caught) {
    const failure = toApiError(caught)
    for (const item of failure.fieldErrors) {
      if (Object.hasOwn(form, item.field)) fieldErrors.value[item.field as keyof typeof form] = item.message
    }
    if (!Object.keys(fieldErrors.value).length) registrationError.value = errorMessage(failure)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="auth-form">
    <header class="auth-form__head">
      <h1 class="auth-form__title">创建企业</h1>
      <p class="auth-form__lead">创建后你将成为企业所有者，可以在设置中邀请同事加入。</p>
    </header>

    <el-alert v-if="isDemo" title="演示模式：不会发送真实短信。" type="info" :closable="false" show-icon />
    <p v-else class="auth-form__lead">此手机号将作为你的登录账号。</p>

    <el-form ref="formRef" :model="form" :rules="rules" :disabled="submitting" label-position="top" @submit.prevent="submit">
      <el-form-item label="企业名称" prop="tenantName" :error="fieldErrors.tenantName">
        <el-input v-model.trim="form.tenantName" autocomplete="organization" placeholder="例如：星海科技" />
      </el-form-item>
      <el-form-item label="负责人姓名" prop="ownerName" :error="fieldErrors.ownerName">
        <el-input v-model.trim="form.ownerName" autocomplete="name" placeholder="请输入姓名" />
      </el-form-item>
      <el-form-item label="手机号" prop="phone" :error="fieldErrors.phone">
        <el-input v-model="form.phone" :disabled="sending" autocomplete="tel" inputmode="tel" placeholder="请输入中国大陆手机号" />
      </el-form-item>
      <el-form-item label="短信验证码" prop="verificationCode" :error="fieldErrors.verificationCode">
        <div class="verification-row">
          <el-input v-model.trim="form.verificationCode" autocomplete="one-time-code" inputmode="numeric" maxlength="6" placeholder="请输入 6 位验证码" />
          <el-button :loading="sending" :disabled="sending || secondsRemaining > 0" @click="sendCode">
            {{ secondsRemaining > 0 ? `${secondsRemaining} 秒后重发` : codeSent ? '重新发送' : '获取验证码' }}
          </el-button>
        </div>
        <p v-if="sendRateLimited" class="send-error small" role="alert">
          {{ secondsRemaining > 0 ? `验证码请求过于频繁，请 ${secondsRemaining} 秒后重试。` : '现在可以重新申请验证码。' }}
        </p>
        <p v-else-if="sendError" class="send-error small" role="alert">{{ sendError }}</p>
        <p v-else-if="codeSent" class="muted small" role="status">
          {{ isDemo ? `已模拟发送至 ${maskedPhone}，演示验证码：${MOCK_PHONE_VERIFICATION_CODE}` : `已请求向 ${maskedPhone} 发送验证码，请查收短信。` }}
        </p>
      </el-form-item>
      <el-form-item label="登录密码" prop="password" :error="fieldErrors.password">
        <el-input v-model="form.password" type="password" show-password autocomplete="new-password" placeholder="至少 10 位，包含字母和数字" />
      </el-form-item>
      <el-alert v-if="registrationError" :title="registrationError" type="error" :closable="false" show-icon class="form-alert" />
      <el-button type="primary" native-type="submit" class="auth-form__submit" size="large" :loading="submitting" :disabled="sending">创建企业并登录</el-button>
    </el-form>
    <p class="auth-form__switch">
      {{ registrationError ? '已有账号可以直接登录。' : '已有账号？' }}
      <router-link to="/login">{{ registrationError ? '继续登录' : '返回登录' }}</router-link>
    </p>
  </section>
</template>

<style scoped>
.register-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.title {
  font-size: 22px;
  margin-bottom: 4px;
}

.verification-row {
  display: flex;
  gap: 8px;
  width: 100%;
}

.verification-row .el-input {
  min-width: 0;
}

.send-error {
  color: var(--el-color-danger);
}

.form-alert {
  margin-bottom: 8px;
}

.submit {
  width: 100%;
}

.switch {
  text-align: center;
  font-size: 14px;
}
</style>
