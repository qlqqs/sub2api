import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { parseProxyNodes } from '@/utils/proxyGroupImport'
import InferenceExitDialog from '@/components/admin/account/InferenceExitDialog.vue'
import ProxyGroupsView from '../ProxyGroupsView.vue'

enableAutoUnmount(afterEach)
const { get, post, put } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, post, put } }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string, v?: { ids?: string }) => key + (v?.ids || '') })
}))

const global = {
  stubs: {
    BaseDialog: { props: ['show'], template: '<div v-if="show"><slot/><slot name="footer"/></div>' },
    TotpStepUpDialog: true,
    AppLayout: { template: '<div><slot/></div>' },
    RouterLink: true,
    Icon: true
  }
}
const node = {
  id: 3,
  group_id: 4,
  username: 'name',
  has_password: true,
  protocol: 'https',
  host: 'host',
  port: 443,
  name: 'proxy',
  bindings: 1,
  enabled: true,
  active: 0
}
beforeEach(() => {
  vi.clearAllMocks()
  get.mockResolvedValue({
    data: [{ id: 4, name: 'group', revision: 1, enabled: true, accounts: 1, nodes: [node] }]
  })
  put.mockResolvedValue({ data: {} })
})

describe('native proxy administration', () => {
  it('preserves default ports and IPv6, reports only line numbers for errors and duplicates', () => {
    const result = parseProxyNodes(
      [
        'http://user:p%40ss@HOST:80',
        '',
        'http://user:other@host:80',
        'ftp://a:secret@host:21',
        'socks5h://[::1]:1080',
        'http://bad:70000',
        'https://host:443',
        'http://host:90/path',
        'http://name:bad%ZZ@host:90'
      ].join('\r\n'),
      []
    )
    expect(result.nodes).toHaveLength(3)
    expect(result.nodes[0]).toMatchObject({ host: 'host', port: 80, username: 'user', password: 'p@ss' })
    expect(result.nodes[1].host).toBe('::1')
    expect(result.invalid).toEqual([4, 6, 8, 9])
    expect(result.duplicates).toEqual([3])
    expect(parseProxyNodes('https://HOST:443', result.nodes).duplicates).toEqual([1])
  })

  it('shows existing assignment and only sends account and group IDs', async () => {
    post.mockResolvedValue({ data: { 12: { supported: true, group_id: 4 } } })
    const wrapper = mount(InferenceExitDialog, { props: { ids: [12] }, global })
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(1)
    expect(get).toHaveBeenCalledWith('/admin/proxy-groups')
    expect(post).toHaveBeenCalledWith('/admin/inference-exits/query', { account_ids: [12] })
    const select = wrapper.get('select')
    expect(select.element.value).toBe('4')
    await select.setValue('0')
    await wrapper.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(put).toHaveBeenCalledWith('/admin/inference-exits', { account_ids: [12], group_id: 0 })
    expect(wrapper.emitted('close')).toBeTruthy()
  })

  it('defaults bulk selection to no change and rejects mixed assignments', async () => {
    post.mockResolvedValue({
      data: { 12: { supported: true, group_id: 4 }, 15: { supported: false, group_id: 0 } }
    })
    const wrapper = mount(InferenceExitDialog, { props: { ids: [12, 15] }, global })
    await flushPromises()
    expect(wrapper.text()).toContain('unsupported15')
    expect(wrapper.get('select').element.value).toBe('-1')
    expect(wrapper.get('option[value="4"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('.btn-primary').attributes('disabled')).toBeDefined()
    expect(put).not.toHaveBeenCalled()
  })

  it('requires explicit confirmation before removing a node’s bindings', async () => {
    const wrapper = mount(ProxyGroupsView, { global })
    await flushPromises()
    const findButton = (text: string) => wrapper.findAll('button').find((b) => b.text() === text)!
    await findButton('admin.proxyGroups.reset').trigger('click')
    expect(post).not.toHaveBeenCalled()
    await findButton('common.confirm').trigger('click')
    await flushPromises()
    expect(post).toHaveBeenCalledWith('/admin/proxy-groups/4/nodes/3/reset', null, {
      params: { revision: 1 }
    })
  })
})

it('discards the old account assignment when selection changes during loading',async()=>{
 let finish!:(value:{data:Record<number,{supported:boolean;group_id:number}>})=>void
 post.mockReturnValueOnce(new Promise(resolve=>{finish=resolve}))
 const wrapper=mount(InferenceExitDialog,{props:{ids:[12]},global})
 expect(wrapper.find('select').exists()).toBe(false)
 post.mockResolvedValue({data:{15:{supported:true,group_id:0}}})
 await wrapper.setProps({ids:[15]});await flushPromises()
 finish({data:{12:{supported:false,group_id:4}}});await flushPromises()
 expect(wrapper.get('select').element.value).toBe('0')
 expect(wrapper.text()).not.toContain('unsupported15')
 expect(put).not.toHaveBeenCalled()
})
