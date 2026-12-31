import { readWorkspacePagePayload, workspaceOwnershipKind } from './vendor/gpt-auth-bridge/workspace-page.mjs'

export function workspaceChoice(html, target = '', preference = '', fallbackCatalog = null) {
  const catalog = readWorkspacePagePayload(html) || fallbackCatalog
  return chooseWorkspace(catalog, target, preference)
}

export function chooseWorkspace(catalog, target = '', preference = '') {
  if (preference && !['personal', 'business'].includes(preference)) throw new Error('workspace_invalid')
  if (!catalog) return null
  if (catalog.workspaces.length > 100 || catalog.workspaces.some(w => !/^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$/.test(w.id))) throw new Error('workspace_invalid')
  const workspaces = catalog.workspaces.map(w => ({ id: w.id, kind: workspaceOwnershipKind(w.kind) || 'unknown' }))
  if (!workspaces.length) throw new Error('workspace_invalid')
  if (target) {
    const selected = workspaces.find(w => w.id === target)
    if (selected && preference && selected.kind !== preference) return { status: 'workspace_type_mismatch', workspaces }
    return selected ? { selected, workspaces } : { status: 'workspace_not_found', workspaces }
  }
  if (preference) {
    const candidates = workspaces.filter(w => w.kind === preference)
    if (candidates.length === 1) return { selected: candidates[0], workspaces }
    return { status: candidates.length ? 'workspace_required' : workspaces.some(w => w.kind === 'unknown') ? 'workspace_type_unconfirmed' : 'workspace_type_missing', workspaces }
  }
  const personal = workspaces.filter(w => w.kind === 'personal')
  const selected = workspaces.length === 1 ? workspaces[0] : personal.length === 1 ? personal[0] : null
  return selected ? { selected, workspaces } : { status: 'workspace_required', workspaces }
}

// Select only controls carrying an exact workspace ID. Names and page order
// cannot establish identity. Unknown page structures remain manual actions.
export async function selectWorkspace(page, selected) {
  const id = selected.id
  const select = page.locator('select[name="workspace_id"], select[name="workspaceId"], select[name="account_id"]').first()
  if (await select.isVisible().catch(() => false)) {
    if (!(await select.locator(`option[value="${id}"]`).count())) return false
    await select.selectOption(id)
    const submit = page.getByRole('button', { name: /^(continue|select|继续|选择)$/i }).first()
    if (await submit.isVisible().catch(() => false)) await submit.click()
    return true
  }
  for (const selector of [`button[data-workspace-id="${id}"]`, `button[name="workspace_id"][value="${id}"]`, `button[name="account_id"][value="${id}"]`]) {
    const button = page.locator(selector).first()
    if (await button.isVisible().catch(() => false)) { await button.click(); return true }
  }
  const radio = page.locator(`input[type="radio"][name="workspace_id"][value="${id}"]`).first()
  if (await radio.isVisible().catch(() => false)) {
    await radio.check()
    const submit = page.getByRole('button', { name: /^(continue|select|继续|选择)$/i }).first()
    if (await submit.isVisible().catch(() => false)) await submit.click()
    return true
  }
  return false
}
