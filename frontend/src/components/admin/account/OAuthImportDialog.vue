<template>
  <BaseDialog :show="true" :title="t('admin.oauthImport.title')" width="wide" @close="close">
    <div class="space-y-4">
      <p class="text-sm text-gray-600 dark:text-dark-300">{{ t('admin.oauthImport.description') }}</p>
      <p v-if="!loading && !initialLoadFailed && !job && !available" class="input-hint">{{ t('admin.oauthImport.unavailable') }}</p>
      <p v-if="error" role="alert" class="input-error-text">{{ error }}</p>
      <LoadingSpinner v-if="loading" />
      <template v-else-if="initialLoadFailed" />
      <template v-else-if="!job">
        <TextArea
          id="oauth-import-accounts"
          v-model="text"
          :label="t('admin.oauthImport.lines')"
          :rows="6"
          autocomplete="off"
          autocapitalize="off"
          :spellcheck="false"
          :disabled="busy || readingFile"
          :placeholder="t('admin.oauthImport.format')"
        />
        <FilePicker
          :files="selectedFiles"
          :label="t('admin.oauthImport.file')"
          :empty-text="t('admin.accounts.dataImportSelectFile')"
          hint="TXT (.txt)"
          accept=".txt,text/plain"
          :disabled="busy || readingFile"
          @select="readFile"
        />
        <div>
          <label for="oauth-import-proxy-mode" class="input-label">{{ t('admin.oauthImport.proxyMode') }}</label>
          <Select
            id="oauth-import-proxy-mode"
            v-model="proxyMode"
            data-testid="proxy-mode"
            :aria-label="t('admin.oauthImport.proxyMode')"
            :options="proxyModeOptions"
            :disabled="busy"
          />
        </div>
        <div>
          <label for="oauth-import-existing-mode" class="input-label">{{ t('admin.oauthImport.existingMode') }}</label>
          <Select id="oauth-import-existing-mode" v-model="existingMode" :options="existingModeOptions" :disabled="busy" :aria-label="t('admin.oauthImport.existingMode')" />
          <p v-if="existingMode === 'update'" class="input-hint">{{ t('admin.oauthImport.updateHint') }}</p>
        </div>
        <div>
          <label for="oauth-import-workspace-type" class="input-label">{{ t('admin.oauthImport.workspaceType') }}</label>
          <Select id="oauth-import-workspace-type" v-model="workspaceType" data-testid="workspace-type"
            :options="workspaceTypeOptions" :disabled="busy" :aria-label="t('admin.oauthImport.workspaceType')" />
          <p class="input-hint">{{ t('admin.oauthImport.workspaceTypeHint') }}</p>
        </div>
        <Input id="oauth-import-workspace" v-model="workspaceID" :label="t('admin.oauthImport.workspaceTarget')" :disabled="busy" autocomplete="off" />
        <p class="input-hint">{{ t('admin.oauthImport.workspaceHint') }}</p>
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <Input
            id="oauth-import-concurrency"
            v-model="concurrency"
            :label="t('admin.oauthImport.concurrency')"
            type="number"
            :min="1"
            :max="1000"
            :disabled="busy"
          />
          <Input
            id="oauth-import-priority"
            v-model="priority"
            :label="t('admin.oauthImport.priority')"
            type="number"
            :min="0"
            :disabled="busy"
          />
        </div>
        <fieldset :disabled="busy">
          <GroupSelector v-model="groupIDs" :groups="openAIGroups" platform="openai" />
          <p class="input-hint">{{ t('admin.oauthImport.groups') }}</p>
        </fieldset>
        <fieldset v-if="proxyMode === 'sequential'" data-testid="auto-proxies" :disabled="busy" class="space-y-2">
          <label class="input-label">{{ t('admin.oauthImport.proxyList') }}</label>
          <DataTable
            :columns="proxyColumns"
            :data="proxyRows"
            row-key="id"
            selectable
            :selected-keys="proxyIDs"
            :selection-label="(row) => proxyLabel(row.id)"
            :sticky-first-column="false"
            :sticky-actions-column="false"
            :expandable-actions="false"
            @update:selected-keys="updateProxySelection"
          >
            <template #cell-name="{ row }">
              <span class="font-medium text-gray-900 dark:text-white">{{ row.name }}</span>
              <p class="text-xs text-gray-500 dark:text-dark-400">{{ row.address }}</p>
              <span v-if="!isUsable(row.id)" class="badge badge-warning">{{ t('admin.oauthImport.proxyUnavailable') }}</span>
            </template>
            <template #cell-actions="{ row }">
              <div class="flex items-center justify-end gap-1">
                <button type="button" class="btn btn-secondary btn-icon" :disabled="busy || proxyIDs.indexOf(row.id) <= 0" :aria-label="t('admin.oauthImport.moveUp', { name: proxyLabel(row.id) })" @click="moveProxy(proxyIDs.indexOf(row.id), -1)">
                  <Icon name="chevronUp" size="sm" />
                </button>
                <button type="button" class="btn btn-secondary btn-icon" :disabled="busy || !proxyIDs.includes(row.id) || proxyIDs.indexOf(row.id) === proxyIDs.length - 1" :aria-label="t('admin.oauthImport.moveDown', { name: proxyLabel(row.id) })" @click="moveProxy(proxyIDs.indexOf(row.id), 1)">
                  <Icon name="chevronDown" size="sm" />
                </button>
              </div>
            </template>
          </DataTable>
          <p class="input-hint">{{ t('admin.oauthImport.sequenceHint') }}</p>
        </fieldset>
        <p v-if="!loginProxies.length" class="input-hint">{{ t('admin.oauthImport.noProxies') }}</p>
        <p v-if="preview.invalidLines.length" role="alert" class="input-error-text">{{ t('admin.oauthImport.invalidLines', { lines: preview.invalidLines.join(', ') }) }}</p>
        <p v-if="preview.tooMany" role="alert" class="input-error-text">{{ t('admin.oauthImport.tooMany') }}</p>
        <DataTable
          v-if="assignments.length"
          :columns="assignmentColumns"
          :data="assignments"
          row-key="email"
          :sticky-first-column="false"
          :sticky-actions-column="false"
        >
          <template #cell-email="{ value }"><span class="break-all">{{ value }}</span></template>
          <template #cell-proxy_id="{ row }">
            <Select
              v-if="proxyMode === 'manual'"
              :model-value="manualProxies[row.email.toLowerCase()]"
              :data-testid="`manual-proxy-${row.line}`"
              :aria-label="t('admin.oauthImport.assignedProxy') + ' ' + row.email"
              :options="manualProxyOptions(row.proxy_id)"
              :placeholder="t('admin.oauthImport.chooseProxy')"
              :disabled="busy"
              searchable
              @update:model-value="manualProxies[row.email.toLowerCase()] = Number($event)"
            />
            <span v-else>{{ proxyLabel(row.proxy_id) }}</span>
          </template>
        </DataTable>
        <p v-if="assignments.length && !validAssignments" class="input-hint">{{ t('admin.oauthImport.assignAll') }}</p>
        <p class="input-hint">{{ t('admin.oauthImport.fixedProxyHint') }}</p>
        <div class="flex items-center justify-between gap-4 border-t border-gray-200 pt-4 dark:border-dark-600">
          <div>
            <label class="input-label mb-0" for="oauth-import-auto-relogin">{{ t('admin.autoRelogin.enable') }}</label>
            <p v-if="autoReloginEnabled" class="input-hint">{{ t('admin.autoRelogin.retention') }}</p>
          </div>
          <Toggle id="oauth-import-auto-relogin" v-model="autoReloginEnabled" :aria-label="t('admin.autoRelogin.enable')" :disabled="busy" />
        </div>
        <p class="input-hint">{{ t('admin.oauthImport.hint') }}</p>
        <p class="input-hint">{{ t('admin.oauthImport.retryHint') }}</p>
      </template>
      <template v-else>
        <p v-if="job.recovered" class="input-hint" role="status">{{ t('admin.oauthImport.recoveredHint') }}</p>
        <p class="text-sm text-gray-700 dark:text-dark-300" aria-live="polite">{{ t('admin.oauthImport.progress', { finished: job.rows.filter(r => !['queued', 'running'].includes(r.state)).length, total: job.total_rows ?? job.rows.length }) }}</p>
        <DataTable :columns="resultColumns" :data="job.rows" row-key="line" :sticky-first-column="false" :sticky-actions-column="false">
          <template #cell-email="{ row }">
            <span class="break-all">{{ row.email }}</span>
            <p v-if="row.account_id" class="text-xs text-gray-500 dark:text-dark-400">#{{ row.account_id }}</p>
          </template>
          <template #cell-proxy_id="{ row }">{{ proxyLabel(row.proxy_id ?? 0) }}</template>
          <template #cell-workspace_id="{ row }">
            <span class="break-all">{{ row.workspace_id || '—' }}</span>
            <p v-for="workspace in row.workspaces || []" :key="workspace.id" class="input-hint break-all">{{ workspace.kind }} · {{ workspace.id }}</p>
          </template>
          <template #cell-state="{ row }">
            <StatusBadge :status="statusVariant(row.state)" :label="row.next_retry_at ? t('admin.autoRelogin.states.retry_wait') : t(`admin.oauthImport.states.${row.state}`)" />
            <p v-if="row.action === 'updated'" class="input-hint">{{ t('admin.oauthImport.credentialsUpdated') }}</p>
            <p v-if="row.verification === 'verified'" class="input-hint">{{ t('admin.oauthImport.verified') }}</p>
            <p v-if="row.reason" class="input-hint">{{ t(`admin.oauthImport.reasons.${row.reason}`) }}</p>
            <p v-if="row.next_retry_at" class="input-hint" data-testid="import-next-retry">{{ t('admin.autoRelogin.nextRetry', { count: (row.retry_count ?? 0) + 1, time: formatDateTime(row.next_retry_at) }) }}</p>
            <p v-if="row.retry_count" class="input-hint" data-testid="import-retry-count">{{ t('admin.autoRelogin.retryCount', { count: row.retry_count }) }}</p>
            <p v-if="row.state === 'failed' && (row.retry_count ?? 0) >= 2" class="input-hint">{{ t('admin.oauthImport.retryExhausted') }}</p>
            <p v-if="row.http_status" class="input-hint">HTTP {{ row.http_status }}</p>
            <p v-if="row.started_at" class="input-hint" data-testid="import-elapsed">{{ t('admin.oauthImport.elapsed', { time: elapsed(row.started_at, row.finished_at) }) }}</p>
            <p v-if="row.state === 'running' && row.progress?.length" class="input-hint" data-testid="import-stage-wait">{{ t('admin.oauthImport.stageElapsed', { time: elapsed(row.progress[row.progress.length - 1].at) }) }}</p>
            <p v-if="['failed', 'manual_required', 'cancelled'].includes(row.state) && row.stage" class="input-hint">{{ t('admin.oauthImport.lastStage', { stage: t(`admin.oauthImport.reasons.${row.stage}`) }) }}</p>
            <details v-if="row.progress?.length" class="mt-2 text-xs text-gray-500 dark:text-dark-400">
              <summary class="cursor-pointer">{{ t('admin.oauthImport.stageHistory') }}</summary>
              <ol class="mt-2 space-y-1">
                <li v-for="(event, index) in row.progress" :key="index">
                  {{ elapsed(row.started_at, event.at) }} · {{ t(`admin.oauthImport.reasons.${event.stage}`) }}
                </li>
              </ol>
            </details>
            <p v-if="row.warning" class="input-hint">{{ t(`admin.oauthImport.reasons.${row.warning}`) }}</p>
          </template>
        </DataTable>
        <p class="input-hint">{{ t(job.done ? 'admin.oauthImport.completedHint' : 'admin.oauthImport.background') }}</p>
      </template>
    </div>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-3">
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="close">{{ t('common.close') }}</button>
        <button v-if="!loading && !initialLoadFailed && job && !job.done" type="button" class="btn btn-secondary" :disabled="busy" @click="cancel">{{ t('admin.oauthImport.cancel') }}</button>
        <button v-if="!loading && !initialLoadFailed && job && !job.done && error" type="button" class="btn btn-secondary" @click="poll">{{ t('common.refresh') }}</button>
        <button v-if="!loading && !initialLoadFailed && canReconcile" type="button" class="btn btn-secondary" :disabled="busy" @click="reconcile">{{ t('admin.oauthImport.reconcile') }}</button>
        <button v-if="!loading && !initialLoadFailed && job?.done" type="button" class="btn btn-secondary" :disabled="busy" @click="reset">{{ t('admin.oauthImport.again') }}</button>
        <button v-if="!loading && initialLoadFailed" type="button" class="btn btn-secondary" :disabled="busy" @click="loadInitial">{{ t('common.refresh') }}</button>
        <button v-if="!loading && !initialLoadFailed && !job" type="button" class="btn btn-primary" :disabled="!canStart" @click="start">{{ t('admin.oauthImport.start') }}</button>
      </div>
    </template>
  </BaseDialog>
  <TotpStepUpDialog :controller="stepUp" />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import DataTable from '@/components/common/DataTable.vue'
