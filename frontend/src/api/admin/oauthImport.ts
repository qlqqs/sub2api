import { apiClient } from '../client'

export interface OAuthImportRow {
  retry_count?: number
  next_retry_at?: string
  http_status?: number
  stage?: string
  started_at?: string
  finished_at?: string
  progress?: { stage: string; at: string }[]
  line: number
  email: string
  state: 'queued' | 'running' | 'succeeded' | 'skipped' | 'failed' | 'manual_required' | 'cancelled' | 'unconfirmed'
  reason?: string
  warning?: string
  proxy_id?: number
  account_id?: number
  workspace_id?: string
  workspace_kind?: string
  workspaces?: { id: string; kind: string }[]
  action?: 'created' | 'updated' | 'skipped'
  verification?: 'verified' | 'pending' | 'changed'
}
export interface OAuthImportJob { server_time?: string; id: string; done: boolean; rows: OAuthImportRow[]; recovered?: boolean; total_rows?: number }
export interface OAuthImportInput {
  id: string
  text: string
  proxy_mode: 'manual' | 'sequential'
  proxy_ids: number[]
  proxy_assignments: { line: number; email: string; proxy_id: number }[]
  group_ids: number[]
  concurrency: number
  priority: number
  auto_relogin?: boolean
  existing_mode?: 'skip' | 'update'
  workspace_id?: string
  workspace_type?: 'business' | 'personal'
}
const path = '/admin/openai/import-jobs'
export const oauthImport = {
  capability: async () => (await apiClient.get<{ available: boolean }>(`${path}/capability`)).data,
  start: async (input: OAuthImportInput) => (await apiClient.post<OAuthImportJob>(path, input)).data,
  get: async (id: string) => (await apiClient.get<OAuthImportJob>(`${path}/${id}`)).data,
  reconcile: async (id: string) => (await apiClient.post<OAuthImportJob>(`${path}/${id}/reconcile`)).data,
  cancel: async (id: string) => apiClient.delete(`${path}/${id}`)
}
