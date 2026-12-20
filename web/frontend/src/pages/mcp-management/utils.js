/** Shared display mappings for the MCP management page. */

export const CONNECTION_STATUS = {
    connected: { color: 'green', label: 'Connected' },
    connecting: { color: 'blue', label: 'Connecting' },
    disconnected: { color: 'amber', label: 'Disconnected' },
    disabled: { color: 'grey', label: 'Disabled' },
    error: { color: 'red', label: 'Connection failed' }
};

export function connectionMeta(status, t) {
    const key = String(status || '').toLowerCase();
    const meta = CONNECTION_STATUS[key];
    return meta ? { ...meta, label: t(`mcp.connections.${key}`, null, meta.label) }
        : { color: 'grey', label: status || t('mcp.originUnknown') };
}

export function transportOf(config) {
    if (!config) return 'http';
    return String(config.type || config.transport || (config.command ? 'stdio' : 'http')).toLowerCase();
}

export function toolKeyOf(tool) {
    if (!tool) return '';
    if (tool.is_external && tool.external_mcp) return `${tool.external_mcp}::${tool.name}`;
    return tool.name || '';
}

export function sourceLabel(tool, t) {
    if (!tool) return '—';
    return tool.is_external ? t('mcp.originExternal', { name: tool.external_mcp || t('mcp.originUnknown') }) : t('mcp.originInternal');
}

export function parseToolListInput(text) {
    return String(text || '')
        .split(/[\n,;]/)
        .map(item => item.trim())
        .filter(Boolean);
}
