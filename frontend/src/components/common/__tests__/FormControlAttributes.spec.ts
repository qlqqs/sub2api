import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import Input from '../Input.vue'
import TextArea from '../TextArea.vue'
import Toggle from '../Toggle.vue'
describe('shared form controls used by credential imports', () => {
  it('applies numeric bounds to the input itself', () => {
    const wrapper = mount(Input, { props: { modelValue: 10, type: 'number', min: 1, max: 1000, step: 1 } })
    expect(wrapper.get('input').attributes()).toMatchObject({ min: '1', max: '1000', step: '1' })
  })
  it('keeps secret textarea autocomplete and spellcheck disabled', () => {
    const wrapper = mount(TextArea, { props: { modelValue: '', autocomplete: 'off', autocapitalize: 'off', spellcheck: false } })
    expect(wrapper.get('textarea').attributes()).toMatchObject({ autocomplete: 'off', autocapitalize: 'off', spellcheck: 'false' })
  })
  it('does not toggle a disabled switch', async () => {
    const wrapper = mount(Toggle, { props: { modelValue: false, disabled: true } })
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    await wrapper.setProps({ disabled: false })
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('update:modelValue')).toEqual([[true]])
  })
})
