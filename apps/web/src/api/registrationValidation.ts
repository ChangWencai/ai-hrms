// Keep these rules in sync with IAM registration and secrets.NormalizePhone.
export const MOCK_PHONE_VERIFICATION_CODE = '123456'

export const registrationMessages = {
  tenantName: '企业名称长度需在 2 到 120 个字符之间。',
  ownerName: '联系人姓名不能为空且不超过 60 个字符。',
  phone: '请输入有效的中国大陆手机号。',
  password: '密码至少 10 位，需同时包含字母和数字。',
  passwordMax: '密码不能超过 72 字节。',
}

export function normalizeRegistrationPhone(phone: string): string {
  return phone.trim().replace(/^\+86/, '').replace(/[ ()-]/g, '')
}

export function isRegistrationPhone(phone: string): boolean {
  return /^1[3-9][0-9]{9}$/.test(normalizeRegistrationPhone(phone))
}

export function isRegistrationTenantName(name: string): boolean {
  const length = [...name.trim()].length
  return length >= 2 && length <= 120
}

export function isRegistrationOwnerName(name: string): boolean {
  const length = [...name.trim()].length
  return length >= 1 && length <= 60
}

export function meetsRegistrationPasswordPolicy(password: string): boolean {
  return [...password].length >= 10 && /\p{L}/u.test(password) && /\p{Nd}/u.test(password)
}

export function exceedsRegistrationPasswordLimit(password: string): boolean {
  return new TextEncoder().encode(password).length > 72 // bcrypt input limit
}
