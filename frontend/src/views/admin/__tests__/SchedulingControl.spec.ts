import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import SchedulingControlConfig from '@/components/admin/plugin/SchedulingControlConfig.vue'
import Select from '@/components/common/Select.vue'

enableAutoUnmount(afterEach)
const { get, put } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('@/stores', () => ({ useAuthStore: () => ({ isSimpleMode: false }) }))
vi.mock('@/api/client', () => ({ apiClient: { get, put } }))
vi.mock('vue-i18n', async original => ({ ...(await original<typeof import('vue-i18n')>()), useI18n: () => ({ t: (key: string) => key }) }))
const global = { stubs: { TotpStepUpDialog: true, Teleport: true, Transition: true } }
beforeEach(() => {
 vi.clearAllMocks()
 get.mockImplementation(async (url: string) => ({ data: url.endsWith('/config') ? { tiers: [{name: 'first', account_ids: [1]}, {name: 'second', account_ids: [2]}], probe_seconds: 60, priority_step: 10, weight_boost: 2 } : url.endsWith('/status') ? { healthy: true, message: 'ready', status_json: JSON.stringify({ active_tier: 0, accounts: [{id: 1, reason: 'active', priority: 0, load_factor: 10}, {id: 2, reason: 'standby', priority: 0, load_factor: 5}] }) } : {items: [{id:1,name:'Account one'}, {id:2,name:'Account two'}, {id:3,name:'Account three'}, {id:4,name:'Shadow',parent_account_id:1}], page_size:100,total:4} }))
 put.mockResolvedValue({data: {}})
})
it('reuses controls, excludes duplicate accounts, and saves tier order without an inference call', async () => {
 const wrapper = mount(SchedulingControlConfig, {props: {pluginId: 1}, global})
 await flushPromises()
 expect(wrapper.findAllComponents(Select)[0]!.props('options')).toEqual([{value:3,label:'Account three (#3)'}])
 const upButtons = wrapper.findAll('button').filter(button => button.text() === 'admin.schedulingControl.up')
 await upButtons[1]!.trigger('click')
 await wrapper.get('.btn-primary').trigger('click'); await flushPromises()
 expect(put).toHaveBeenCalledTimes(1)
 expect(put.mock.calls[0]).toEqual(['/admin/plugins/1/config', {tiers:[{name:'second',account_ids:[2]},{name:'first',account_ids:[1]}],probe_seconds:60,probe_model:'',priority_step:10,weight_boost:2}])
 expect(wrapper.text()).toContain('admin.schedulingControl.reasons.standby')
})
it('blocks empty tiers and allows adding an unassigned account', async () => {
 const wrapper=mount(SchedulingControlConfig,{props:{pluginId:1},global});await flushPromises()
 await wrapper.findAll('button').find(b=>b.text()==='admin.schedulingControl.addTier')!.trigger('click')
 expect(wrapper.get('.btn-primary').attributes('disabled')).toBeDefined()
 wrapper.findAllComponents(Select)[2]!.vm.$emit('update:modelValue',3);await flushPromises()
 await wrapper.findAll('button').filter(b=>b.text()==='common.add')[2]!.trigger('click')
 expect(wrapper.get('.btn-primary').attributes('disabled')).toBeUndefined()
 await wrapper.get('.btn-primary').trigger('click');await flushPromises()
 expect(put.mock.calls[0][1].tiers[2].account_ids).toEqual([3])
})
it('shows an application failure without claiming an active tier', async () => {
 const original=get.getMockImplementation()!
 get.mockImplementation(async (url:string)=>url.endsWith('/status') ? {data:{healthy:false,message:'manual override'}} : original(url))
 const wrapper=mount(SchedulingControlConfig,{props:{pluginId:1},global});await flushPromises()
 expect(wrapper.text()).toContain('manual override')
 expect(wrapper.text()).not.toContain('admin.schedulingControl.activeTier')
})

it('saves independent tiers for a shared account and includes empty groups', async () => {
  get.mockImplementation(async (url: string) => {
    if (url.endsWith('/config')) return { data: {group_tiers: {}} }
    if (url.endsWith('/scheduling-directory')) return { data: {
      groups: [{ id: 10, name: 'A', account_ids: [1] }, { id: 20, name: 'B', account_ids: [1,2] }, { id: 30, name: 'Empty', account_ids: [] }],
      accounts: [{ id: 1, name: 'Shared' }, { id: 2, name: 'Shadow', parent_account_id: 1 }]
    } }
    if (url.endsWith('/status')) return { data: { healthy: true, message: 'ready' } }
    return { data: { items: [{ id: 1, name: 'Shared', group_ids: [10,20] }, { id: 2, name: 'Shadow', parent_account_id: 1, group_ids: [20] }], page_size: 100, total: 2 } }
  })
  const wrapper = mount(SchedulingControlConfig, { props: { pluginId: 1, pluginVersion: '0.2.0' }, global })
  await flushPromises()
  const select = wrapper.getComponent(Select)
  expect(select.props('options').map(o => o.label)).toContain('Empty')
  expect((wrapper.get('#account-tier-1').element as HTMLInputElement).value).toBe('1')
  await wrapper.get('#account-tier-1').setValue('3')
  select.vm.$emit('update:modelValue', 20)
  await flushPromises()
  expect((wrapper.get('#account-tier-1').element as HTMLInputElement).value).toBe('1')
  expect(wrapper.get('#account-tier-2').exists()).toBe(true)
  await wrapper.get('#account-tier-1').setValue('2')
  select.vm.$emit('update:modelValue', 30)
  await flushPromises()
  expect(wrapper.text()).toContain('admin.schedulingControl.emptyGroup')
  await wrapper.get('.btn-primary').trigger('click')
  await flushPromises()
  expect(put.mock.calls[0][1].group_tiers).toEqual({10:{1:3},20:{1:2}})
})

it('provides a retry after initial configuration failure without showing default fields', async () => {
 get.mockRejectedValueOnce({ message: 'config unavailable' })
 const wrapper = mount(SchedulingControlConfig, { props: { pluginId: 1 }, global })
 await flushPromises()
 expect(wrapper.find('input').exists()).toBe(false)
 expect(wrapper.text()).not.toContain('admin.schedulingControl.scope')
 await wrapper.findAll('button').find(b => b.text() === 'common.refresh')!.trigger('click')
 await flushPromises()
 expect(wrapper.find('input').exists()).toBe(true)
 expect(wrapper.text()).not.toContain('config unavailable')
 expect(put).not.toHaveBeenCalled()
})
it('does not start directory loading or polling after a closed configuration resolves', async () => {
 let resolve!: (value: { data: object }) => void
 get.mockReturnValueOnce(new Promise(done => { resolve = done }))
 const wrapper = mount(SchedulingControlConfig, { props: { pluginId: 1, pluginVersion: '0.2' }, global })
 wrapper.unmount()
 resolve({ data: { group_tiers: {} } }); await flushPromises()
 expect(get).toHaveBeenCalledTimes(1)
})
