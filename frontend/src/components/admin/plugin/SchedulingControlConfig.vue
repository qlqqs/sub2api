<template>
  <div class="space-y-4 p-4 text-sm">
    <p>{{ t('admin.schedulingControl.description') }}</p>
    <p v-if="configLoaded" class="text-xs text-amber-700 dark:text-amber-400">{{ t(groupMode ? 'admin.schedulingControl.groupScope' : 'admin.schedulingControl.scope') }}</p>
    <p v-if="error || statusError" role="alert" class="input-error-text">{{ error || statusError }}</p>
    <p v-if="loading">{{ t('common.loading') }}</p>
    <button v-else-if="!configLoaded" class="btn btn-secondary" @click="load">{{ t('common.refresh') }}</button>
    <template v-else-if="configLoaded">
      <div class="grid gap-4 sm:grid-cols-2">
        <Input v-model="form.probe_seconds" type="number" :min="30" :max="3600" :label="t('admin.schedulingControl.probeSeconds')" :disabled="busy" />
        <Input v-model="form.probe_model" :label="t('admin.schedulingControl.probeModel')" :placeholder="t('admin.schedulingControl.defaultModel')" :disabled="busy" />
        <Input v-model="form.priority_step" type="number" :min="1" :max="100" :label="t('admin.schedulingControl.priorityStep')" :disabled="busy" />
        <Input v-model="form.weight_boost" type="number" :min="1" :max="10" :label="t('admin.schedulingControl.weightBoost')" :disabled="busy" />
      </div>
      <p class="text-xs text-gray-500">{{ t(groupMode ? 'admin.schedulingControl.groupProbeHint' : 'admin.schedulingControl.probeHint') }}</p>
      <button v-if="groupMode && !directoryReady" class="btn btn-secondary" :disabled="busy" @click="switchToGroups">{{ t('common.refresh') }}</button>
      <template v-else-if="groupMode">
        <label for="scheduling-group" class="input-label">{{ t('admin.schedulingControl.group') }}</label>
        <Select id="scheduling-group" v-model="selectedGroup" :options="groupOptions" searchable
          :aria-label="t('admin.schedulingControl.group')" :disabled="busy" />
        <DataTable v-if="groupAccounts.length" :columns="groupColumns" :data="groupAccounts" row-key="id" :expandable-actions="false">
          <template #cell-name="{ row }">
            {{ row.name }} <span class="text-xs text-gray-500">#{{ row.id }}</span>
          </template>
          <template #cell-tier="{ row }">
            <label class="sr-only" :for="'account-tier-' + row.id">{{ t('admin.schedulingControl.accountTier', { name: row.name }) }}</label>
            <Input :id="'account-tier-' + row.id" type="number" :min="1" :max="20" :step="1"
              :model-value="groupTiers[selectedGroup]?.[row.id] ?? 1" :disabled="busy"
              @update:model-value="setGroupTier(row.id, $event)" />
          </template>
        </DataTable>
        <p v-else class="text-sm text-gray-500">{{ t('admin.schedulingControl.emptyGroup') }}</p>
      </template>
      <template v-else>
        <button v-if="supportsGroups" class="btn btn-secondary" :disabled="busy" @click="switchToGroups">{{ t('admin.schedulingControl.useGroups') }}</button>
        <div v-for="(tier, index) in form.tiers" :key="tier.key" class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700">
          <div class="flex flex-wrap items-end gap-3">
            <Input v-model="tier.name" :label="t('admin.schedulingControl.tier', { n: index + 1 })" :disabled="busy" />
            <button class="btn btn-secondary" :disabled="busy || index === 0" @click="moveTier(index, -1)">{{ t('admin.schedulingControl.up') }}</button>
            <button class="btn btn-secondary" :disabled="busy || index === form.tiers.length - 1" @click="moveTier(index, 1)">{{ t('admin.schedulingControl.down') }}</button>
            <button class="btn btn-danger" :disabled="busy" @click="form.tiers.splice(index, 1)">{{ t('common.delete') }}</button>
          </div>
          <div class="flex flex-wrap items-end gap-3">
            <Select v-model="tier.selected" :options="availableOptions" searchable :placeholder="t('admin.schedulingControl.chooseAccount')" :disabled="busy" />
            <button class="btn btn-secondary" :disabled="busy || !tier.selected" @click="addAccount(tier)">{{ t('common.add') }}</button>
          </div>
          <DataTable :columns="columns" :data="tier.account_ids.map(id => ({ id, name: accountName(id) }))" :loading="false">
            <template #cell-actions="{ row }">
              <button class="btn btn-secondary" :disabled="busy" @click="tier.account_ids = tier.account_ids.filter(id => id !== row.id)">{{ t('common.delete') }}</button>
            </template>
          </DataTable>
        </div>
      </template>
      <div class="flex flex-wrap items-center justify-end gap-3">
        <span v-if="saved" role="status" class="text-xs text-emerald-600 dark:text-emerald-400">{{ t('common.saved') }}</span>
        <button v-if="!groupMode" class="btn btn-secondary" :disabled="busy || form.tiers.length >= 20" @click="addTier">{{ t('admin.schedulingControl.addTier') }}</button>
        <button class="btn btn-primary" :disabled="busy || !valid" @click="save">{{ t('common.save') }}</button>
      </div>
      <div v-if="status" class="space-y-2 rounded-xl border border-gray-200 p-4 dark:border-dark-700" aria-live="polite">
        <StatusBadge :status="status.healthy ? 'active' : 'warning'" :label="status.message" />
        <p v-if="!groupMode && activeTier !== null">{{ activeTier < 0 ? t('admin.schedulingControl.noActive') : t('admin.schedulingControl.activeTier', { n: activeTier + 1 }) }}</p>
        <DataTable v-if="!groupMode && decisions.length" :columns="statusColumns" :data="decisions" :loading="false" />
      </div>
    </template>
    <TotpStepUpDialog :controller="stepUp" />
  </div>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { PluginStatusResult, SchedulingDirectory } from '@/api/admin/plugins'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import DataTable from '@/components/common/DataTable.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { useStepUp, isStepUpCancelled } from '@/composables/useStepUp'
