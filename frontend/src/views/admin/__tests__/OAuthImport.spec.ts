import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import OAuthImportDialog from '@/components/admin/account/OAuthImportDialog.vue'
import Select from '@/components/common/Select.vue'
import DataTable from '@/components/common/DataTable.vue'
import { previewImportRows, planImportProxies } from '@/utils/oauthImportProxies'
import type { Proxy } from '@/types'

enableAutoUnmount(afterEach)
const { get, post, del } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), del: vi.fn() }))
vi.mock('@/stores', () => ({ useAuthStore: () => ({ isSimpleMode: false }) }))
vi.mock('@/api/client', () => ({ apiClient: { get, post, delete: del } }))
vi.mock('vue-i18n', async original => ({ ...(await original<typeof import('vue-i18n')>()), useI18n: () => ({t: (key: string) => key}) }))
const global = {stubs: {BaseDialog: {template: '<div><slot/><slot name="footer"/></div>'}, TotpStepUpDialog: true, Teleport: true, Transition: true}}
const proxies = [101, 202, 303].map(id => ({ id, name: `Proxy ${id}`, host: 'proxy.example', port: id + 8000, status: 'active', protocol: 'http' })) as Proxy[]
const line = (email = 'demo@example.com') => `${email}----synthetic-password----JBSWY3DPEHPK3PXP----https://url.swyel.com/messages/synthetic/${email}`
const result = { id: 'synthetic-job', done: true, rows: [{ line: 1, email: 'demo@example.com', state: 'succeeded', account_id: 9 }] }
beforeEach(() => {
 vi.clearAllMocks()
 sessionStorage.clear()
 get.mockImplementation(async (url: string) => ({data: url.endsWith('capability') ? {available: true} : result}))
 post.mockResolvedValue({data: result})
})
describe('OAuth credential import', () => {
 it('submits once, clears credentials, and only retains the task ID', async () => {
  const wrapper = mount(OAuthImportDialog, {props: {proxies, groups: []}, global})
  await flushPromises()
  await wrapper.get('textarea').setValue(line())
  await selectProxies(wrapper, ['101'].map(Number))
  await wrapper.get('#oauth-import-priority').setValue('')
  expect(wrapper.get('.btn-primary').attributes('disabled')).toBeDefined()
  await wrapper.get('#oauth-import-concurrency').setValue('12')
  await wrapper.get('#oauth-import-priority').setValue('3')
  await wrapper.get('.btn-primary').trigger('click')
  await flushPromises()
  expect(post).toHaveBeenCalledTimes(1)
  expect(post.mock.calls[0][1].workspace_type).toBe('business')
  expect(post.mock.calls[0][1]).toMatchObject({concurrency:12,priority:3,proxy_mode:'sequential',proxy_ids:[101],proxy_assignments:[],group_ids:[]})
  expect(wrapper.text()).toContain('demo@example.com')
  expect(wrapper.text()).not.toContain('synthetic-password')
  expect(sessionStorage.getItem('oauth-import-job')).toBe('synthetic-job')
  expect(wrapper.emitted('imported')).toBeTruthy()
 })
 it('blocks start when the worker is unavailable', async () => {
  get.mockResolvedValue({data:{available:false}})
  const wrapper=mount(OAuthImportDialog,{props:{proxies,groups:[]},global})
  await flushPromises()
  await wrapper.get('textarea').setValue(line())
  await selectProxies(wrapper, ['101'].map(Number))
  expect(wrapper.get('.btn-primary').attributes('disabled')).toBeDefined()
  expect(wrapper.text()).toContain('admin.oauthImport.unavailable')
  expect(post).not.toHaveBeenCalled()
 })
 it('resumes an accepted task without resubmitting secrets',async()=>{
  sessionStorage.setItem('oauth-import-job','synthetic-job')
  const wrapper=mount(OAuthImportDialog,{props:{proxies,groups:[]},global})
  await flushPromises()
  expect(get).toHaveBeenCalledWith('/admin/openai/import-jobs/synthetic-job')
  expect(wrapper.text()).toContain('admin.oauthImport.states.succeeded')
  expect(post).not.toHaveBeenCalled()
 })
})