import FilePicker from '@/components/common/FilePicker.vue'
import GroupSelector from '@/components/common/GroupSelector.vue'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import TextArea from '@/components/common/TextArea.vue'
import Toggle from '@/components/common/Toggle.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import type { SelectOption } from '@/components/common/Select.vue'
import type { Column } from '@/components/common/types'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { useStepUp, isStepUpCancelled } from '@/composables/useStepUp'
import { oauthImport, type OAuthImportJob } from '@/api/admin/oauthImport'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import { previewImportRows, planImportProxies } from '@/utils/oauthImportProxies'
import type { Proxy, Group } from '@/types'

const props = defineProps<{ proxies: Proxy[]; groups: Group[] }>()
const emit = defineEmits<{ close: []; imported: [] }>()
const { t } = useI18n()
const stepUp = useStepUp()
const available = ref(false), loading = ref(true), busy = ref(false), error = ref(''), text = ref('')
const job = ref<OAuthImportJob | null>(null)
const initialLoadFailed = ref(false)
const now = ref(Date.now())
let serverOffset = 0
const clock = setInterval(() => { now.value = Date.now() + serverOffset }, 1000)
function acceptJob(next: OAuthImportJob) {
  const serverTime = Date.parse(next.server_time || '')
  if (Number.isFinite(serverTime)) { serverOffset = serverTime - Date.now(); now.value = serverTime }
  job.value = next
}
function elapsed(start?: string, end?: string) {
  const started = Date.parse(start || '')
  const ended = end ? Date.parse(end) : now.value
  const seconds = Number.isFinite(started) && Number.isFinite(ended) ? Math.max(0, Math.floor((ended - started) / 1000)) : 0
  return `${Math.floor(seconds / 60)}m ${seconds % 60}s`
}
const selectedFiles = ref<File[]>([])
const readingFile = ref(false)
const groupIDs = ref<number[]>([]), concurrency = ref<number | string>(10), priority = ref<number | string>(1)
const loginProxies = computed(() => props.proxies.filter(p => p.status === 'active' && ['http', 'https'].includes(p.protocol)).sort((a, b) => a.id - b.id))
const autoReloginEnabled = ref(false)
const existingMode = ref<'skip' | 'update'>('skip')
const workspaceID = ref('')
const workspaceType = ref<'business' | 'personal'>('business')
const workspaceTypeOptions = computed<SelectOption[]>(() => [{ value: 'business', label: t('admin.oauthImport.workspaceBusiness') }, { value: 'personal', label: t('admin.oauthImport.workspacePersonal') }])
const existingModeOptions = computed<SelectOption[]>(() => [{ value: 'skip', label: t('admin.oauthImport.skipExisting') }, { value: 'update', label: t('admin.oauthImport.updateExisting') }])
const canReconcile = computed(() => job.value?.done && job.value.rows.some(row => row.state === 'unconfirmed' || ['created', 'updated'].includes(row.action || '')))
const proxyMode = ref<'manual' | 'sequential'>('sequential')
const proxyIDs = ref<number[]>([])
const manualProxies = ref<Record<string, number | undefined>>({})
const preview = computed(() => previewImportRows(text.value))
const assignments = computed(() => planImportProxies(preview.value.rows, proxyMode.value, proxyIDs.value, manualProxies.value))
const isUsable = (id: number) => loginProxies.value.some(proxy => proxy.id === id)
const validAssignments = computed(() => assignments.value.length > 0 && assignments.value.every(row => isUsable(row.proxy_id)) && (proxyMode.value !== 'sequential' || proxyIDs.value.every(isUsable)))
const validSettings = computed(() => (!workspaceID.value.trim() || /^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$/.test(workspaceID.value.trim())) && concurrency.value !== '' && priority.value !== '' && Number.isInteger(Number(concurrency.value)) && Number(concurrency.value) >= 1 && Number(concurrency.value) <= 1000 && Number.isInteger(Number(priority.value)) && Number(priority.value) >= 0)
const canStart = computed(() => available.value && !loading.value && !initialLoadFailed.value && !busy.value && !readingFile.value && validSettings.value && validAssignments.value && !preview.value.invalidLines.length && !preview.value.tooMany)
function proxyLabel(id: number) {
  if (!id) return t('admin.oauthImport.chooseProxy')
  const proxy = props.proxies.find(proxy => proxy.id === id)
  const label = proxy ? `${proxy.name} (${proxy.host}:${proxy.port})` : `#${id}`
  return isUsable(id) ? label : `${label} ${t('admin.oauthImport.proxyUnavailable')}`
}
function updateProxySelection(keys: Array<string | number>) {
  if (busy.value) return
  const selected = keys.map(Number)
  proxyIDs.value = [...proxyIDs.value.filter(id => selected.includes(id)), ...selected.filter(id => !proxyIDs.value.includes(id))]
}
function moveProxy(index: number, delta: number) {
  const target = index + delta
  if (busy.value || index < 0 || target < 0 || target >= proxyIDs.value.length) return
  const ids = [...proxyIDs.value]
  ;[ids[index], ids[target]] = [ids[target]!, ids[index]!]
  proxyIDs.value = ids
}
const openAIGroups = computed(() => props.groups.filter(group => group.platform === 'openai'))
const proxyModeOptions = computed<SelectOption[]>(() => [
  { value: 'sequential', label: t('admin.oauthImport.sequential') },
  { value: 'manual', label: t('admin.oauthImport.manual') }
])
const proxyColumns = computed<Column[]>(() => [
  { key: 'name', label: t('admin.accounts.proxy') },
  { key: 'order', label: t('admin.oauthImport.proxyOrder') },
  { key: 'actions', label: t('common.actions') }
])
const assignmentColumns = computed<Column[]>(() => [
  { key: 'line', label: t('admin.oauthImport.row') },
  { key: 'email', label: t('admin.oauthImport.email'), class: 'whitespace-normal' },
  { key: 'proxy_id', label: t('admin.oauthImport.assignedProxy'), class: 'whitespace-normal' }
])
const resultColumns = computed<Column[]>(() => [...assignmentColumns.value, { key: 'workspace_id', label: t('admin.oauthImport.workspace'), class: 'whitespace-normal' }, { key: 'state', label: t('admin.oauthImport.status'), class: 'whitespace-normal' }])
const proxyRows = computed(() => [...proxyIDs.value, ...loginProxies.value.map(proxy => proxy.id).filter(id => !proxyIDs.value.includes(id))].map(id => {
  const proxy = props.proxies.find(proxy => proxy.id === id)
  const order = proxyIDs.value.indexOf(id)
  return { id, name: proxy?.name ?? `#${id}`, address: proxy ? `${proxy.protocol}://${proxy.host}:${proxy.port}` : '', order: order >= 0 ? order + 1 : '—' }
}))
function manualProxyOptions(selected: number): SelectOption[] {
  const options: SelectOption[] = loginProxies.value.map(proxy => ({ value: proxy.id, label: proxyLabel(proxy.id) }))
  if (selected && !isUsable(selected)) options.push({ value: selected, label: proxyLabel(selected), disabled: true })
  return options
}
function statusVariant(state: string) {
  if (state === 'succeeded') return 'success'
  if (state === 'failed') return 'error'
  if (state === 'manual_required' || state === 'unconfirmed') return 'warning'
  return 'pending'
}
const storageKey = 'oauth-import-job'
let requestID = crypto.randomUUID()
let timer: ReturnType<typeof setTimeout> | undefined
let disposed = false
let jobRevision = 0
function currentJob(request: number) { return !disposed && request === jobRevision }
function report(e: unknown) { if (!isStepUpCancelled(e)) error.value = extractApiErrorMessage(e, t('common.unknownError')) }
function remember(id: string) { try { sessionStorage.setItem(storageKey, id) } catch { /* private browsing */ } }
function close() { if (!busy.value) {text.value = ''; selectedFiles.value = []; emit('close')} }
function reset() {
  if (busy.value) return
  ++jobRevision
  clearTimeout(timer)
  job.value = null; manualProxies.value = {}; error.value = ''; requestID = crypto.randomUUID()
  try { sessionStorage.removeItem(storageKey) } catch { /* private browsing */ }
  void loadInitial()
}
async function readFile(files: File[]) {
  const file = files[0]
  if (!file || busy.value || readingFile.value) return
  readingFile.value = true
  try {
    if (file.size > 256 * 1024) {error.value = t('admin.oauthImport.fileTooLarge'); return}
    const content = await file.text()
    if (!disposed) {text.value = content; selectedFiles.value = [file]}
  } catch (e) {if (!disposed) report(e)} finally {readingFile.value = false}
}
async function poll() {
  clearTimeout(timer)
  if (disposed || !job.value) return
  const id = job.value.id
  const request = ++jobRevision
  try {
    const next = await oauthImport.get(id)
    if (!currentJob(request)) return
    acceptJob(next); error.value = ''
    if (next.done) emit('imported')
    else timer = setTimeout(poll, 2000)
  } catch (e) {
    if (currentJob(request)) {
      report(e)
      if ((e as { status?: number }).status === 404 && job.value) {
        job.value = { ...job.value, done: true, rows: job.value.rows.map(row => ['queued', 'running'].includes(row.state) ? { ...row, state: 'failed', reason: 'task_interrupted', next_retry_at: undefined } : row) }
        try { sessionStorage.removeItem(storageKey) } catch { /* private browsing */ }
      } else if (job.value && !job.value.done && (e as { status?: number }).status !== 401 && (e as { status?: number }).status !== 403) {
        timer = setTimeout(poll, 5000)
      }
    }
  }
}
async function start() {
  if (!canStart.value) return
  const request = ++jobRevision
  clearTimeout(timer)
  const input = {
    id: requestID, text: text.value, proxy_mode: proxyMode.value, auto_relogin: autoReloginEnabled.value, existing_mode: existingMode.value, workspace_id: workspaceID.value.trim(), workspace_type: workspaceType.value,
    proxy_ids: proxyMode.value === 'sequential' ? [...proxyIDs.value] : [],
    proxy_assignments: proxyMode.value === 'manual' ? assignments.value.map(row => ({ ...row })) : [],
    group_ids: [...groupIDs.value], concurrency: Number(concurrency.value), priority: Number(priority.value)
  }
  busy.value = true; error.value = ''
  try {
    const result = await stepUp.run(() => currentJob(request) ? oauthImport.start(input) : Promise.reject(new Error('cancelled')))
    remember(result.id)
    if (!currentJob(request)) return
    acceptJob(result); text.value = ''; selectedFiles.value = []
    await poll()
  } catch (e) { if (currentJob(request)) report(e) } finally { if (!disposed) busy.value = false }
}
async function reconcile() {
  if (!job.value || busy.value) return
  const id = job.value.id, request = ++jobRevision
  clearTimeout(timer)
  busy.value = true; error.value = ''
  try {
    const next = await stepUp.run(() => currentJob(request) ? oauthImport.reconcile(id) : Promise.reject(new Error('cancelled')))
    if (currentJob(request)) { acceptJob(next); emit('imported') }
  } catch (e) { if (currentJob(request)) report(e) }
  finally { if (!disposed) busy.value = false }
}
async function cancel() {
  if (!job.value || busy.value) return
  const id = job.value.id, request = ++jobRevision
  clearTimeout(timer)
  busy.value = true
  try {
    await stepUp.run(() => currentJob(request) ? oauthImport.cancel(id) : Promise.reject(new Error('cancelled')))
    if (currentJob(request)) await poll()
  } catch (e) { if (currentJob(request)) report(e) }
  finally {
    if (!disposed) busy.value = false
    if (currentJob(request) && job.value && !job.value.done) timer = setTimeout(poll, 2000)
  }
}
async function loadInitial() {
  const request = ++jobRevision
  loading.value = true
  initialLoadFailed.value = false
  error.value = ''
  try {
    let id: string | null = null
    try { id = sessionStorage.getItem(storageKey) } catch { /* private browsing */ }
    if (id) {
      try {
        const next = await oauthImport.get(id)
        if (!currentJob(request)) return
        acceptJob(next)
        if (next.done) emit('imported')
        else timer = setTimeout(poll, 2000)
        return
      } catch (e) {
        if (!currentJob(request)) return
        if ((e as { status?: number }).status !== 404) throw e
        try { sessionStorage.removeItem(storageKey) } catch { /* private browsing */ }
      }
    }
    const capability = await oauthImport.capability()
    if (currentJob(request)) available.value = capability.available
  } catch (e) {
    if (currentJob(request)) { initialLoadFailed.value = true; report(e) }
  } finally {
    if (currentJob(request)) loading.value = false
  }
}
onMounted(loadInitial)

onBeforeUnmount(() => {disposed = true; ++jobRevision; clearTimeout(timer); clearInterval(clock); text.value = ''; selectedFiles.value = []; stepUp.onCancel()})
</script>
