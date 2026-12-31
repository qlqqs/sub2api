<template>
  <BaseDialog :show="true" :title="t('admin.pool.history')" @close="emit('close')">
    <div class="space-y-3">
      <p class="font-medium">{{ name }}</p>
      <p v-if="error" role="alert" class="input-error-text">{{ error }}</p>
      <template v-if="selected">
        <div class="space-y-2 rounded-xl border border-gray-200 p-4 dark:border-dark-700" aria-live="polite">
          <div class="flex items-center gap-2">
            <StatusBadge :status="selected.status === 'normal' ? 'active' : selected.status === 'degraded' ? 'error' : 'warning'" :label="t('admin.pool.states.' + selected.status)" />
            <time class="text-xs text-gray-500" :datetime="selected.checked_at">{{ formatDateTime(selected.checked_at) }}</time>
          </div>
          <p v-if="selected.status === 'inconclusive'" class="text-sm text-amber-700 dark:text-amber-400">
            {{ t('admin.pool.inconclusiveHint') }}
          </p>
          <dl class="space-y-2 text-sm">
            <div v-if="selected.model">
              <dt class="input-label">{{ t('admin.pool.model') }}</dt>
              <dd class="break-words">{{ selected.model }}<span v-if="selected.reasoning_effort"> · {{ selected.reasoning_effort }}</span></dd>
            </div>
            <div v-if="selected.status === 'inconclusive'">
              <dt class="input-label">{{ t('admin.pool.reason') }}</dt>
              <dd class="break-words">{{ reasonText }}</dd>
            </div>
            <div v-for="field in fields" :key="field">
              <dt class="input-label">{{ t('admin.pool.' + field) }}</dt>
              <dd class="whitespace-pre-wrap break-words">{{ selected[field] || '—' }}</dd>
            </div>
          </dl>
        </div>
        <div class="flex flex-wrap gap-2">
          <button v-for="check in records" :key="check.checked_at" :aria-pressed="selected.checked_at === check.checked_at"
            :class="['btn text-xs', selected.checked_at === check.checked_at ? 'btn-primary' : 'btn-secondary']"
            @click="selectedAt = check.checked_at">{{ formatDateTime(check.checked_at) }} · {{ t('admin.pool.states.' + check.status) }}</button>
        </div>
      </template>
      <p v-else-if="!error" class="text-sm text-gray-500">{{ records ? t('admin.pool.empty') : t('common.loading') }}</p>
    </div>
    <template #footer>
      <button class="btn btn-secondary" :disabled="loading" @click="load">{{ t('common.refresh') }}</button>
      <button class="btn btn-secondary" @click="emit('close')">{{ t('common.close') }}</button>
    </template>
  </BaseDialog>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import { formatDateTime } from '@/utils/format'
import { poolSettings, type MathCheck } from '@/api/admin/poolSettings'
import { extractApiErrorMessage } from '@/utils/apiError'
const props = defineProps<{ name: string; id: number }>()
const emit = defineEmits<{ close: [] }>()
const { t, te } = useI18n()
const fields = ['question', 'expected_answer', 'actual_answer'] as const
const selectedAt = ref('')
const records = ref<MathCheck[]>()
const loading = ref(false)
const error = ref('')
const controller = new AbortController()
const selected = computed(() => records.value?.find(check => check.checked_at === selectedAt.value) ?? records.value?.[0])
const reasonText = computed(() => {
  const reason = selected.value?.reason
  const key = 'admin.pool.reasons.' + reason
  const text = reason && te(key) ? t(key) : t('admin.pool.reasons.unknown')
  const status = selected.value?.http_status
  return status && status >= 100 && status <= 599 ? `${text} (HTTP ${status})` : text
})
async function load() {
  loading.value = true
  error.value = ''
  try {
    records.value = await poolSettings.history(props.id, controller.signal)
  } catch (e) {
    if (!controller.signal.aborted) error.value = extractApiErrorMessage(e, t('common.unknownError'))
  } finally { loading.value = false }
}
onMounted(load)
onBeforeUnmount(() => controller.abort())
</script>
