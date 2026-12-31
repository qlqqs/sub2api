import { effectScope, ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import type { AccountListItem } from '@/types'
import { usePoolMathHistory } from '../usePoolMathHistory'

const { summaries } = vi.hoisted(() => ({ summaries: vi.fn() }))
vi.mock('@/api/admin/poolSettings', () => ({ poolSettings: { summaries } }))
afterEach(() => { vi.useRealTimers(); vi.resetAllMocks() })

it('keeps a shared server-aligned clock advancing even when later history refreshes fail', async () => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-12-29T10:00:00Z'))
  summaries.mockResolvedValueOnce({ history: { 1: [] }, poll_minutes: 2, server_time: '2026-12-29T11:00:00Z' })
  summaries.mockRejectedValue(new Error('offline'))
  const scope = effectScope()
  const rows = ref([{ id: 1, platform: 'openai', type: 'oauth' }] as AccountListItem[])
  const result = scope.run(() => usePoolMathHistory(rows, () => 'offline'))!
  try {
    await flushPromises()
    expect(result.pollMinutes.value).toBe(2)
    expect(result.now.value).toBe(Date.parse('2026-12-29T11:00:00Z'))
    await vi.advanceTimersByTimeAsync(61000)
    expect(result.now.value).toBe(Date.parse('2026-12-29T11:01:01Z'))
    expect(result.history.value).toEqual({ 1: [] })
    expect(result.error.value).not.toBe('')
  } finally { scope.stop() }
  expect(vi.getTimerCount()).toBe(0)
})

it('refreshes the interval after settings change and deduplicates shadow account queries', async () => {
  vi.useFakeTimers()
  const rows = ref([{ id: 1, platform: 'openai', type: 'oauth' }, { id: 2, parent_account_id: 1, platform: 'openai', type: 'oauth' }] as AccountListItem[])
  summaries.mockResolvedValue({ history: { 1: [] }, poll_minutes: 2, server_time: new Date().toISOString() })
  const scope = effectScope()
  const result = scope.run(() => usePoolMathHistory(rows, () => 'failed'))!
  try {
    await flushPromises()
    expect(summaries).toHaveBeenCalledWith([1], expect.any(AbortSignal))
    summaries.mockResolvedValue({ history: { 1: [] }, poll_minutes: 10, server_time: new Date().toISOString() })
    await result.refresh()
    expect(result.pollMinutes.value).toBe(10)
  } finally { scope.stop() }
  expect(vi.getTimerCount()).toBe(0)
})
