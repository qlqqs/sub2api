export default {
  proxyGroups: {
    title: 'Proxy groups',
    description: 'Manage inference routing for OpenAI OAuth accounts',
    exit: 'Inference exit',
    test: 'Test',
    enable: 'Enable',
    disable: 'Disable',
    scope: 'Selected {count} accounts. Sign-in, refresh and quota checks retain the original proxy.',
    unsupported:
      'Cannot assign this group. Only OpenAI OAuth accounts are supported. Check account IDs {ids}',
    keep: 'Leave unchanged',
    original: 'Use original proxy policy',
    unavailable: '(unavailable)',
    policy:
      'Sessions stay on their assigned node. Requests fail until that node recovers or an administrator changes the configuration.',
    assign: 'Assign exits in Accounts',
    empty: 'No proxy groups yet',
    create: 'Create group',
    edit: 'Edit group',
    summary: '{enabled}/{total} nodes enabled · {count} accounts',
    nodes: 'Nodes',
    add: 'Add node',
    editNode: 'Edit node',
    noNodes: 'Add or import nodes to get started',
    endpoint: 'Node / endpoint',
    activity: 'Active / bindings',
    reset: 'Reset bindings',
    bindingHint:
      'Active counts reflect current requests. Bindings include sessions and response IDs. Reset bindings before deleting a node.',
    notes: 'Notes',
    protocol: 'Protocol',
    host: 'Host or IP address',
    port: 'Port',
    username: 'Username',
    retain: 'Leave blank to keep',
    clear: 'Remove username and password',
    import: 'Import nodes',
    format:
      'One proxy URL per line. HTTP, HTTPS, SOCKS5 and SOCKS5H are supported. URL-encode special characters in credentials.',
    preview:
      '{count} valid nodes, up to 500 per batch. Resolve any invalid or duplicate entries before saving.',
    invalid: 'Invalid lines — {lines}',
    duplicates: 'Duplicate lines — {lines}',
    deleteGroupConfirm: 'Delete group “{name}” and its {count} nodes?',
    deleteNodeConfirm: 'Delete node “{name}”?',
    resetConfirm:
      'Remove {count} bindings from “{name}”? Sessions will be reassigned and previous response IDs may stop working.'
  }
}
