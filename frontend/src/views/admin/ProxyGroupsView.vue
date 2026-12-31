<template>
  <AppLayout>
    <div class="space-y-5 text-sm text-gray-800 dark:text-gray-100">
      <div class="flex flex-wrap items-center gap-3">
        <h2 class="font-medium text-lg">{{ t('admin.proxyGroups.title') }}</h2>
        <button class="btn btn-secondary ml-auto" :disabled="busy" @click="refresh()">
          <Icon name="refresh" size="sm" class="mr-1" :class="{ 'animate-spin': busy }" />{{
            t('common.refresh')
          }}
        </button>
        <button class="btn btn-primary" :disabled="busy || !ready" @click="editGroup()">
          {{ t('admin.proxyGroups.create') }}
        </button>
      </div>
      <div v-if="!ready" class="card p-8 text-center">
        {{ busy ? t('common.loading') : t('common.tryAgain') }}
      </div>
      <template v-else>
        <div class="rounded-xl bg-primary-50 p-4 dark:bg-primary-900/20">
          {{ t('admin.proxyGroups.policy') }}
          <RouterLink to="/admin/accounts" class="ml-2 font-medium text-primary-600 dark:text-primary-400"
            >{{ t('admin.proxyGroups.assign') }} →</RouterLink
          >
        </div>
        <div v-if="!groups.length" class="card p-10 text-center text-gray-500">
          {{ t('admin.proxyGroups.empty') }}
        </div>
        <div v-else-if="group" class="grid items-start gap-4 lg:grid-cols-[15rem_minmax(0,1fr)]">
          <nav class="card space-y-1 p-2">
            <button
              v-for="g in groups"
              :key="g.id"
              class="block w-full rounded-lg p-3 text-left hover:bg-gray-50 dark:hover:bg-dark-700"
              :class="{ 'bg-primary-50 dark:bg-primary-900/30': g.id === group.id }"
              :disabled="busy"
              :aria-pressed="g.id === group.id"
              @click="selected = g.id"
            >
              <span class="flex items-center gap-2 font-medium">
                <span
                  class="h-2 w-2 shrink-0 rounded-full"
                  :class="g.enabled ? 'bg-emerald-500' : 'bg-gray-400'"
                ></span>
                <span class="truncate">{{ g.name }}</span>
              </span>
              <span class="mt-1 block text-xs text-gray-500 dark:text-gray-400">
                {{
                  t('admin.proxyGroups.summary', {
                    count: g.accounts,
                    enabled: g.nodes.filter((n) => n.enabled).length,
                    total: g.nodes.length
                  })
                }}
              </span>
            </button>
          </nav>
          <section class="card min-w-0">
            <div class="flex flex-wrap items-center gap-2 p-4">
              <h2 class="break-all text-lg font-semibold">{{ group.name }}</h2>
              <span class="text-xs" :class="group.enabled ? 'text-emerald-600' : 'text-gray-500'">{{
                t(group.enabled ? 'common.enabled' : 'common.disabled')
              }}</span>
              <button class="btn btn-secondary btn-sm ml-auto" :disabled="busy" @click="editGroup(group)">
                {{ t('common.edit') }}
              </button>
              <button
                class="btn btn-secondary btn-sm text-red-600"
                :disabled="busy || !!group.accounts"
                @click="confirmAction('deleteGroup')"
              >
                {{ t('common.delete') }}
              </button>
              <p v-if="group.notes" class="w-full whitespace-pre-line break-words text-gray-500">
                {{ group.notes }}
              </p>
            </div>
            <div class="flex flex-wrap items-center gap-2 border-t border-gray-100 p-4 dark:border-dark-700">
              <h3 class="mr-auto font-medium">
                {{ t('admin.proxyGroups.nodes') }} ({{ group.nodes.length }})
              </h3>
              <button class="btn btn-secondary btn-sm" :disabled="busy" @click="mode = 'import'">
                {{ t('admin.proxyGroups.import') }}
              </button>
              <button class="btn btn-primary btn-sm" :disabled="busy" @click="editNode()">
                {{ t('admin.proxyGroups.add') }}
              </button>
            </div>
            <p v-if="!group.nodes.length" class="p-8 text-center text-gray-500">
              {{ t('admin.proxyGroups.noNodes') }}
            </p>
            <div v-else class="overflow-x-auto">
              <table class="block w-full text-left sm:table">
                <thead
                  class="hidden bg-gray-50 sm:table-header-group text-xs text-gray-500 dark:bg-dark-800 dark:text-gray-400"
                >
                  <tr>
                    <th class="px-4 py-3">{{ t('admin.proxyGroups.endpoint') }}</th>
                    <th>{{ t('common.status') }}</th>
                    <th class="px-3">{{ t('admin.proxyGroups.activity') }}</th>
                    <th class="px-4 text-right">{{ t('common.actions') }}</th>
                  </tr>
                </thead>
                <tbody class="block divide-y sm:table-row-group divide-gray-100 dark:divide-dark-700">
                  <tr v-for="n in group.nodes" :key="n.id" class="grid grid-cols-2 items-center sm:table-row">
                    <td class="col-span-2 break-all px-4 py-3 sm:min-w-40 sm:max-w-xs">
                      <span class="font-medium">{{ n.name }}</span>
                      <code class="block text-xs text-gray-500 dark:text-gray-400"
                        >{{ n.protocol }}://{{ n.host.includes(':') ? '[' + n.host + ']' : n.host }}:{{
                          n.port
                        }}</code
                      >
                      <span v-if="n.has_password" class="text-xs text-gray-500"
                        >{{ n.username }} · ••••••</span
                      >
                    </td>
                    <td class="whitespace-nowrap pl-4 text-xs sm:pl-0">
                      <span :class="n.enabled ? 'text-emerald-600' : 'text-gray-500'">{{
                        t(n.enabled ? 'common.enabled' : 'common.disabled')
                      }}</span>
                      <span v-if="tests[n.id]" class="block">{{ tests[n.id] }}</span>
                    </td>
                    <td class="whitespace-nowrap px-3 text-right tabular-nums sm:text-left">
                      <span class="mr-1 text-xs text-gray-500 sm:hidden">{{
                        t('admin.proxyGroups.activity')
                      }}</span>
                      {{ n.active < 0 ? '—' : n.active }} / {{ n.bindings }}
                    </td>
                    <td class="col-span-2 px-4 py-3">
                      <div
                        class="flex min-w-40 flex-wrap justify-between gap-x-3 gap-y-2 text-sm sm:justify-end sm:text-xs font-medium text-primary-600 dark:text-primary-400"
                      >
                        <button :disabled="busy" @click="probe(n)">{{ t('admin.proxyGroups.test') }}</button>
                        <button :disabled="busy" @click="editNode(n)">{{ t('common.edit') }}</button>
                        <button :disabled="busy" @click="toggle(n)">
                          {{ t(n.enabled ? 'admin.proxyGroups.disable' : 'admin.proxyGroups.enable') }}
                        </button>
                        <button
                          v-if="n.bindings"
                          class="text-amber-600"
                          :disabled="busy"
                          @click="confirmAction('reset', n)"
                        >
                          {{ t('admin.proxyGroups.reset') }}
                        </button>
                        <button
                          v-else
                          class="text-red-600"
                          :disabled="busy"
                          @click="confirmAction('deleteNode', n)"
                        >
                          {{ t('common.delete') }}
                        </button>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
              <p class="p-4 text-xs text-gray-500">{{ t('admin.proxyGroups.bindingHint') }}</p>
            </div>
          </section>
        </div>
      </template>
    </div>
    <BaseDialog :show="!!mode" :title="title" @close="!busy && close()">
      <form id="proxy-form" class="space-y-4 text-sm" @submit.prevent="submit">
        <fieldset :disabled="busy" class="space-y-4">
          <template v-if="mode === 'group'">
            <label class="block"
              >{{ t('common.name')
              }}<input v-model.trim="draft.name" required maxlength="120" class="input mt-1"
            /></label>
            <label class="block"
              >{{ t('admin.proxyGroups.notes')
              }}<textarea v-model="draft.notes" class="input mt-1" rows="3"></textarea>
            </label>
            <label class="flex items-center gap-2"
              ><input v-model="draft.enabled" type="checkbox" />{{ t('common.enabled') }}</label
            >
          </template>
          <template v-if="mode === 'node'">
            <label class="block"
              >{{ t('common.name')
              }}<input v-model.trim="node.name" required maxlength="120" class="input mt-1"
            /></label>
            <div class="grid grid-cols-3 gap-2">
              <label
                >{{ t('admin.proxyGroups.protocol') }}
                <select v-model="node.protocol" class="input mt-1">
                  <option v-for="p in protocols" :key="p">{{ p }}</option>
                </select>
              </label>
              <label class="col-span-2"
                >{{ t('admin.proxyGroups.host') }}<input v-model.trim="node.host" required class="input mt-1"
              /></label>
              <label
                >{{ t('admin.proxyGroups.port')
                }}<input
                  v-model.number="node.port"
                  type="number"
                  min="1"
                  max="65535"
                  required
                  class="input mt-1"
              /></label>
            </div>
            <div class="grid gap-3 sm:grid-cols-2">
              <label
                >{{ t('admin.proxyGroups.username')
                }}<input
                  v-model="node.username"
                  autocomplete="off"
                  :disabled="node.clear_password"
                  class="input mt-1"
              /></label>
              <label
                >{{ t('common.password')
                }}<input
                  v-model="node.password"
                  autocomplete="new-password"
                  type="password"
                  :disabled="node.clear_password"
                  :placeholder="hasPassword ? t('admin.proxyGroups.retain') : ''"
                  class="input mt-1"
              /></label>
            </div>
            <label v-if="hasPassword" class="flex items-center gap-2"
              ><input v-model="node.clear_password" type="checkbox" @change="node.password = ''" />{{
                t('admin.proxyGroups.clear')
              }}</label
            >
            <label class="flex items-center gap-2"
              ><input v-model="node.enabled" type="checkbox" />{{ t('common.enabled') }}</label
            >
          </template>
          <template v-if="mode === 'import'">
            <p>{{ t('admin.proxyGroups.format') }}</p>
            <textarea
              v-model="lines"
              rows="6"
              spellcheck="false"
              autocomplete="off"
              class="input font-mono"
              placeholder="https://user:pass@host:443"
            ></textarea>
            <p>{{ t('admin.proxyGroups.preview', { count: preview.nodes.length }) }}</p>
            <p v-if="preview.invalid.length" class="text-red-600">
              {{ t('admin.proxyGroups.invalid', { lines: preview.invalid.join(', ') }) }}
            </p>
            <p v-if="preview.duplicates.length" class="text-amber-600">
              {{ t('admin.proxyGroups.duplicates', { lines: preview.duplicates.join(', ') }) }}
            </p>
          </template>
        </fieldset>
      </form>
      <template #footer>
        <button class="btn btn-secondary" :disabled="busy" @click="close">{{ t('common.cancel') }}</button>
        <button
          class="btn btn-primary ml-2"
          type="submit"
          form="proxy-form"
          :disabled="busy || (mode === 'import' && !validImport)"
        >
          {{ t('common.save') }}
        </button>
      </template>
    </BaseDialog>
    <ConfirmDialog
      :show="!!pending"
      :title="t('common.confirm')"
      :message="pending?.message || ''"
      danger
      @cancel="pending = null"
      @confirm="execute"
    />
    <TotpStepUpDialog :controller="stepUp" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { useProxyGroups } from '@/composables/useProxyGroups'
