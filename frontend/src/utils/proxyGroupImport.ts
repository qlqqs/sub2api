import type { NodeInput } from '@/api/admin/proxyGroups'

function nodeKey(n: NodeInput) {
  return JSON.stringify([n.protocol, n.host.toLowerCase(), n.port, n.username])
}

export function parseProxyNodes(text: string, existing: NodeInput[]) {
  const nodes: NodeInput[] = []
  const invalid: number[] = []
  const duplicates: number[] = []
  const seen = new Set(existing.map(nodeKey))
  text.split(/\r?\n/).forEach((raw, index) => {
    const line = raw.trim()
    if (!line) return
    // Read the explicit port before URL normalization strips default ports.
    const match = /^(https?|socks5h?):\/\/(?:(\S+?):([^@\s]+)@)?(\[[\da-f:.]+\]|[a-z\d.-]+):(\d+)\/?$/i.exec(
      line
    )
    try {
      if (!match || /[/?#@\\]/.test((match[2] || '') + (match[3] || ''))) throw new Error()
      const port = Number(match[5])
      const protocol = match[1].toLowerCase() as NodeInput['protocol']
      let host = match[4].toLowerCase()
      if (host.startsWith('[')) {
        host = new URL('http://' + host).hostname.slice(1, -1)
      } else if (
        host.length > 253 ||
        host.split('.').some((label) => !/^[a-z\d]([a-z\d-]{0,61}[a-z\d])?$/.test(label))
      ) {
        throw new Error()
      }
      const username = decodeURIComponent(match[2] || '')
      const password = decodeURIComponent(match[3] || '')
      const encoder = new TextEncoder()
      if (
        !port ||
        port > 65535 ||
        encoder.encode(username).length > 512 ||
        encoder.encode(password).length > 1024
      )
        throw new Error()
      const node = {
        id: 0,
        name: (host + ':' + port).slice(0, 120),
        protocol,
        host,
        port,
        username,
        password,
        enabled: true
      }
      const key = nodeKey(node)
      if (seen.has(key)) duplicates.push(index + 1)
      else {
        seen.add(key)
        nodes.push(node)
      }
    } catch {
      // Never echo an input line or a URL parser exception containing credentials.
      invalid.push(index + 1)
    }
  })
  return { nodes, invalid, duplicates }
}
