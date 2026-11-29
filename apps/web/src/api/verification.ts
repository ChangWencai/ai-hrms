import { apiPost } from './client'

export type PhoneVerificationPurpose = 'tenant_registration' | 'user_registration'

export function requestPhoneVerification(
  phone: string,
  purpose: PhoneVerificationPurpose = 'tenant_registration',
): Promise<{ status: 'queued' }> {
  return apiPost('/v1/session/phone-verifications', { phone, purpose })
}
