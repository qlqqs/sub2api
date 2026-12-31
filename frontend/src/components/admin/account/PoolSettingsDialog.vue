<template>
  <BaseDialog :show="true" :title="t('admin.pool.title')" width="wide" @close="close">
    <p v-if="error" role="alert" class="input-error-text mb-3">{{ error }}</p>
    <p v-if="loading">{{ t('common.loading') }}</p>
    <template v-if="form">
      <div role="tablist" :aria-label="t('admin.pool.title')" class="mb-4 flex gap-2 border-b border-gray-200 pb-2 dark:border-dark-700">
        <button v-for="key in tabs" :key="key" :id="'pool-tab-' + key" role="tab" :aria-controls="'pool-panel-' + key"
          :aria-selected="tab === key" :tabindex="tab === key ? 0 : -1"
          :class="['btn', tab === key ? 'btn-primary' : 'btn-secondary']"
          @click="tab = key" @keydown.left.prevent="switchTab" @keydown.right.prevent="switchTab">{{ t('admin.pool.' + key) }}</button>
      </div>
      <div v-show="tab === 'detection'" id="pool-panel-detection" role="tabpanel" aria-labelledby="pool-tab-detection" class="space-y-4">
        <div role="tablist" :aria-label="t('admin.pool.detection')" class="flex gap-2">
          <button id="pool-math-tab" role="tab" aria-controls="pool-math" aria-selected="true" class="btn btn-secondary">{{ t('admin.pool.math') }}</button>
          <button role="tab" disabled aria-selected="false" class="btn btn-secondary" :title="t('admin.pool.planned')">{{ t('admin.pool.image') }}</button>
        </div>
        <div id="pool-math" role="tabpanel" aria-labelledby="pool-math-tab" class="space-y-4">
          <div class="flex items-center justify-between gap-3">
            <label for="pool-math-enabled" class="input-label">{{ t('admin.pool.enableMath') }}</label>
            <Toggle id="pool-math-enabled" v-model="form.math_enabled" :aria-label="t('admin.pool.enableMath')" :disabled="saving" />
          </div>
          <Input id="pool-math-model" v-model="form.math_model" :maxlength="128"
            :label="t('admin.pool.model')" :hint="t('admin.pool.modelHint')" placeholder="gpt-6.3-astra" :disabled="saving" />
          <div class="space-y-1.5">
            <label for="pool-math-reasoning" class="input-label">{{ t('admin.pool.reasoning') }}</label>
            <Select id="pool-math-reasoning" v-model="form.math_reasoning_effort" :options="reasoningOptions"
              :aria-label="t('admin.pool.reasoning')" :disabled="saving" />
          </div>
          <Input id="pool-math-poll" v-model="interval" type="number" :min="1" :max="1440" :step="1"
            :label="t('admin.pool.poll')" :hint="t('admin.pool.pollHint')" :disabled="saving" />
          <div class="flex items-center justify-between">
            <h3 class="font-medium">{{ t('admin.pool.questions') }}</h3>
            <button class="btn btn-secondary" :disabled="saving || form.questions.length >= 32" @click="addQuestion">{{ t('admin.pool.add') }}</button>
          </div>
          <div v-for="(q, i) in form.questions" :key="i" class="space-y-3 rounded-xl border border-gray-200 p-3 dark:border-dark-700">
            <TextArea :id="'pool-question-' + i" v-model="q.question" :label="t('admin.pool.questionN', { n: i + 1 })" :rows="2" :disabled="saving" />
            <Input :id="'pool-answer-' + i" v-model="q.expected_answer" :label="t('admin.pool.expected')" :disabled="saving" />
            <button class="btn btn-secondary" :disabled="saving || form.questions.length === 1" @click="form.questions.splice(i, 1)">{{ t('common.delete') }}</button>
          </div>
        </div>
      </div>
      <div v-show="tab === 'auth'" id="pool-panel-auth" role="tabpanel" aria-labelledby="pool-tab-auth" class="space-y-2">
        <div class="flex items-center justify-between gap-3">
          <label for="pool-auth" class="input-label">{{ t('admin.pool.auth') }}</label>
          <Toggle id="pool-auth" v-model="form.auto_relogin_enabled" :disabled="saving" :aria-label="t('admin.pool.auth')" />
        </div>
        <p class="input-hint">{{ t('admin.pool.authHint') }}</p>
      </div>
    </template>
    <template #footer>
      <button class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
      <button v-if="!form && !loading" class="btn btn-secondary" @click="load">{{ t('common.refresh') }}</button>
      <button class="btn btn-primary" :disabled="!valid || saving" @click="save">{{ t('common.save') }}</button>
    </template>
  </BaseDialog>
  <TotpStepUpDialog :controller="stepUp" />
