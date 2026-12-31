<template>
  <BaseDialog :show="true" :title="t('admin.autoRelogin.title')" width="wide" @close="close">
    <div class="space-y-4 text-sm">
      <p class="break-all font-medium">{{ account.name }}</p>
      <p>{{ t('admin.autoRelogin.description') }}</p>
      <p v-if="error || pollError" role="alert" class="input-error-text">{{ error || pollError }}</p>
      <LoadingSpinner v-if="!status && busy" />
      <template v-else-if="status">
        <div class="flex items-center justify-between gap-4">
          <label for="auto-relogin-enabled" class="input-label mb-0">{{ t('admin.autoRelogin.enable') }}</label>
          <Toggle id="auto-relogin-enabled" v-model="enabled" :disabled="busy" :aria-label="t('admin.autoRelogin.enable')" />
        </div>
        <p class="text-xs text-amber-700 dark:text-amber-400">{{ t('admin.autoRelogin.retention') }}</p>
        <p v-if="!account.proxy_id" class="text-amber-600">{{ t('admin.autoRelogin.proxyRequired') }}</p>
        <TextArea
          v-if="enabled"
          :id="`auto-relogin-data-${account.id}`"
          v-model="text"
          :label="status.has_credentials ? t('admin.autoRelogin.replace') : t('admin.autoRelogin.credentials')"
          :rows="3"
          autocomplete="off"
          autocapitalize="off"
          :spellcheck="false"
          :disabled="busy"
          :placeholder="t('admin.oauthImport.format')"
        />
        <div class="space-y-2 rounded-xl border border-gray-200 p-4 dark:border-dark-700" aria-live="polite">
          <StatusBadge :status="status.state === 'blocked' ? 'warning' : status.state === 'retry_wait' ? 'pending' : status.enabled ? 'active' : 'pending'" :label="t('admin.autoRelogin.states.' + status.state)" />
          <p v-if="status.state === 'retry_wait' && status.next_retry_at" class="input-hint" data-testid="relogin-next-retry">{{ t('admin.autoRelogin.nextRetry', { count: (status.retry_count ?? 0) + 1, time: formatDateTime(status.next_retry_at) }) }}</p>
          <p v-if="status.retry_count" class="input-hint" data-testid="relogin-retry-count">{{ t('admin.autoRelogin.retryCount', { count: status.retry_count }) }}</p>
          <p v-if="status.state === 'blocked' && (status.retry_count ?? 0) >= 2" class="input-hint">{{ t('admin.autoRelogin.retryExhausted') }}</p>
          <p v-if="status.reason" class="mt-1 text-amber-600">{{ reasonLabel(status.reason) }}</p>
          <p v-if="status.stage" class="input-hint">{{ t('admin.oauthImport.lastStage', { stage: t('admin.oauthImport.reasons.' + status.stage) }) }}</p>
          <p v-if="status.http_status" class="input-hint">HTTP {{ status.http_status }}</p>
          <details v-if="status.progress?.length" class="mt-2 text-xs text-gray-500 dark:text-dark-400">
            <summary class="cursor-pointer">{{ t('admin.oauthImport.stageHistory') }}</summary>
            <ol class="mt-2 space-y-1">
              <li v-for="(event, index) in status.progress" :key="index">{{ formatDateTime(event.at) }} · {{ t('admin.oauthImport.reasons.' + event.stage) }}</li>
            </ol>
          </details>
          <p v-if="status.last_attempt" class="mt-1 text-xs text-gray-500">{{ t('admin.autoRelogin.lastAttempt', { time: formatDateTime(status.last_attempt) }) }}</p>
          <p v-if="status.last_success" class="mt-1 text-xs text-gray-500">{{ t('admin.autoRelogin.lastSuccess', { time: formatDateTime(status.last_success) }) }}</p>
        </div>
        <p class="text-xs text-gray-500">{{ t('admin.autoRelogin.retryHint') }}</p>
      </template>
    </div>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-3">
      <button class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.close') }}</button>
      <button class="btn btn-secondary" :disabled="busy" @click="load(false)">{{ t('common.refresh') }}</button>
      <button class="btn btn-primary" :disabled="!canSave" @click="save">{{ t('common.save') }}</button>
      </div>
    </template>
  </BaseDialog>
  <TotpStepUpDialog :controller="stepUp" />
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import TextArea from '@/components/common/TextArea.vue'
import Toggle from '@/components/common/Toggle.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { autoRelogin, type AutoReloginStatus } from '@/api/admin/autoRelogin'
import { useStepUp, isStepUpCancelled } from '@/composables/useStepUp'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import type { Account } from '@/types'
const props = defineProps<{ account: Account }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const stepUp = useStepUp()
const status = ref<AutoReloginStatus | null>(null)
const enabled = ref(false), text = ref(''), busy = ref(false), error = ref('')
const saving = ref(false), pollError = ref('')
const canSave = computed(() => !busy.value && status.value && (!enabled.value || (props.account.proxy_id && (status.value.has_credentials || text.value.trim()))))
const importReasons = new Set(['workspace_unconfirmed', 'proxy_connection_failed', 'auth_navigation_timeout', 'auth_navigation_failed', 'browser_launch_failed', 'auth_page_stalled', 'captcha_required', 'federated_login', 'unsupported_verification', 'callback_not_received', 'worker_protocol_error', 'mail_poll_unavailable', 'auth_http_error'])
function reasonLabel(reason: string) { return t((importReasons.has(reason) ? 'admin.oauthImport.reasons.' : 'admin.autoRelogin.reasons.') + reason) }
let disposed = false
let revision = 0
let timer: ReturnType<typeof setTimeout> | undefined
function current(request: number) { return !disposed && request === revision }
function schedulePoll() {
  clearTimeout(timer)
  if (!disposed) timer = setTimeout(poll, 2000)
}
function acceptStatus(next: AutoReloginStatus, initialize = false) {
  if (!status.value || initialize) { enabled.value = next.enabled; error.value = '' }
  status.value = next
  pollError.value = ''
}
async function poll() {
  if (disposed) return
  if (busy.value) { schedulePoll(); return }
  const request = ++revision
  try {
    const next = await autoRelogin.get(props.account.id)
    if (current(request)) acceptStatus(next)
  } catch (e) {
    if (current(request)) pollError.value = extractApiErrorMessage(e, t('common.unknownError'))
  } finally { if (current(request)) schedulePoll() }
}
function report(e: unknown) { if (!isStepUpCancelled(e)) error.value = extractApiErrorMessage(e, t('common.unknownError')) }
function close() { if (!saving.value) { text.value = ''; emit('close') } }
async function load(initial: boolean) {
  const request = ++revision
  busy.value = true; error.value = ''
  try {
    const next = await autoRelogin.get(props.account.id)
    if (current(request)) acceptStatus(next, initial)
  } catch (e) { if (current(request)) report(e) }
  finally { if (current(request)) { busy.value = false; schedulePoll() } }
}
async function save() {
  if (!canSave.value) return
  const request = ++revision
  const id = props.account.id, enabledValue = enabled.value, input = enabledValue ? text.value : ''
  busy.value = true; saving.value = true; error.value = ''
  try {
    const next = await stepUp.run(() => {
      if (!current(request)) return Promise.reject(new Error('cancelled'))
      return autoRelogin.save(id, enabledValue, input)
    })
    if (current(request)) { acceptStatus(next, true); text.value = '' }
  } catch (e) { if (current(request)) report(e) }
  finally { if (current(request)) { busy.value = false; saving.value = false; schedulePoll() } }
}
watch(() => props.account.id, () => {
  ++revision; clearTimeout(timer); stepUp.onCancel()
  status.value = null; enabled.value = false; text.value = ''; saving.value = false; pollError.value = ''
  void load(true)
}, { immediate: true, flush: 'sync' })
onBeforeUnmount(() => { disposed = true; ++revision; clearTimeout(timer); text.value = ''; stepUp.onCancel() })
</script>
