import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import PoolSettingsDialog from '@/components/admin/account/PoolSettingsDialog.vue'
import PoolMathBar from '@/components/admin/account/PoolMathBar.vue'
import PoolMathDetail from '@/components/admin/account/PoolMathDetail.vue'
import type { MathCheck } from '@/api/admin/poolSettings'

enableAutoUnmount(afterEach)
const { get, put, post } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, put, post } }))
vi.mock('vue-i18n', async original => ({ ...(await original<typeof import('vue-i18n')>()), useI18n: () => ({ t: (key: string) => key, te: () => true }) }))
const global = { stubs: { TotpStepUpDialog: true, Teleport: true, Transition: true } }

it('saves question rotation, interval and the pool-wide reauthorization switch together', async () => {
  get.mockResolvedValue({data: { math_enabled: false, poll_minutes: 5, question: '1+1', expected_answer: '2', auto_relogin_enabled: true }})
  put.mockResolvedValue({data: {}})
  const wrapper = mount(PoolSettingsDialog, { global })
  await flushPromises()
  expect(wrapper.get('#pool-math-model').element).toBeInstanceOf(HTMLInputElement)
  await wrapper.get('#pool-math-model').setValue('')
  expect(wrapper.get('.modal-footer .btn-primary').attributes('disabled')).toBeDefined()
  await wrapper.get('#pool-math-model').setValue(' custom-text-model ')
  await wrapper.get('#pool-math-enabled').trigger('click')
  await wrapper.get('#pool-math-poll').setValue('0')
  expect(wrapper.get('.modal-footer .btn-primary').attributes('disabled')).toBeDefined()
  await wrapper.get('#pool-math-poll').setValue('12')
  await wrapper.findAll('button').find(b => b.text() === 'admin.pool.add')!.trigger('click')
  await wrapper.get('#pool-question-1').setValue('7+7')
  await wrapper.get('#pool-answer-1').setValue('14')
  await wrapper.get('#pool-tab-auth').trigger('click')
  await wrapper.get('#pool-auth').trigger('click')
  await wrapper.get('.modal-footer .btn-primary').trigger('click')
  await flushPromises()
  expect(put).toHaveBeenCalledWith('/admin/accounts/pool-settings', {
    math_model: 'custom-text-model', math_reasoning_effort: 'low', math_enabled: true, poll_minutes: 12, question: '1+1', expected_answer: '2', questions: [
      {question: '1+1', expected_answer: '2'}, {question: '7+7', expected_answer: '14'}
    ], auto_relogin_enabled: false
  })
  expect(wrapper.emitted('close')).toHaveLength(1)
})

it('shows the current time slot and preserves each historical answer', async () => {
  const records: MathCheck[] = [
    {status: 'inconclusive', question: '2+3', actual_answer: '', expected_answer: '5', checked_at: '2026-09-01T10:01:00Z'},
    {status: 'degraded', question: '1+1', actual_answer: '3', expected_answer: '2', checked_at: '2026-09-01T10:00:00Z'}
  ]
  const bar = mount(PoolMathBar, { props: { name: 'Shared', records, pollMinutes: 1, now: Date.parse('2026-09-01T10:01:10Z') }, global })
  expect(bar.text()).toContain('admin.pool.states.inconclusive')
  expect(bar.findAll('.bg-red-500')).toHaveLength(1)
  expect(bar.findAll('.bg-amber-400')).toHaveLength(1)
  await bar.get('button').trigger('click')
  expect(bar.emitted('open')).toHaveLength(1)
  post.mockResolvedValue({ data: {1: records} })
  const modal = mount(PoolMathDetail, { props: {name: 'Shared', id: 1}, global })
  await flushPromises()
  expect(post).toHaveBeenCalledWith('/admin/accounts/pool-math-history', {account_ids:[1]}, expect.anything())
  await modal.findAll('button[aria-pressed]')[1]!.trigger('click')
  expect(modal.findAll('dd').map(d => d.text())).toEqual(['1+1','2','3'])
})

