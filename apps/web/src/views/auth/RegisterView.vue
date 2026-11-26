<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import type { FormInstance, FormRules } from 'element-plus'
import { useSessionStore } from '@/stores/session'
import { defaultLanding } from '@/router/landing'

const router = useRouter()
const session = useSessionStore()
const formRef = ref<FormInstance>()
const submitting = ref(false)

const form = reactive({
  tenantName: '',
  ownerName: '',
  phone: '',
  password: '',
  verificationCode: '',
})

const rules: FormRules = {
  tenantName: [{ required: true, message: '请输入企业名称', trigger: 'blur' }],
  ownerName: [{ required: true, message: '请输入负责人姓名', trigger: 'blur' }],
  phone: [{ required: true, message: '请输入手机号', trigger: 'blur' }],
  password: [{ required: true, min: 6, message: '密码至少 6 位', trigger: 'blur' }],
  verificationCode: [{ required: true, message: '请输入短信验证码', trigger: 'blur' }],
}

async function submit(): Promise<void> {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return
  submitting.value = true
  try {
    await session.register({ ...form })
    await router.replace(defaultLanding(session))
  } catch {
    /* 错误由 store.error 展示 */
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="card">
    <h1 class="title">创建企业</h1>
    <p class="muted small">注册后将创建企业、首位所有者与企业管理员角色；邀请成员可稍后在设置中完成。</p>
    <el-form ref="formRef" :model="form" :rules="rules" label-position="top" @submit.prevent="submit">
      <el-form-item label="企业名称" prop="tenantName">
        <el-input v-model="form.tenantName" maxlength="40" placeholder="例如：星海科技" />
      </el-form-item>
      <el-form-item label="负责人姓名" prop="ownerName">
        <el-input v-model="form.ownerName" maxlength="20" placeholder="请输入姓名" />
      </el-form-item>
      <el-form-item label="手机号" prop="phone">
        <el-input v-model="form.phone" inputmode="tel" placeholder="请输入手机号" />
      </el-form-item>
      <el-form-item label="登录密码" prop="password">
        <el-input v-model="form.password" type="password" show-password placeholder="至少 6 位" />
      </el-form-item>
      <el-form-item label="短信验证码" prop="verificationCode">
        <el-input v-model="form.verificationCode" maxlength="6" placeholder="mock 环境任意 6 位数字" />
      </el-form-item>
      <el-alert v-if="session.error" :title="session.error.userMessage" type="error" :closable="false" show-icon />
      <el-button type="primary" class="submit" :loading="submitting" @click="submit">创建企业并登录</el-button>
    </el-form>
    <p class="switch">
      已有账号？<router-link to="/login">返回登录</router-link>
    </p>
  </section>
</template>

<style scoped>
.title {
  font-size: 22px;
  margin-bottom: 4px;
}

.submit {
  width: 100%;
  margin-top: 4px;
}

.switch {
  margin-top: 12px;
  text-align: center;
  font-size: 14px;
}
</style>
