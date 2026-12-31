<template>
  <BaseDialog :show="true" :title="t('admin.proxyGroups.exit')" @close="!busy && emit('close')">
    <div class="space-y-4 text-sm">
      <p>{{ t('admin.proxyGroups.scope', { count: ids.length }) }}</p>
      <p v-if="!ready && busy">{{ t('common.loading') }}</p>
      <button v-else-if="!ready" class="btn btn-secondary" @click="refresh()">
        {{ t('common.refresh') }}
      </button>
      <template v-else>
        <p v-if="unsupported.length" class="max-h-28 overflow-auto break-words text-amber-600">
          {{ t('admin.proxyGroups.unsupported', { ids: unsupported.join(', ') }) }}
        </p>
        <label class="block"
          >{{ t('admin.proxyGroups.exit') }}
          <select v-model="choice" :disabled="busy" class="input mt-1">
            <option v-if="ids.length > 1" :value="-1">{{ t('admin.proxyGroups.keep') }}</option>
            <option :value="0">{{ t('admin.proxyGroups.original') }}</option>
            <option v-for="group in groups" :key="group.id" :value="group.id" :disabled="!available(group)">
              {{ group.name }} {{ available(group) ? '' : t('admin.proxyGroups.unavailable') }}
            </option>
          </select>
        </label>
        <p class="text-xs text-gray-500">{{ t('admin.proxyGroups.policy') }}</p>
        <RouterLink v-if="!groups.length" to="/admin/proxy-groups" class="text-primary-600">{{
          t('admin.proxyGroups.create')
        }}</RouterLink>
      </template>
    </div>
    <template #footer>
      <button class="btn btn-secondary" :disabled="busy" @click="emit('close')">
        {{ t('common.cancel') }}
      </button>
      <button class="btn btn-primary ml-2" :disabled="!canSave" @click="save">{{ t('common.save') }}</button>
    </template>
  </BaseDialog>
  <TotpStepUpDialog :controller="stepUp" />
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { useProxyGroups } from '@/composables/useProxyGroups'
import type { ProxyGroup } from '@/api/admin/proxyGroups'

const props = defineProps<{ ids: number[] }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const choice = ref(-1)
const unsupported = ref<number[]>([])
const { api, groups, busy, ready, refresh, stepUp, run } = useProxyGroups(async (client, current) => {
  const result = await client.query([...props.ids])
  if (!current()) return
  unsupported.value = props.ids.filter((id) => !result[id]?.supported)
  choice.value = props.ids.length === 1 ? (result[props.ids[0]]?.group_id ?? 0) : -1
})

watch(() => props.ids.join(','), () => { void refresh() }, { flush: 'sync' })

function available(group: ProxyGroup) {
  return !unsupported.value.length && group.enabled && group.nodes.some((n) => n.enabled)
}
const canSave = computed(
  () =>
    ready.value &&
    !busy.value &&
    (choice.value === 0 || groups.value.some((g) => g.id === choice.value && available(g)))
)

async function save() {
  if (canSave.value && (await run(() => api.assign(props.ids, choice.value)))) emit('close')
}
</script>