import {
  protocols,
  type GroupInput,
  type NodeInput,
  type ProxyGroup,
  type ProxyNode
} from '@/api/admin/proxyGroups'
import { parseProxyNodes } from '@/utils/proxyGroupImport'
import { isStepUpBlocked, isStepUpCancelled } from '@/composables/useStepUp'

const { t } = useI18n()
const { api, groups, busy, ready, refresh, stepUp, run } = useProxyGroups()
const selected = ref(0)
const group = computed(() => groups.value.find((g) => g.id === selected.value) || groups.value[0])
const mode = ref<'group' | 'node' | 'import' | ''>('')
const draft = ref<GroupInput>({ id: 0, name: '', notes: '', revision: 0, enabled: true })
const node = ref<NodeInput>(blankNode())
const tests = ref<Record<number, string>>({})
const hasPassword = ref(false)
const lines = ref('')
const preview = computed(() => parseProxyNodes(lines.value, group.value?.nodes ?? []))
const validImport = computed(
  () =>
    preview.value.nodes.length > 0 &&
    preview.value.nodes.length <= 500 &&
    !preview.value.invalid.length &&
    !preview.value.duplicates.length
)
const title = computed(() => {
  if (mode.value === 'import') return t('admin.proxyGroups.import')
  if (mode.value === 'group') return t(draft.value.id ? 'admin.proxyGroups.edit' : 'admin.proxyGroups.create')
  return t(node.value.id ? 'admin.proxyGroups.editNode' : 'admin.proxyGroups.add')
})

