import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { login, register } from '@/api/auth'
import { http } from '@/api/client'
import { getMockDb } from '@/api/mock'
import { requestPhoneVerification } from '@/api/verification'
import RegisterView from '@/views/auth/RegisterView.vue'
import { freshApp, globalPlugins } from './helpers'

const data = {
  tenantName: ' 星海测试 ', ownerName: ' 张三 ', phone: '+86 (151) 2345-6789',
  password: '密碼測試登入使用好９', verificationCode: '123456',
}
const invalid = (field: string, code: string) => ({
  status: 422, fieldErrors: [expect.objectContaining({ field, code })],
})
const invalidCode = invalid('verificationCode', 'INVALID_CODE')

beforeEach(freshApp)
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllEnvs()
})

it('按标准化手机号和用途发码，只消费一次，注册后可登录', async () => {
  await expect(http.post('/v1/session/phone-verifications', { phone: '15223456789' })).resolves.toMatchObject({
    status: 202, data: { status: 'queued' },
  })
  await expect(requestPhoneVerification(data.phone, 'user_registration')).resolves.toEqual({ status: 'queued' })
  await expect(register(data)).rejects.toMatchObject(invalidCode)
  await requestPhoneVerification('15123456789', 'tenant_registration')
  const auth = await register(data)
  expect(auth.session.activeMembership).toMatchObject({ tenantName: '星海测试', status: 'active' })
  expect(auth.session.user).toMatchObject({ displayName: '张三', phone: '15123456789' })
  await expect(register(data)).rejects.toMatchObject(invalidCode)
  await expect(login({ phone: data.phone, password: data.password })).resolves.toMatchObject({
    session: { user: { userId: auth.session.user.userId } },
  })
})

it('在消费验证码前验证 Go 的注册字段', async () => {
  await expect(requestPhoneVerification('12123456789')).rejects.toMatchObject(invalid('phone', 'INVALID_PHONE'))
  await expect(register({ ...data, tenantName: ' 字 ' })).rejects.toMatchObject(invalid('tenantName', 'LENGTH'))
  await expect(register({ ...data, ownerName: ' ' })).rejects.toMatchObject(invalid('ownerName', 'LENGTH'))
  await expect(register({ ...data, phone: '12123456789' })).rejects.toMatchObject(invalid('phone', 'INVALID_PHONE'))
  for (const password of ['short1', 'onlyletters', '1234567890']) {
    await expect(register({ ...data, password })).rejects.toMatchObject(invalid('password', 'WEAK_PASSWORD'))
  }
})

it('重复手机号返回 409 并消费验证码，不修改原账号或创建租户', async () => {
  const db = getMockDb()
  const size = db.datasets.size
  const owner = db.users.find((user) => user.phone === '13800000000')!
  const memberships = owner.memberships.length
  const duplicate = { ...data, phone: '+86 138-0000-0000' }
  await requestPhoneVerification(duplicate.phone)
  await expect(register(duplicate)).rejects.toMatchObject({ status: 409, code: 'PHONE_ALREADY_REGISTERED' })
  await expect(register(duplicate)).rejects.toMatchObject(invalidCode)
  expect(db.datasets.size).toBe(size)
  expect(owner.memberships).toHaveLength(memberships)
  expect(owner.password).toBe('aihr-demo')
})

it('验证码在五次输错后或十分钟后失效，重新申请可恢复', async () => {
  vi.useFakeTimers({ toFake: ['Date'] })
  await requestPhoneVerification(data.phone)
  for (let i = 0; i < 5; i++) {
    await expect(register({ ...data, verificationCode: '654321' })).rejects.toMatchObject(invalidCode)
  }
  await expect(register(data)).rejects.toMatchObject(invalidCode)
  await requestPhoneVerification(data.phone)
  vi.setSystemTime(Date.now() + 10 * 60_000)
  await expect(register(data)).rejects.toMatchObject(invalidCode)
  await requestPhoneVerification(data.phone)
  await expect(register(data)).resolves.toHaveProperty('accessToken')
})

async function mountRegistration(phoneNumber: string) {
  vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: ['/register', '/login', '/t/:tenantId/ai'].map((path) => ({ path, component: { template: '<div />' } })),
  })
  await router.push('/register')
  const wrapper = mount(RegisterView, { global: { plugins: [...globalPlugins, router] } })
  const input = (autocomplete: string) => wrapper.get(`input[autocomplete="${autocomplete}"]`)
  await input('organization').setValue(data.tenantName)
  await input('name').setValue(data.ownerName)
  await input('tel').setValue(phoneNumber)
  await input('new-password').setValue(data.password)
  const send = () => wrapper.get('.verification-row button')
  async function sendCode() {
    await send().trigger('click')
    await flushPromises()
  }
  async function submit() {
    await input('one-time-code').setValue(data.verificationCode)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
  }
  return { wrapper, router, input, send, sendCode, submit }
}

it('显示脱敏号码，换号可立即申请，注册跳转保留 welcome 参数', async () => {
  const { wrapper, router, input, send, sendCode, submit } = await mountRegistration(data.phone)
  try {
    expect(wrapper.text()).toContain('不会发送真实短信')
    await sendCode()
    expect(wrapper.get('[role="status"]').text()).toContain('151****6789')
    expect(send().text()).toBe('60 秒后重发')
    expect(send().attributes('disabled')).toBeDefined()
    await input('tel').setValue('15223456789')
    expect(send().attributes('disabled')).toBeUndefined()
    await sendCode()
    expect(wrapper.get('[role="status"]').text()).toContain('152****6789')
    await input('tel').setValue('15123456789')
    await vi.advanceTimersByTimeAsync(1000)
    expect(send().text()).toBe('59 秒后重发')
    await vi.advanceTimersByTimeAsync(59_000)
    expect(send().attributes('disabled')).toBeUndefined()
    await submit()
    expect(router.currentRoute.value.path).toMatch(/^\/t\/[^/]+\/ai$/)
    expect(router.currentRoute.value.query).toEqual({ welcome: '1' })
  } finally {
    wrapper.unmount()
  }
})

it('显示发码限频反馈，注册冲突后可以继续登录', async () => {
  const { wrapper, router, send, sendCode, submit } = await mountRegistration('13800000000')
  try {
    for (let i = 0; i < 5; i++) await requestPhoneVerification('15223456789')
    await sendCode()
    expect(wrapper.text()).toContain('验证码请求过于频繁')
    expect(send().text()).toBe('60 秒后重发')
    await vi.advanceTimersByTimeAsync(60_000)
    await sendCode()
    expect(wrapper.get('[role="status"]').text()).toContain('138****0000')
    await submit()
    expect(wrapper.text()).toContain('该手机号已注册')
    const link = wrapper.get('a[href="/login"]')
    expect(link.text()).toBe('继续登录')
    await link.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/login')
  } finally {
    wrapper.unmount()
  }
})

it('真实模式只提示短信发往脱敏号码，不显示演示码', async () => {
  vi.stubEnv('VITE_USE_MOCK', 'false')
  const { wrapper, sendCode } = await mountRegistration(data.phone)
  try {
    expect(wrapper.text()).toContain('此手机号将作为你的登录账号')
    expect(wrapper.text()).not.toContain('演示模式')
    await sendCode()
    expect(wrapper.get('[role="status"]').text()).toContain('151****6789')
    expect(wrapper.get('[role="status"]').text()).not.toContain('123456')
  } finally {
    wrapper.unmount()
  }
})
