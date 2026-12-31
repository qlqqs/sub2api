import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import FilePicker from '../FilePicker.vue'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
describe('shared import file picker', () => {
  it('forwards selected files and clears the native field for reselection', async () => {
    const wrapper = mount(FilePicker, { props: { files: [], accept: '.txt' } })
    const files = [new File(['first'], 'first.txt'), new File(['second'], 'second.txt')]
    const input = wrapper.get('input[type=file]')
    Object.defineProperty(input.element, 'files', { value: files, configurable: true })
    await input.trigger('change')
    expect(wrapper.emitted('select')).toEqual([[[files[0]]]])
    expect((input.element as HTMLInputElement).value).toBe('')
    await wrapper.setProps({ multiple: true })
    await input.trigger('change')
    expect(wrapper.emitted('select')?.[1]).toEqual([files])
  })
  it('ignores drops while disabled and preserves the existing drag/drop styling', async () => {
    const wrapper = mount(FilePicker, { props: { files: [], accept: '.txt', disabled: true } })
    const target = wrapper.get('.border-dashed')
    await target.trigger('drop', { dataTransfer: { files: [new File(['text'], 'input.txt')] } })
    expect(wrapper.emitted('select')).toBeUndefined()
    await wrapper.setProps({ disabled: false })
    await target.trigger('dragenter')
    expect(target.classes()).toContain('border-primary-400')
    await target.trigger('drop', { dataTransfer: { files: [new File(['text'], 'input.txt')] } })
    expect(wrapper.emitted('select')).toHaveLength(1)
    expect(target.classes()).toContain('border-gray-300')
  })
})