function blankNode(): NodeInput {
  return {
    id: 0,
    name: '',
    protocol: 'http',
    host: '',
    port: 8080,
    username: '',
    password: '',
    enabled: true
  }
}
function editGroup(g?: ProxyGroup) {
  draft.value = {
    id: g?.id ?? 0,
    name: g?.name ?? '',
    notes: g?.notes ?? '',
    revision: g?.revision ?? 0,
    enabled: g?.enabled ?? true
  }
  mode.value = 'group'
}
function editNode(n?: ProxyNode) {
  node.value = { ...blankNode(), ...n }
  hasPassword.value = !!n?.has_password
  mode.value = 'node'
}
function close() {
  mode.value = ''
  lines.value = ''
  node.value = blankNode()
}
async function update(action: () => Promise<unknown>) {
  if (await run(action)) {
    close()
    await refresh()
  }
}
async function submit() {
  if (mode.value === 'group') {
    await update(async () => {
      selected.value = (await api.save(draft.value)).id
    })
  } else {
    if (mode.value === 'import' && !validImport.value) return
    const inputs = mode.value === 'import' ? preview.value.nodes : [node.value]
    await update(() => api.saveNodes(group.value, inputs))
    if (!mode.value) for (const n of inputs) delete tests.value[n.id]
  }
}
function toggle(n: ProxyNode) {
  return update(() => api.saveNodes(group.value, [{ ...n, enabled: !n.enabled }]))
}
async function probe(n: ProxyNode) {
  await run(async () => {
    try {
      const result = await api.test(group.value, n.id)
      tests.value[n.id] = result.latency_ms + ' ms · ' + new Date().toLocaleTimeString()
    } catch (error) {
      if (
        !isStepUpBlocked(error) &&
        !isStepUpCancelled(error) &&
        (error as { reason?: string }).reason === 'PROXY_PROBE_FAILED'
      ) {
        tests.value[n.id] = t('common.error') + ' · ' + new Date().toLocaleTimeString()
      }
      throw error
    }
  }, false)
}
const pending = ref<{ message: string; action: () => Promise<unknown> } | null>(null)
function confirmAction(kind: 'deleteGroup' | 'deleteNode' | 'reset', n?: ProxyNode) {
  const g = group.value
  const client = api
  pending.value = {
    message: t('admin.proxyGroups.' + kind + 'Confirm', {
      name: n?.name ?? g.name,
      count: n?.bindings ?? g.nodes.length
    }),
    action: () =>
      !n ? client.remove(g) : kind === 'reset' ? client.reset(g, n.id) : client.removeNode(g, n.id)
  }
}
function execute() {
  const next = pending.value
  pending.value = null
  if (next) void update(next.action)
}
</script>
