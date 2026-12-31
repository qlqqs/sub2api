import { computed, onScopeDispose, ref, watch, type Ref } from 'vue'
import { poolSettings, type MathSummaries } from '@/api/admin/poolSettings'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AccountListItem } from '@/types'

export function supportsPoolMath(row: Pick<AccountListItem, 'type' | 'platform'>) {
  return row.platform === 'openai' && row.type === 'oauth'
}

export function usePoolMathHistory(accounts: Ref<AccountListItem[]>, fallbackMessage: () => string) {
  const history = ref<MathSummaries>({})
  const error = ref('')
  const pollMinutes = ref(5)
  const now = ref(Date.now())
  let serverOffset = 0
  // One page-level clock advances every row even when no result is returned.
  const clock = setInterval(() => { now.value = Date.now() + serverOffset }, 1000)
  const ids = computed(() => [...new Set(accounts.value.filter(supportsPoolMath).map(row => row.parent_account_id || row.id))])
  let controller: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  async function refresh() {
    controller?.abort()
    clearTimeout(timer)
    const current = new AbortController()
    controller = current
    const visible = ids.value
    if (!visible.length) return
    try {
      const data: MathSummaries = {}
      for (let start = 0; start < visible.length; start += 100) {
        const batch = visible.slice(start, start + 100)
        const result = await poolSettings.summaries(batch, current.signal)
        if (current.signal.aborted) return
        if (Number.isInteger(result.poll_minutes) && result.poll_minutes >= 1 && result.poll_minutes <= 1440) {
          pollMinutes.value = result.poll_minutes
        }
        const serverTime = Date.parse(result.server_time)
        if (Number.isFinite(serverTime)) {
          serverOffset = serverTime - Date.now()
          now.value = serverTime
        }
        for (const id of batch) data[id] = result.history[id] ?? []
      }
      if (current.signal.aborted) return
      history.value = data
      error.value = ''
    } catch (e) {
      if (!current.signal.aborted) error.value = extractApiErrorMessage(e, fallbackMessage())
    } finally {
      if (!current.signal.aborted) timer = setTimeout(refresh, 30000)
    }
  }

  watch(() => ids.value.join(','), () => {
    error.value = ''
    const visible = new Set(ids.value)
    history.value = Object.fromEntries(Object.entries(history.value).filter(([id]) => visible.has(Number(id))))
    void refresh()
  }, { immediate: true })
  onScopeDispose(() => { controller?.abort(); clearTimeout(timer); clearInterval(clock) })
  return { history, error, now, pollMinutes, refresh }
}