it('allows recovery when a running task is lost after a restart', async () => {
  get.mockImplementation(async (url: string) => {
    if (url.endsWith('capability')) return { data: { available: true } }
    throw { status: 404, message: 'task lost' }
  })
  post.mockResolvedValue({ data: { ...result, done: false, rows: [{ line: 1, email: 'demo@example.com', state: 'queued' }] } })
  const wrapper = mount(OAuthImportDialog, { props: { proxies, groups: [] }, global })
  await flushPromises()
  await wrapper.get('textarea').setValue(line())
  await selectProxies(wrapper, ['101'].map(Number))
  await wrapper.get('.btn-primary').trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('admin.oauthImport.reasons.task_interrupted')
  expect(wrapper.findAll('button').some(b => b.text() === 'admin.oauthImport.again')).toBe(true)
  expect(sessionStorage.getItem('oauth-import-job')).toBeNull()
})

it('retains manual assignments by email when rows move', async () => {
  const wrapper = mount(OAuthImportDialog, { props: { proxies, groups: [] }, global })
  await flushPromises()
  await wrapper.get('textarea').setValue(`${line('one@example.com')}\n${line('two@example.com')}`)
  await selectValue(wrapper, 'proxy-mode', 'manual')
  await selectValue(wrapper, 'manual-proxy-1', 101)
  expect(wrapper.get('.btn-primary').attributes('disabled')).toBeDefined()
  await selectValue(wrapper, 'manual-proxy-2', 202)
  await wrapper.get('textarea').setValue(`${line('two@example.com')}\n\n${line('one@example.com')}`)
  expect(selector(wrapper, 'manual-proxy-1').props('modelValue')).toBe(202)
  expect(selector(wrapper, 'manual-proxy-3').props('modelValue')).toBe(101)
  await wrapper.get('.btn-primary').trigger('click')
  await flushPromises()
  expect(post.mock.calls[0][1]).toMatchObject({ proxy_mode: 'manual', proxy_ids: [], proxy_assignments: [{ line: 1, email: 'two@example.com', proxy_id: 202 }, { line: 3, email: 'one@example.com', proxy_id: 101 }] })
})
it('preserves the chosen order when adding proxies after reordering', async () => {
  const wrapper = mount(OAuthImportDialog, { props: { proxies, groups: [] }, global })
  await flushPromises()
  await wrapper.get('textarea').setValue(line())
  await selectProxies(wrapper, ['101', '202'].map(Number))
  await wrapper.findAll('button[aria-label="admin.oauthImport.moveUp"]')[1]!.trigger('click')
  await selectProxies(wrapper, ['101', '202', '303'].map(Number))
  await wrapper.get('.btn-primary').trigger('click')
  await flushPromises()
  expect(post.mock.calls[0][1].proxy_ids).toEqual([202, 101, 303])
})
it('does not change a proxy automatically when it becomes unavailable', async () => {
  const wrapper = mount(OAuthImportDialog, { props: { proxies, groups: [] }, global })
  await flushPromises()
  await wrapper.get('textarea').setValue(line())
  await selectProxies(wrapper, ['101'].map(Number))
  await wrapper.setProps({ proxies: proxies.map(p => ({ ...p, status: p.id === 101 ? 'inactive' : 'active' })) as Proxy[] })
  expect(wrapper.get('.btn-primary').attributes('disabled')).toBeDefined()
  expect(wrapper.text()).toContain('admin.oauthImport.proxyUnavailable')
  expect(post).not.toHaveBeenCalled()
})
it('previews no credentials and follows the backend sequence including blank lines', () => {
  const preview = previewImportRows(`\ufeff${line('one@example.com')}\r\n\n${line('two@example.com')}\n${line('three@example.com')}`)
  expect(preview.rows.map(row => row.line)).toEqual([1, 3, 4])
  expect(JSON.stringify(preview)).not.toContain('synthetic-password')
  expect(planImportProxies(preview.rows, 'sequential', [202, 101], {}).map(row => row.proxy_id)).toEqual([202, 101, 202])
  expect(previewImportRows(`${line()}\n${line()}`).invalidLines).toEqual([2])
  expect(previewImportRows('invalid----secret').rows).toHaveLength(0)
})

function selector(wrapper: ReturnType<typeof mount>, id: string) {
  return wrapper.findAllComponents(Select).find(component => component.attributes('data-testid') === id)!
}
async function selectValue(wrapper: ReturnType<typeof mount>, id: string, value: string | number) {
  selector(wrapper, id).vm.$emit('update:modelValue', value)
  await flushPromises()
}
async function selectProxies(wrapper: ReturnType<typeof mount>, ids: number[]) {
  wrapper.findAllComponents(DataTable).find(component => component.props('selectable'))!.vm.$emit('update:selectedKeys', ids)
  await flushPromises()
}

