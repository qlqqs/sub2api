import { apiClient } from '../client'

export interface MathQuestion {
  question: string
  expected_answer: string
}
export interface PoolSettings extends MathQuestion {
  math_model: string
  math_reasoning_effort: string
  math_enabled: boolean
  poll_minutes: number
  questions: MathQuestion[]
  auto_relogin_enabled: boolean
}
export interface MathCheck extends MathQuestion {
  status: 'normal' | 'degraded' | 'inconclusive'
  actual_answer: string
  reason?: string
  http_status?: number
  model?: string
  reasoning_effort?: string
  checked_at: string
}
export type MathCheckSummary = Pick<MathCheck, 'status' | 'checked_at'>
export type MathSummaries = Record<string, MathCheckSummary[]>
export interface MathSummaryWindow {
  history: MathSummaries
  poll_minutes: number
  server_time: string
}
const historyURL = '/admin/accounts/pool-math-history'

export const poolSettings = {
  get: async () => (await apiClient.get<PoolSettings>('/admin/accounts/pool-settings')).data,
  save: async (settings: PoolSettings) =>
    (await apiClient.put<PoolSettings>('/admin/accounts/pool-settings', settings)).data,
  summaries: async (accountIDs: number[], signal?: AbortSignal) =>
    (await apiClient.post<MathSummaryWindow>(historyURL, { account_ids: accountIDs, summary_only: true, include_window: true }, { signal })).data,
  history: async (id: number, signal?: AbortSignal) => {
    const { data } = await apiClient.post<Record<string, MathCheck[]>>(historyURL, { account_ids: [id] }, { signal })
    return data[id] ?? []
  }
}
