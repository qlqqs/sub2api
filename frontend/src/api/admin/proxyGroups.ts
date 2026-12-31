import { apiClient } from '../client'

export const protocols = ['http', 'https', 'socks5', 'socks5h'] as const
export interface NodeInput {
  id: number
  name: string
  protocol: (typeof protocols)[number]
  host: string
  port: number
  username: string
  enabled: boolean
  password?: string
  clear_password?: boolean
}
export interface ProxyNode extends NodeInput {
  group_id: number
  has_password: boolean
  bindings: number
  active: number
}
export interface GroupInput {
  id: number
  name: string
  notes: string
  enabled: boolean
  revision: number
}
export interface ProxyGroup extends GroupInput {
  accounts: number
  nodes: ProxyNode[]
}
export interface Assignment {
  group_id: number
  supported: boolean
}

const base = '/admin'
const groups = base + '/proxy-groups'
const nodes = (g: ProxyGroup) => `${groups}/${g.id}/nodes`
export const proxyGroups = {
  list: async () => (await apiClient.get<ProxyGroup[]>(groups)).data,
  save: async (input: GroupInput) =>
    (await apiClient.put<{ id: number; revision: number }>(groups, input)).data,
  remove: (g: ProxyGroup) => apiClient.delete(`${groups}/${g.id}`, { params: { revision: g.revision } }),
  saveNodes: (g: ProxyGroup, inputs: NodeInput[]) =>
    apiClient.put(nodes(g), { revision: g.revision, nodes: inputs }),
  removeNode: (g: ProxyGroup, id: number) =>
    apiClient.delete(`${nodes(g)}/${id}`, { params: { revision: g.revision } }),
  reset: (g: ProxyGroup, id: number) =>
    apiClient.post(`${nodes(g)}/${id}/reset`, null, { params: { revision: g.revision } }),
  test: async (g: ProxyGroup, id: number) =>
    (await apiClient.post<{ latency_ms: number }>(`${nodes(g)}/${id}/test`)).data,
  query: async (ids: number[]) =>
    (
      await apiClient.post<Record<number, Assignment>>(base + '/inference-exits/query', {
        account_ids: ids
      })
    ).data,
  assign: (ids: number[], group: number) =>
    apiClient.put(base + '/inference-exits', { account_ids: ids, group_id: group })
}
