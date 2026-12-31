import { apiClient } from '../client'
export interface AutoReloginStatus {
  account_id: number
  enabled: boolean
  has_credentials: boolean
  state: 'disabled' | 'ready' | 'running' | 'syncing' | 'succeeded' | 'blocked' | 'retry_wait'
  retry_count?: number
  next_retry_at?: string
  stage?: string
  progress?: Array<{ stage: string; at: string }>
  http_status?: number
  reason?: string
  proxy_id?: number
  last_attempt?: string
  last_success?: string
}
const url = (id: number) => `/admin/openai/accounts/${id}/auto-relogin`
export const autoRelogin = {
  get: async (id: number) => (await apiClient.get<AutoReloginStatus>(url(id))).data,
  save: async (id: number, enabled: boolean, text: string) =>
    (await apiClient.put<AutoReloginStatus>(url(id), { enabled, text })).data
}