import { extractApiErrorMessage } from '@/utils/apiError'
const props = defineProps<{ pluginId: number; pluginVersion?: string }>()
const { t } = useI18n()
const stepUp = useStepUp()
interface Tier { key: number; name: string; account_ids: number[]; selected: number | null }
let nextKey = 0
const form = reactive({ tiers: [] as Tier[], probe_seconds: 60 as number | string, probe_model: '', priority_step: 10 as number | string, weight_boost: 2 as number | string })
const configLoaded = ref(false)
const statusError = ref('')
const loading = ref(true), busy = ref(false), error = ref('')
const accounts = ref<SchedulingDirectory['accounts']>([])
const supportsGroups = computed(() => {
  const [major, minor] = (props.pluginVersion || '0.1').split('.').map(Number)
  return major > 0 || (major === 0 && minor >= 2)
})
const groupMode = ref(false)
const directoryReady = ref(false)
const groupTiers = ref<Record<string, Record<string, number | string>>>({})
const groups = ref<SchedulingDirectory['groups']>([])
const saved = ref(false)
watch([form, groupTiers, groupMode], () => { saved.value = false }, { deep: true })
const selectedGroup = ref(0)
const groupOptions = computed(() => groups.value.map(group => ({
  value: group.id,
  label: group.id === 0 ? t('admin.schedulingControl.ungrouped') : group.name
})))
const groupAccounts = computed(() => {
  const ids = new Set(groups.value.find(group => group.id === selectedGroup.value)?.account_ids)
  return accounts.value.filter(account => ids.has(account.id))
})
const groupColumns = computed(() => [{ key: 'name', label: t('admin.schedulingControl.account') }, { key: 'tier', label: t('admin.schedulingControl.tierLabel') }])
function setGroupTier(account: number, value: string) {
  const entries = groupTiers.value[selectedGroup.value] ??= {}
  if (Number(value) === 1) delete entries[account]
  else entries[account] = value
  if (!Object.keys(entries).length) delete groupTiers.value[selectedGroup.value]
}
async function switchToGroups() {
  busy.value = true
  error.value = ''
  try {
    const directory = await adminAPI.plugins.schedulingDirectory(props.pluginId, abort.signal)
    if (disposed) return
    groups.value = directory.groups
    accounts.value = directory.accounts
    selectedGroup.value = groups.value.find(group => group.id !== 0)?.id ?? 0
    directoryReady.value = true
    groupMode.value = true
  } catch (e) { report(e) } finally { if (!disposed) busy.value = false }
}
const status = ref<PluginStatusResult | null>(null)
const activeTier = ref<number | null>(null)
const decisions = ref<Array<{ id: number; name: string; reason: string; priority: number; load_factor: number }>>([])
let timer: ReturnType<typeof setTimeout> | undefined
let disposed = false
const abort = new AbortController()
const columns = computed(() => [{ key: 'name', label: t('admin.schedulingControl.account') }, { key: 'actions', label: t('common.actions') }])
const statusColumns = computed(() => [{ key: 'name', label: t('admin.schedulingControl.account') }, { key: 'reason', label: t('common.status') }, { key: 'priority', label: t('admin.schedulingControl.priority') }, { key: 'load_factor', label: t('admin.schedulingControl.loadFactor') }])
const availableOptions = computed(() => {
  const used = new Set(form.tiers.flatMap(tier => tier.account_ids))
  return accounts.value.filter(a => !a.parent_account_id && !used.has(a.id)).map(a => ({ value: a.id, label: `${a.name} (#${a.id})` }))
})
const valid = computed(() => groupMode.value
  ? directoryReady.value && Object.values(groupTiers.value).every(entries => Object.values(entries).every(value => Number.isInteger(Number(value)) && Number(value) >= 1 && Number(value) <= 20))
  : form.tiers.every(tier => tier.name.trim() && tier.account_ids.length > 0) && form.tiers.flatMap(tier => tier.account_ids).length <= 200)
