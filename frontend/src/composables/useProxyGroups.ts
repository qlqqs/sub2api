import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { proxyGroups, type ProxyGroup } from '@/api/admin/proxyGroups'
import { useAppStore } from '@/stores'
import { extractApiErrorMessage } from '@/utils/apiError'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, useStepUp } from './useStepUp'

export function useProxyGroups(onLoad?: (api: typeof proxyGroups, current: () => boolean) => Promise<void>) {
  const { t } = useI18n()
  const app = useAppStore()
  const stepUp = useStepUp()
  const groups = ref<ProxyGroup[]>([])
  const busy = ref(true)
  let disposed = false
  let revision = 0
  const ready = ref(false)
  function report(error: unknown) {
    if (isStepUpCancelled(error)) return
    if (isStepUpBlocked(error)) {
      app.showError(
        t(
          stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN'
            ? 'stepUp.adminApiKeyForbidden'
            : 'stepUp.notEnabled'
        )
      )
    } else app.showError(extractApiErrorMessage(error, t('common.unknownError')))
  }

  async function refresh() {
    if (disposed || (busy.value && ready.value)) return
    const request = ++revision
    const current = () => !disposed && request === revision
    busy.value = true
    ready.value = false
    groups.value = []
    try {
      const [data] = await Promise.all([proxyGroups.list(), onLoad?.(proxyGroups, current)])
      if (!current()) return
      groups.value = data
      ready.value = true
    } catch (error) {
      if (current()) report(error)
    } finally {
      if (current()) busy.value = false
    }
  }

  async function run(action: () => Promise<unknown>, saved = true) {
    if (disposed || busy.value || !ready.value) return false
    busy.value = true
    try {
      await stepUp.run(() => disposed ? Promise.reject(new Error('cancelled')) : action())
      if (disposed) return false
      if (saved) app.showSuccess(t('common.saved'))
      return true
    } catch (error) {
      if (!disposed) report(error)
      return false
    } finally {
      busy.value = false
    }
  }
  onMounted(() => refresh())
  onBeforeUnmount(() => { disposed = true; ++revision; stepUp.onCancel() })
  return { api: proxyGroups, groups, busy, ready, refresh, stepUp, run }
}
