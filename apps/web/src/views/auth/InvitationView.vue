<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { mockEnabled } from '@/api/client'
import { acceptInvitation, confirmInvitationEmail, registerPersonalAccount, requestInvitationEmailCode } from '@/api/invitations'
import { requestPhoneVerification } from '@/api/verification'
import { capturePastedInvitation, clearPendingInvitation, INVITATION_ROUTE, pendingInvitationVersion, readPendingInvitation } from '@/features/invitations/pending'
import { enterpriseLanding } from '@/router/landing'
import { resetTenantScopedState } from '@/stores/resetRegistry'
import { useSessionStore } from '@/stores/session'
import { toApiError } from '@/utils/apiError'

const router = useRouter()
const session = useSessionStore()
const demo = mockEnabled()
const inviteLink = ref('')
const hasInvitation = computed(() => pendingInvitationVersion.value !== null)
const entry = router.resolve({ name: INVITATION_ROUTE })
const loginTarget = { name: 'login', query: { redirect: entry.path } }
const showRegistration = ref(false)
const personal = reactive({ displayName: '', phone: '', password: '', verificationCode: '' })
const email = ref('')
const emailCode = ref('')
const sentTo = ref('')
const confirmedEmail = ref('')
const busy = ref(false)
const restoring = ref(!session.isAuthenticated)
const error = ref('')
const notice = ref('')

onMounted(async () => {
  try {
    if (!session.isAuthenticated) await session.restore()
  } finally {
    restoring.value = false
  }
})

watch([pendingInvitationVersion, () => session.user?.userId, email], () => {
  sentTo.value = ''
  confirmedEmail.value = ''
  emailCode.value = ''
})

async function run(action: () => Promise<void>): Promise<void> {
  if (busy.value) return
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    await action()
  } catch (caught) {
    const failure = toApiError(caught)
    error.value = failure.fieldErrors[0]?.message ?? (failure.kind === 'forbidden'
      ? '无法接受邀请。请核对验证邮箱是否是邀请邮件的收件地址，或请管理员重发邀请。'
      : failure.userMessage)
  } finally {
    busy.value = false
  }
}

function openLink(): void {
  const value = inviteLink.value
  inviteLink.value = ''
  error.value = capturePastedInvitation(value, entry.href)
    ? ''
    : '邀请链接无效。请复制邮件中的完整链接，或联系企业管理员。'
}

function sendSms(): Promise<void> {
  return run(async () => {
    await requestPhoneVerification(personal.phone.trim(), 'user_registration')
    notice.value = '短信验证码已请求，请查收。'
  })
}

function register(): Promise<void> {
  return run(async () => {
    const credentials = { phone: personal.phone.trim(), password: personal.password }
    await registerPersonalAccount({ ...personal, ...credentials, displayName: personal.displayName.trim() })
    personal.password = ''
    personal.verificationCode = ''
    showRegistration.value = false
    try {
      await session.login(credentials)
    } catch {
      notice.value = '个人账号已创建，请使用刚注册的手机号和密码登录。'
    }
  })
}

function sendEmailCode(): Promise<void> {
  return run(async () => {
    const address = email.value.trim()
    await requestInvitationEmailCode(address)
    sentTo.value = address
    confirmedEmail.value = ''
    emailCode.value = ''
    notice.value = '邮箱验证码已请求，请查收。'
  })
}

function join(): Promise<void> {
  return run(async () => {
    const proof = readPendingInvitation()
    const address = email.value.trim()
    if (!proof || sentTo.value !== address) return
    if (confirmedEmail.value !== address) {
      await confirmInvitationEmail(address, emailCode.value.trim())
      confirmedEmail.value = address
      emailCode.value = ''
    }
    if (readPendingInvitation() !== proof) return
    const auth = await acceptInvitation(proof)
    if (readPendingInvitation() === proof) clearPendingInvitation()
    session.applyAuth(auth)
    session.needsTenantSelection = false
    resetTenantScopedState()
    await router.replace(enterpriseLanding(session, proof.tenantId))
  })
}

