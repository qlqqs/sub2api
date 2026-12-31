export interface ImportPreviewRow { line: number; email: string }
export interface ImportProxyAssignment extends ImportPreviewRow { proxy_id: number }

// Keep only line numbers and email addresses in the preview. Credentials stay
// in the input buffer until it is submitted and cleared.
export function previewImportRows(text: string) {
  const rows: ImportPreviewRow[] = []
  const invalidLines: number[] = []
  const seen = new Set<string>()
  const lines = text.replace(/^\uFEFF/, '').split('\n')
  lines.forEach((raw, index) => {
    if (!raw.trim()) return
    const fields = raw.replace(/\r$/, '').split('----')
    const email = fields[0]?.trim() ?? ''
    if ((fields.length !== 3 && fields.length !== 4) || !email.includes('@') || /\s/.test(email) || !fields[1] || seen.has(email.toLowerCase())) {
      invalidLines.push(index + 1)
      return
    }
    seen.add(email.toLowerCase())
    rows.push({ line: index + 1, email })
  })
  return { rows, invalidLines, tooMany: rows.length + invalidLines.length > 100 }
}

export function planImportProxies(
  rows: ImportPreviewRow[], mode: 'manual' | 'sequential',
  proxyIDs: number[], manual: Record<string, number | undefined>
): ImportProxyAssignment[] {
  return rows.map((row, index) => ({
    ...row,
    proxy_id: mode === 'manual' ? (manual[row.email.toLowerCase()] ?? 0) : (proxyIDs[index % proxyIDs.length] ?? 0)
  }))
}