</template>
<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import { reasoningEffortOptionsForPlatform } from '@/views/admin/groupsReasoningEffort'
import Toggle from '@/components/common/Toggle.vue'
import TextArea from '@/components/common/TextArea.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { useStepUp, isStepUpCancelled } from '@/composables/useStepUp'
import { poolSettings, type PoolSettings } from '@/api/admin/poolSettings'
import { extractApiErrorMessage } from '@/utils/apiError'

const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const stepUp = useStepUp()
const reasoningOptions = reasoningEffortOptionsForPlatform('openai')
const tabs = ['detection', 'auth'] as const
const tab = ref<typeof tabs[number]>('detection')
const form = ref<PoolSettings>()
const interval = ref('')
const saving = ref(false)
const loading = ref(true)
let disposed = false
const error = ref('')
const valid = computed(() => {
  const minutes = Number(interval.value)
  return form.value?.questions.length && /^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$/.test(form.value.math_model.trim()) && reasoningOptions.some(option => option.value === form.value?.math_reasoning_effort) && Number.isInteger(minutes) && minutes >= 1 && minutes <= 1440 &&
    form.value.questions.every(q => q.question.trim() && [...q.question].length <= 2000 && q.expected_answer.trim() && [...q.expected_answer].length <= 256)
})
function close() { if (!saving.value) emit('close') }
async function switchTab() {
  tab.value = tab.value === 'auth' ? 'detection' : 'auth'
  await nextTick()
  document.getElementById('pool-tab-' + tab.value)?.focus()
}
function addQuestion() { form.value?.questions.push({question: '', expected_answer: ''}) }
async function load() {
  loading.value = true
  error.value = ''
  try {
    const settings = await poolSettings.get()
    if (disposed) return
    form.value = { ...settings, math_model: settings.math_model ?? 'gpt-6.3-astra', math_reasoning_effort: settings.math_reasoning_effort ?? 'low', questions: settings.questions?.length ? settings.questions : [{ question: settings.question, expected_answer: settings.expected_answer }] }
    interval.value = String(settings.poll_minutes)
  } catch (e) { if (!disposed) error.value = extractApiErrorMessage(e, t('common.unknownError')) }
  finally { if (!disposed) loading.value = false }
}
async function save() {
  if (!form.value || !valid.value || saving.value) return
  saving.value = true
  error.value = ''
  const questions = form.value.questions.map(q => ({question: q.question.trim(), expected_answer: q.expected_answer.trim()}))
  const payload = { ...form.value, math_model: form.value.math_model.trim(), ...questions[0], questions, poll_minutes: Number(interval.value) }
  try {
    await stepUp.run(() => poolSettings.save(payload))
    if (!disposed) emit('close')
  } catch (e) {
    if (!disposed && !isStepUpCancelled(e)) error.value = extractApiErrorMessage(e, t('common.unknownError'))
  } finally { saving.value = false }
}
onMounted(load)
onBeforeUnmount(() => { disposed = true; stepUp.onCancel() })
</script>
