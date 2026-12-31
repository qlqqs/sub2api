import { defineComponent } from 'vue'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useProxyGroups } from '../useProxyGroups'
const { list, showError, showSuccess, onCancel } = vi.hoisted(() => ({list:vi.fn(),showError:vi.fn(),showSuccess:vi.fn(),onCancel:vi.fn()}))
vi.mock('@/api/admin/proxyGroups',()=>({proxyGroups:{list}}))
vi.mock('@/stores',()=>({useAppStore:()=>({showError,showSuccess})}))
vi.mock('vue-i18n',()=>({useI18n:()=>({t:(key:string)=>key})}))
vi.mock('../useStepUp',()=>({useStepUp:()=>({run:(action:()=>Promise<unknown>)=>action(),onCancel}),isStepUpCancelled:()=>false,isStepUpBlocked:()=>false,stepUpBlockReason:()=>''}))
enableAutoUnmount(afterEach)
beforeEach(()=>vi.resetAllMocks())
function fixture(){let state!:ReturnType<typeof useProxyGroups>;const wrapper=mount(defineComponent({setup(){state=useProxyGroups();return{}},template:'<div/>'}));return{wrapper,state}}
it('keeps the newer refresh when responses arrive in reverse order',async()=>{
 let finish!:(data:unknown[])=>void
 list.mockReturnValueOnce(new Promise(resolve=>{finish=resolve}))
 const{state}=fixture()
 expect(state.busy.value).toBe(true)
 list.mockResolvedValue([{id:2,name:'latest'}])
 await state.refresh()
 finish([{id:1,name:'old'}]);await flushPromises()
 expect(state.groups.value.map(g=>g.id)).toEqual([2])
 expect(state.ready.value).toBe(true)
})
it('suppresses errors and clears verification after the owner is unmounted',async()=>{
 let fail!:(error:Error)=>void
 list.mockReturnValueOnce(new Promise((_,reject)=>{fail=reject}))
 const{wrapper}=fixture();wrapper.unmount()
 fail(new Error('late failure'));await flushPromises()
 expect(showError).not.toHaveBeenCalled()
 expect(onCancel).toHaveBeenCalledTimes(1)
})