function accountName(id: number) { return accounts.value.find(a => a.id === id)?.name || `#${id}` }
function addTier() { form.tiers.push({ key: nextKey++, name: t('admin.schedulingControl.tier', { n: form.tiers.length + 1 }), account_ids: [], selected: null }) }
function moveTier(index: number, delta: number) { const [tier] = form.tiers.splice(index, 1); if (tier) form.tiers.splice(index + delta, 0, tier) }
function addAccount(tier: Tier) { if (tier.selected && !form.tiers.some(row => row.account_ids.includes(Number(tier.selected)))) tier.account_ids.push(Number(tier.selected)); tier.selected = null }
function report(e: unknown) { if (!disposed && !isStepUpCancelled(e)) error.value = extractApiErrorMessage(e, t('common.unknownError')) }
async function poll() {
  clearTimeout(timer)
  if (disposed) return
  try {
    const result = await adminAPI.plugins.status(props.pluginId)
    if (disposed) return
    statusError.value = ''
    status.value = result; activeTier.value = null; decisions.value = []
    if (!groupMode.value && result.status_json) {
      const data = JSON.parse(result.status_json)
      if (typeof data.active_tier === 'number') activeTier.value = data.active_tier
      if (Array.isArray(data.accounts)) decisions.value = data.accounts.map((row: { id: number; reason: string; priority: number; load_factor: number }) => ({ ...row, name: accountName(row.id), reason: t(`admin.schedulingControl.reasons.${row.reason}`) }))
    }
  } catch (e) { if (!disposed) statusError.value = extractApiErrorMessage(e, t('common.unknownError')) }
  finally { if (!disposed) timer = setTimeout(poll, 5000) }
}
async function save() {
  if (!valid.value || busy.value) return
  saved.value = false
  busy.value = true; error.value = ''
  try {
    await stepUp.run(() => adminAPI.plugins.saveConfig(props.pluginId, {
      ...(groupMode.value
        ? { group_tiers: Object.fromEntries(Object.entries(groupTiers.value).map(([group, entries]) => [group,
              Object.fromEntries(Object.entries(entries).map(([account, tier]) => [account, Number(tier)]))
            ])) }
        : { tiers: form.tiers.map(({ name, account_ids }) => ({ name, account_ids })) }),
      probe_seconds: Number(form.probe_seconds), probe_model: form.probe_model,
      priority_step: Number(form.priority_step), weight_boost: Number(form.weight_boost)
    }))
    if (!disposed) saved.value = true
  } catch (e) { report(e) } finally { if (!disposed) busy.value = false }
}
async function load() {
  loading.value = true; error.value = ''; accounts.value = []; form.tiers = []
  try {
    const config = await adminAPI.plugins.getConfig(props.pluginId)
    if (disposed) return
    form.probe_seconds = Number(config.probe_seconds || 60); form.probe_model = String(config.probe_model || '')
    form.priority_step = Number(config.priority_step || 10); form.weight_boost = Number(config.weight_boost || 2)
    if (Array.isArray(config.tiers)) form.tiers = config.tiers.map(tier => ({ key: nextKey++, name: tier.name, account_ids: [...tier.account_ids], selected: null }))
    if (supportsGroups.value && (config.group_tiers || !form.tiers.length)) {
      groupMode.value = true
      groupTiers.value = (config.group_tiers ?? {}) as typeof groupTiers.value
      await switchToGroups()
    } else {
      for (let page = 1; !disposed; page++) {
        const response = await adminAPI.accounts.list(page, 100, { platform: 'openai', type: 'oauth', lite: 'true' }, { signal: abort.signal })
        if (disposed) return
        accounts.value.push(...response.items.map(({id, name, parent_account_id}) => ({id, name, parent_account_id})))
        if (page * response.page_size >= response.total || response.items.length === 0) break
      }
    }
    if (disposed) return
    configLoaded.value = true
    if (!disposed) void poll()
  } catch (e) { report(e) } finally { if (!disposed) loading.value = false }
}
onMounted(load)
onBeforeUnmount(() => { disposed = true; abort.abort(); if (timer) clearTimeout(timer); stepUp.onCancel() })
</script>
