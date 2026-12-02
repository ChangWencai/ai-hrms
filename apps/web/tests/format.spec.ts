import { describe, expect, it } from 'vitest'
import { localDateString } from '@/utils/format'

describe('本地日期格式化', () => {
  it('保留 Asia/Shanghai 的本地日历日，不截断为前一天 UTC 日期', () => {
    const originalTimezone = process.env.TZ
    process.env.TZ = 'Asia/Shanghai'
    try {
      const justAfterMidnight = new Date('2026-12-01T16:30:00.000Z')
      expect(localDateString(justAfterMidnight)).toBe('2026-12-02')
      expect(justAfterMidnight.toISOString().slice(0, 10)).toBe('2026-12-01')
    } finally {
      if (originalTimezone === undefined) delete process.env.TZ
      else process.env.TZ = originalTimezone
    }
  })
})