it('adds workspace and update mode using shared controls without changing fixed proxy assignments', async () => {
 const wrapper=mount(OAuthImportDialog,{props:{proxies,groups:[]},global})
 await flushPromises()
 await wrapper.get('textarea').setValue(line())
 await selectProxies(wrapper,[101])
 const mode=wrapper.findAllComponents(Select).find(c=>c.props('id')==='oauth-import-existing-mode')!
 mode.vm.$emit('update:modelValue','update')
 await wrapper.get('#oauth-import-workspace').setValue('team-id')
 await wrapper.get('.btn-primary').trigger('click');await flushPromises()
 expect(post.mock.calls[0][1]).toMatchObject({existing_mode:'update',workspace_id:'team-id',proxy_mode:'sequential',proxy_ids:[101]})
 expect(post.mock.calls[0][1].auto_relogin).toBe(false)
})
it('reconciles uncertain saves without resubmitting credentials or starting authorization',async()=>{
 sessionStorage.setItem('oauth-import-job','recovered-job')
 const uncertain={id:'recovered-job',done:true,recovered:true,total_rows:3,rows:[{line:1,email:'demo@example.com',state:'unconfirmed',reason:'cache_sync_pending',action:'updated',account_id:9,workspace_id:'team-id',proxy_id:101}]}
 get.mockImplementation(async(url:string)=>({data:url.endsWith('capability')?{available:true}:uncertain}))
 post.mockResolvedValue({data:{...uncertain,rows:[{...uncertain.rows[0],state:'succeeded',reason:'',verification:'verified'}]}})
 const wrapper=mount(OAuthImportDialog,{props:{proxies,groups:[]},global});await flushPromises()
 expect(wrapper.text()).toContain('admin.oauthImport.recoveredHint')
 await wrapper.findAll('button').find(b=>b.text()==='admin.oauthImport.reconcile')!.trigger('click');await flushPromises()
 expect(post).toHaveBeenCalledTimes(1)
 expect(post.mock.calls[0]).toEqual(['/admin/openai/import-jobs/recovered-job/reconcile'])
 expect(wrapper.text()).toContain('admin.oauthImport.verified')
 expect(wrapper.find('textarea').exists()).toBe(false)
})

it('defaults to team workspace and submits a changed personal selection with a blank ID',async()=>{
 const wrapper=mount(OAuthImportDialog,{props:{proxies,groups:[]},global})
 await flushPromises()
 expect(selector(wrapper,'workspace-type').props('modelValue')).toBe('business')
 expect(selector(wrapper,'workspace-type').props('options')).toEqual([
  {value:'business',label:'admin.oauthImport.workspaceBusiness'},
  {value:'personal',label:'admin.oauthImport.workspacePersonal'}
 ])
 await wrapper.get('textarea').setValue(line())
 await selectProxies(wrapper,[101])
 await selectValue(wrapper,'workspace-type','personal')
 await wrapper.get('.btn-primary').trigger('click');await flushPromises()
 expect(post.mock.calls[0][1]).toMatchObject({workspace_type:'personal',workspace_id:'',proxy_ids:[101]})
})