function switchAccount(): Promise<void> {
  return run(async () => {
    email.value = ''
    await session.logout()
    await router.replace(loginTarget)
  })
}
</script>

<template>
  <section class="auth-form">
    <header class="auth-form__head">
      <h1 class="auth-form__title">受邀加入企业</h1>
      <p class="auth-form__lead">使用企业发送的邀请链接，登录个人账号并验证收件邮箱后加入。</p>
    </header>
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
    <el-alert v-if="notice" :title="notice" type="success" :closable="false" show-icon />

    <el-form v-if="!hasInvitation" label-position="top" @submit.prevent="openLink">
      <el-form-item label="邀请链接">
        <el-input v-model="inviteLink" type="password" autocomplete="off" spellcheck="false" placeholder="粘贴邀请邮件中的完整链接" />
      </el-form-item>
      <el-button type="primary" native-type="submit">打开邀请</el-button>
    </el-form>
    <p v-else-if="restoring" role="status">正在恢复登录状态…</p>
    <template v-else-if="!session.isAuthenticated">
      <p><router-link :to="loginTarget">使用已有账号登录</router-link></p>
      <el-button v-if="!showRegistration" @click="showRegistration = true">注册个人账号</el-button>
      <el-form v-else :disabled="busy" label-position="top" @submit.prevent="register">
        <el-form-item label="姓名"><el-input v-model="personal.displayName" autocomplete="name" maxlength="60" /></el-form-item>
        <el-form-item label="手机号">
          <el-input v-model="personal.phone" autocomplete="tel" inputmode="tel" />
          <el-button :disabled="!personal.phone.trim()" @click="sendSms">发送短信验证码</el-button>
        </el-form-item>
        <el-form-item label="短信验证码">
          <el-input v-model="personal.verificationCode" autocomplete="one-time-code" inputmode="numeric" maxlength="6" />
        </el-form-item>
        <el-form-item label="登录密码">
          <el-input v-model="personal.password" type="password" autocomplete="new-password" placeholder="至少 10 位，包含字母和数字" />
        </el-form-item>
        <el-button type="primary" native-type="submit" :loading="busy" :disabled="!personal.displayName.trim() || !personal.phone.trim() || !personal.password || !personal.verificationCode">注册并登录</el-button>
      </el-form>
    </template>
    <template v-else>
      <p class="small">当前账号：{{ session.displayName }} · <el-button link type="primary" :disabled="busy" @click="switchAccount">更换账号</el-button></p>
      <el-form :disabled="busy" label-position="top" @submit.prevent="join">
        <el-form-item label="收到邀请的邮箱">
          <el-input v-model="email" type="email" autocomplete="email" />
          <el-button :disabled="!email.trim()" @click="sendEmailCode">发送邮箱验证码</el-button>
        </el-form-item>
        <el-form-item v-if="sentTo && !confirmedEmail" label="邮箱验证码">
          <el-input v-model="emailCode" autocomplete="one-time-code" inputmode="numeric" maxlength="6" />
        </el-form-item>
        <el-button type="primary" native-type="submit" :loading="busy" :disabled="!sentTo || (!confirmedEmail && !emailCode.trim())">验证邮箱并加入</el-button>
      </el-form>
    </template>
    <p v-if="demo" class="muted small">在 Mock 模式下，邮箱验证码为 123456。</p>
    <el-button v-if="hasInvitation" link :disabled="busy" @click="clearPendingInvitation">清除当前邀请并使用另一条链接</el-button>
    <router-link v-else :to="{ name: session.isAuthenticated ? 'select-tenant' : 'login' }">{{ session.isAuthenticated ? '返回企业列表' : '返回登录' }}</router-link>
  </section>
</template>

<style scoped>
.invitation-card { display: grid; gap: 12px; max-width: 460px; margin: 32px auto; }
h1 { font-size: 22px; }
.el-input + .el-button { margin-top: 8px; }
</style>
