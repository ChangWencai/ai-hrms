<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useSessionStore } from '@/stores/session'
import { enterpriseLanding } from '@/router/landing'
import { clearPendingInvitation, INVITATION_ROUTE } from '@/features/invitations/pending'

const router = useRouter()
const session = useSessionStore()
const switchingTenantId = ref('')

const activeMemberships = computed(() => session.memberships.filter((item) => item.status === 'active'))
const pendingMemberships = computed(() => session.memberships.filter((item) => item.status !== 'active'))

onMounted(async () => {
  if (!session.isAuthenticated) {
    const restored = await session.restore()
    if (!restored) await router.replace('/login')
  }
})

async function choose(tenantId: string): Promise<void> {
  switchingTenantId.value = tenantId
  try {
    const ok = await session.switchTenant(tenantId)
    if (ok) await router.replace(enterpriseLanding(session, tenantId))
  } finally {
    switchingTenantId.value = ''
  }
}

async function logout(): Promise<void> {
  clearPendingInvitation()
  await session.logout()
  await router.replace('/login')
}
</script>

<template>
  <section class="auth-form">
    <header class="auth-form__head">
      <h1 class="auth-form__title">选择企业</h1>
      <p class="auth-form__lead">选择要进入的企业，或通过邀请加入新的企业。</p>
    </header>

    <div v-if="activeMemberships.length === 0" class="empty-state">
      <el-empty description="当前账号没有有效企业成员关系" :image-size="72">
        <el-button type="primary" plain @click="logout">退出登录</el-button>
      </el-empty>
    </div>

    <ul v-else class="tenant-list">
      <li v-for="item in activeMemberships" :key="item.tenantId" class="tenant-item">
        <div>
          <strong>{{ item.tenantName }}</strong>
          <p class="muted small">{{ item.displayName }} · {{ item.membershipId }}</p>
        </div>
        <el-button
          type="primary"
          :loading="switchingTenantId === item.tenantId"
          @click="choose(item.tenantId)"
        >
          进入企业
        </el-button>
      </li>
    </ul>

    <div v-if="pendingMemberships.length > 0" class="pending">
      <p class="field-label">待处理邀请</p>
      <p v-for="item in pendingMemberships" :key="item.membershipId" class="muted small">
        {{ item.tenantName }} · {{ item.status === 'invited' ? '待接受邀请' : '成员已失效' }}
      </p>
    </div>

    <p class="auth-form__lead">
      <router-link :to="{ name: INVITATION_ROUTE }">受邀加入企业</router-link>
      · 找不到企业？请联系企业管理员发送邀请。
    </p>
  </section>
</template>

<style scoped>
.title {
  font-size: 22px;
  margin-bottom: 4px;
}

.tenant-list {
  list-style: none;
  margin: 16px 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.tenant-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border: 1px solid var(--aihr-border);
  border-radius: 10px;
  padding: 12px 14px;
}

.pending {
  border-top: 1px dashed var(--aihr-border);
  padding-top: 12px;
}

.help {
  margin-top: 16px;
}

@media (max-width: 480px) {
  .tenant-item {
    flex-direction: column;
    align-items: flex-start;
  }

  .tenant-item .el-button {
    width: 100%;
  }
}
</style>