describe('import dialog initial task lookup', () => {
 it('checks the saved task immediately and never flashes the form while waiting', async () => {
  sessionStorage.setItem('oauth-import-job', 'synthetic-job')
  let resolve!: (value: { data: typeof result }) => void
  get.mockReturnValue(new Promise(done => { resolve = done }))
  const wrapper = mount(OAuthImportDialog, { props: { proxies, groups: [] }, global })
  expect(get).toHaveBeenCalledWith('/admin/openai/import-jobs/synthetic-job')
  expect(wrapper.find('textarea').exists()).toBe(false)
  expect(wrapper.find('.btn-primary').exists()).toBe(false)
  expect(wrapper.find('[role="status"]').exists()).toBe(true)
  resolve({ data: result })
  await flushPromises()
  expect(wrapper.find('textarea').exists()).toBe(false)
  expect(wrapper.text()).toContain('admin.oauthImport.states.succeeded')
  expect(get).toHaveBeenCalledTimes(1)
  expect(post).not.toHaveBeenCalled()
 })
 it('keeps the saved task and offers retry after a temporary lookup failure', async () => {
  sessionStorage.setItem('oauth-import-job', 'synthetic-job')
  get.mockRejectedValueOnce({ status: 503, message: 'temporary lookup failure' })
  const wrapper = mount(OAuthImportDialog, { props: { proxies, groups: [] }, global })
  await flushPromises()
  expect(wrapper.find('textarea').exists()).toBe(false)
  expect(wrapper.find('.btn-primary').exists()).toBe(false)
  expect(sessionStorage.getItem('oauth-import-job')).toBe('synthetic-job')
  await wrapper.findAll('button').find(b => b.text() === 'common.refresh')!.trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('admin.oauthImport.states.succeeded')
  expect(wrapper.find('textarea').exists()).toBe(false)
  expect(post).not.toHaveBeenCalled()
 })
 it('clears a missing task and shows the form after the initial checks finish', async () => {
  sessionStorage.setItem('oauth-import-job', 'missing-job')
  get.mockImplementation(async (url: string) => {
   if (url.endsWith('capability')) return { data: { available: true } }
   throw { status: 404 }
  })
  const wrapper = mount(OAuthImportDialog, { props: { proxies, groups: [] }, global })
  expect(wrapper.find('textarea').exists()).toBe(false)
  await flushPromises()
  expect(sessionStorage.getItem('oauth-import-job')).toBeNull()
  expect(wrapper.find('textarea').exists()).toBe(true)
  expect(post).not.toHaveBeenCalled()
 })
 it('ignores a task lookup that finishes after closing the dialog', async () => {
  sessionStorage.setItem('oauth-import-job', 'synthetic-job')
  let resolve!: (value: { data: typeof result }) => void
  get.mockReturnValue(new Promise(done => { resolve = done }))
  const wrapper = mount(OAuthImportDialog, { props: { proxies, groups: [] }, global })
  wrapper.unmount()
  resolve({ data: result })
  await flushPromises()
  expect(wrapper.emitted('imported')).toBeUndefined()
  expect(get).toHaveBeenCalledTimes(1)
 })
})

it('loads new-import capability only after leaving a restored completed task', async () => {
 sessionStorage.setItem('oauth-import-job', 'synthetic-job')
 const wrapper = mount(OAuthImportDialog, { props: { proxies, groups: [] }, global })
 await flushPromises()
 expect(get).not.toHaveBeenCalledWith('/admin/openai/import-jobs/capability')
 await wrapper.findAll('button').find(b => b.text() === 'admin.oauthImport.again')!.trigger('click')
 await flushPromises()
 expect(get).toHaveBeenCalledWith('/admin/openai/import-jobs/capability')
 expect(sessionStorage.getItem('oauth-import-job')).toBeNull()
 expect(wrapper.find('textarea').exists()).toBe(true)
 await wrapper.get('textarea').setValue(line())
 await selectProxies(wrapper, [101])
 expect(wrapper.get('.btn-primary').attributes('disabled')).toBeUndefined()
 expect(post).not.toHaveBeenCalled()
})

it('accepts mixed three- and four-field rows while keeping secrets out of the preview', () => {
 const short = 'first@example.com----synthetic-password----JBSWY3DPEHPK3PXP'
 const preview = previewImportRows(`${short}\n${line('second@example.com')}\nthird@example.com----synthetic-password----JBSWY3DPEHPK3PXP----`)
 expect(preview.invalidLines).toEqual([])
 expect(preview.rows).toEqual([{ line: 1, email: 'first@example.com' }, { line: 2, email: 'second@example.com' }, { line: 3, email: 'third@example.com' }])
 expect(JSON.stringify(preview)).not.toContain('synthetic-password')
 expect(JSON.stringify(preview)).not.toContain('JBSWY3DPEHPK3PXP')
 expect(previewImportRows('first@example.com----synthetic-password').invalidLines).toEqual([1])
 expect(previewImportRows(`${short}--------`).invalidLines).toEqual([1])
})

it('submits three-field credentials using the existing proxy assignment and import flow', async () => {
 const wrapper = mount(OAuthImportDialog, { props: { proxies, groups: [] }, global })
 await flushPromises()
 const short = 'demo@example.com----synthetic-password----JBSWY3DPEHPK3PXP'
 await wrapper.get('textarea').setValue(short)
 await selectProxies(wrapper, [101])
 expect(wrapper.get('.btn-primary').attributes('disabled')).toBeUndefined()
 await wrapper.get('.btn-primary').trigger('click')
 await flushPromises()
 expect(post).toHaveBeenCalledTimes(1)
 expect(post.mock.calls[0][1]).toMatchObject({ text: short, proxy_mode: 'sequential', proxy_ids: [101] })
 expect(wrapper.text()).not.toContain('synthetic-password')
 expect(sessionStorage.getItem('oauth-import-job')).toBe('synthetic-job')
})