it('explains inconclusive results and shows bounded diagnostics without inventing an answer', async () => {
  post.mockResolvedValue({ data: { 1: [{ status: 'inconclusive', question: '1+1', expected_answer: '2', actual_answer: '', checked_at: '2026-12-29T13:34:54Z', reason: 'upstream_http_error', http_status: 403, model: 'mock-model' }] } })
  const modal = mount(PoolMathDetail, { props: { name: 'Synthetic', id: 1 }, global })
  await flushPromises()
  expect(modal.text()).toContain('admin.pool.inconclusiveHint')
  expect(modal.text()).toContain('admin.pool.reasons.upstream_http_error (HTTP 403)')
  expect(modal.text()).toContain('mock-model')
  expect(modal.findAll('dd').at(-1)!.text()).toBe('—')
  post.mockResolvedValue({ data: { 1: [{ status: 'inconclusive', question: '1+1', expected_answer: '2', actual_answer: '', checked_at: '2026-12-29T13:34:54Z' }] } })
  await modal.findAll('button').find(b => b.text() === 'common.refresh')!.trigger('click')
  await flushPromises()
  expect(modal.text()).toContain('admin.pool.reasons.unknown')
})

it('advances 24 time slots through empty periods without any new results', async () => {
  const now = Date.parse('2026-12-29T10:01:30Z')
  const records: MathCheck[] = [{ status: 'inconclusive', question: '', expected_answer: '', actual_answer: '', checked_at: '2026-12-29T10:01:05Z' }]
  const bar = mount(PoolMathBar, { props: { name: 'Timeline', records, now, pollMinutes: 1 }, global })
  const statuses = () => bar.findAll('[data-status]').map(cell => cell.attributes('data-status'))
  expect(statuses()).toHaveLength(24)
  expect(statuses().at(-1)).toBe('inconclusive')
  await bar.setProps({ now: now + 60000 })
  expect(statuses().at(-1)).toBe('empty')
  expect(statuses().at(-2)).toBe('inconclusive')
  expect(bar.text()).toContain('admin.pool.states.empty')
  await bar.setProps({ now: now + 24 * 60000 })
  expect(statuses().every(status => status === 'empty')).toBe(true)
  expect(bar.findAll('.bg-amber-400')).toHaveLength(0)
})

it('places checks by timestamp, keeps gaps and takes the latest result within each slot', async () => {
  const now = Date.parse('2026-12-29T10:04:30Z')
  const records = [
    { status: 'normal' as const, checked_at: '2026-12-29T10:00:01Z' },
    { status: 'degraded' as const, checked_at: '2026-12-29T10:00:20Z' },
    { status: 'inconclusive' as const, checked_at: '2026-12-29T10:04:10Z' },
    { status: 'normal' as const, checked_at: '2026-12-29T10:04:59Z' },
    { status: 'normal' as const, checked_at: 'invalid' }
  ]
  const bar = mount(PoolMathBar, { props: { name: 'Timeline', records, now, pollMinutes: 2 }, global })
  expect(bar.findAll('[data-status]').slice(-3).map(cell => cell.attributes('data-status'))).toEqual(['degraded', 'empty', 'inconclusive'])
  await bar.setProps({ pollMinutes: 1 })
  expect(bar.findAll('[data-status]').slice(-5).map(cell => cell.attributes('data-status'))).toEqual(['degraded', 'empty', 'empty', 'empty', 'inconclusive'])
})

it('does not close a later dialog when an old settings save resolves after unmount', async () => {
 get.mockResolvedValue({data: {math_enabled:false,poll_minutes:5,question:'1+1',expected_answer:'2',auto_relogin_enabled:false}})
 let finish!: (value: {data: object}) => void
 put.mockReturnValueOnce(new Promise(resolve => {finish=resolve}))
 const wrapper=mount(PoolSettingsDialog,{global});await flushPromises()
 await wrapper.get('.modal-footer .btn-primary').trigger('click');await flushPromises()
 wrapper.unmount();finish({data:{}});await flushPromises()
 expect(wrapper.emitted('close')).toBeUndefined()
})
