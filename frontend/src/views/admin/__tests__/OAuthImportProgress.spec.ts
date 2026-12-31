import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import OAuthImportDialog from '@/components/admin/account/OAuthImportDialog.vue'

enableAutoUnmount(afterEach)
const { get } = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('@/stores', () => ({ useAuthStore: () => ({ isSimpleMode: false }) }))
vi.mock('@/api/client', () => ({ apiClient: { get, post: vi.fn(), delete: vi.fn() } }))
vi.mock('vue-i18n', async original => ({ ...(await original<typeof import('vue-i18n')>()), useI18n: () => ({ t: (key: string, values?: Record<string, unknown>) => [key, ...Object.values(values || {})].join(' ') }) }))
const global = { stubs: { BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' }, TotpStepUpDialog: true, Teleport: true, Transition: true } }
const live = {
  id: 'job', done: false, server_time: '2026-12-30T06:00:20Z',
  rows: [{ line: 1, email: 'demo@example.com', state: 'running', reason: 'waiting_email', stage: 'waiting_email',
    started_at: '2026-12-30T06:00:00Z', progress: [{ stage: 'entering_password', at: '2026-12-30T06:00:05Z' }, { stage: 'waiting_email', at: '2026-12-30T06:00:10Z' }] }]
}
beforeEach(() => {
  vi.clearAllMocks()
  sessionStorage.clear()
  sessionStorage.setItem('oauth-import-job', 'job')
})
afterEach(() => vi.useRealTimers())
describe('OAuth import live progress', () => {
  it('uses server time and advances elapsed time while the current stage is unchanged', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    vi.setSystemTime(new Date('2020-01-01T00:00:00Z'))
    get.mockImplementation(async (url: string) => ({ data: url.endsWith('capability') ? { available: true } : live }))
    const wrapper = mount(OAuthImportDialog, { props: { proxies: [], groups: [] }, global })
    await flushPromises()
    expect(wrapper.get('[data-testid="import-elapsed"]').text()).toContain('0m 20s')
    expect(wrapper.get('[data-testid="import-stage-wait"]').text()).toContain('0m 10s')
    await vi.advanceTimersByTimeAsync(1000)
    expect(wrapper.get('[data-testid="import-elapsed"]').text()).toContain('0m 21s')
    expect(wrapper.get('details').text()).toContain('admin.oauthImport.reasons.entering_password')
    expect(wrapper.get('details').text()).toContain('admin.oauthImport.reasons.waiting_email')
    wrapper.unmount()
    expect(vi.getTimerCount()).toBe(0)
  })
  it('keeps the failed stage and freezes elapsed time for completed jobs', async () => {
    const completed = { ...live, done: true, rows: [{ ...live.rows[0], state: 'failed', reason: 'auth_page_stalled', finished_at: '2026-12-30T06:00:15Z' }] }
    get.mockImplementation(async (url: string) => ({ data: url.endsWith('capability') ? { available: true } : completed }))
    const wrapper = mount(OAuthImportDialog, { props: { proxies: [], groups: [] }, global })
    await flushPromises()
    expect(wrapper.get('[data-testid="import-elapsed"]').text()).toContain('0m 15s')
    expect(wrapper.find('[data-testid="import-stage-wait"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('admin.oauthImport.lastStage admin.oauthImport.reasons.waiting_email')
  })
  it('resumes polling after a temporary server failure', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] })
    let reads = 0
    get.mockImplementation(async (url: string) => {
      if (url.endsWith('capability')) return { data: { available: true } }
      reads++
      if (reads === 2) throw { status: 503, message: 'temporary failure' }
      return { data: live }
    })
    const wrapper = mount(OAuthImportDialog, { props: { proxies: [], groups: [] }, global })
    await flushPromises()
    expect(reads).toBe(1)
    await vi.advanceTimersByTimeAsync(2000)
    await flushPromises()
    expect(wrapper.text()).toContain('temporary failure')
    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()
    expect(reads).toBe(3)
    expect(wrapper.text()).not.toContain('temporary failure')
    expect(wrapper.get('[data-testid="import-stage-wait"]').exists()).toBe(true)
  })

})

it('ignores an old polling response after a newer refresh completed the job', async () => {
 vi.useFakeTimers()
 let resolveOld!: (value: { data: typeof live }) => void
 let reads = 0
 get.mockImplementation(async () => {
  reads++
  if (reads === 2) throw { status: 503, message: 'retry available' }
  if (reads === 3) return new Promise(resolve => { resolveOld = resolve })
  if (reads === 4) return { data: { ...live, done: true, rows: [{ ...live.rows[0], state: 'succeeded' }] } }
  return { data: live }
 })
 const wrapper = mount(OAuthImportDialog, { props: { proxies: [], groups: [] }, global })
 await flushPromises()
 await vi.advanceTimersByTimeAsync(2000)
 await vi.advanceTimersByTimeAsync(5000)
 await wrapper.findAll('button').find(b => b.text() === 'common.refresh')!.trigger('click')
 await flushPromises()
 expect(wrapper.text()).toContain('admin.oauthImport.completedHint')
 resolveOld({ data: live }); await flushPromises()
 expect(wrapper.text()).toContain('admin.oauthImport.completedHint')
 await vi.advanceTimersByTimeAsync(5000)
 expect(reads).toBe(4)
})

it('shows retry time and reason without counting a waiting row as completed', async () => {
 const waiting = { ...live, rows: [{ ...live.rows[0], reason: 'auth_http_error', stage: 'waiting_retry', http_status: 503, retry_count: 1, next_retry_at: '2026-12-30T06:00:40Z' }] }
 get.mockImplementation(async (url: string) => ({ data: url.endsWith('capability') ? { available: true } : waiting }))
 const wrapper = mount(OAuthImportDialog, { props: { proxies: [], groups: [] }, global })
 await flushPromises()
 expect(wrapper.text()).toContain('admin.oauthImport.progress 0 1')
 expect(wrapper.text()).toContain('admin.autoRelogin.states.retry_wait')
 expect(wrapper.text()).toContain('admin.oauthImport.reasons.auth_http_error')
 expect(wrapper.text()).toContain('HTTP 503')
 expect(wrapper.get('[data-testid="import-next-retry"]').text()).toContain('admin.autoRelogin.nextRetry 2')
 expect(wrapper.get('[data-testid="import-retry-count"]').text()).toContain('admin.autoRelogin.retryCount 1')
 expect(wrapper.text()).not.toContain('admin.oauthImport.retryExhausted')
})

it('shows exhausted retry budget on terminal failure and removes retry time', async () => {
 const failed = { ...live, done: true, rows: [{ ...live.rows[0], state: 'failed', reason: 'auth_http_error', retry_count: 2 }] }
 get.mockImplementation(async (url: string) => ({ data: url.endsWith('capability') ? { available: true } : failed }))
 const wrapper = mount(OAuthImportDialog, { props: { proxies: [], groups: [] }, global })
 await flushPromises()
 expect(wrapper.text()).toContain('admin.oauthImport.progress 1 1')
 expect(wrapper.get('[data-testid="import-retry-count"]').text()).toContain('admin.autoRelogin.retryCount 2')
 expect(wrapper.text()).toContain('admin.oauthImport.retryExhausted')
 expect(wrapper.find('[data-testid="import-next-retry"]').exists()).toBe(false)
 expect(wrapper.text()).not.toContain('admin.autoRelogin.states.retry_wait')
})
