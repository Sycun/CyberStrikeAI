/**
 * Shared constants, time-range presets, and display helpers for C2 pages.
 */
import { Button, Space, Typography } from '@douyinfe/semi-ui';
import { useT } from '../../../lib/i18n';
import { translate } from '../../../lib/messages.js';
import { formatDateTime, relativeTime } from '../../../lib/format';
import './c2-shared.css';

const { Text } = Typography;

export const LISTENER_TYPES = [
    { value: 'http_beacon' },
    { value: 'https_beacon' },
    { value: 'tcp_reverse' },
    { value: 'websocket' }
];

export function listenerTypeLabel(t, value) {
    switch (value) {
        case 'http_beacon': return t('c2.listeners.typeLabels.http_beacon', null, 'HTTP Beacon');
        case 'https_beacon': return t('c2.listeners.typeLabels.https_beacon', null, 'HTTPS Beacon');
        case 'tcp_reverse': return t('c2.listeners.typeLabels.tcp_reverse', null, "TCP Reverse");
        case 'websocket': return t('c2.listeners.typeLabels.websocket', null, 'WebSocket');
        default: return value || '—';
    }
}

export function listenerTypeOptions(t) {
    return LISTENER_TYPES.map(item => ({ value: item.value, label: listenerTypeLabel(t, item.value) }));
}

export function listenerStatusLabel(t, status) {
    switch (status) {
        case 'running': return t('c2.listeners.running', null, "Running");
        case 'stopped': return t('c2.listeners.stopped', null, "Stopped");
        case 'error': return t('c2.listeners.statusError', null, "Error");
        default: return status || '—';
    }
}

export const HEARTBEAT_TYPES = new Set(['http_beacon', 'https_beacon', 'websocket']);

export const ONELINER_KINDS = {
    tcp_reverse: [
        { value: 'bash', label: 'Bash (/dev/tcp)' },
        { value: 'nc', label: 'Netcat (-e)' },
        { value: 'nc_mkfifo', label: 'Netcat (mkfifo)' },
        { value: 'python', label: 'Python' },
        { value: 'perl', label: 'Perl' },
        { value: 'powershell', label: 'PowerShell' }
    ],
    http_beacon: [{ value: 'curl_beacon', label: 'Curl Beacon (HTTP)' }],
    https_beacon: [{ value: 'curl_beacon', label: 'Curl Beacon (HTTP)' }],
    websocket: [{ value: 'curl_beacon', label: 'Curl Beacon (HTTP)' }]
};

export const TASK_TYPES = [
    { value: 'shell', label: 'shell' },
    { value: 'exec', label: 'exec' },
    { value: 'ls', label: 'ls' },
    { value: 'pwd', label: 'pwd' },
    { value: 'cd', label: 'cd' },
    { value: 'ps', label: 'ps' },
    { value: 'kill_proc', label: 'kill_proc' },
    { value: 'download', label: 'download' },
    { value: 'upload', label: 'upload' },
    { value: 'screenshot', label: 'screenshot' },
    { value: 'sleep', label: 'sleep' },
    { value: 'exit', label: 'exit' },
    { value: 'self_delete', label: 'self_delete' },
    { value: 'port_fwd', label: 'port_fwd' },
    { value: 'socks_start', label: 'socks_start' },
    { value: 'socks_stop', label: 'socks_stop' },
    { value: 'load_assembly', label: 'load_assembly' },
    { value: 'persist', label: 'persist' }
];

export function taskStatusOptions(t) {
    return [
        { value: 'queued', label: t('c2.tasks.queued', null, "Queued") },
        { value: 'sent', label: t('c2.tasks.sent', null, "Sent") },
        { value: 'running', label: t('c2.tasks.running', null, "Running") },
        { value: 'success', label: t('c2.tasks.success', null, "Success") },
        { value: 'failed', label: t('c2.tasks.failed', null, "Failed") },
        { value: 'cancelled', label: t('c2.tasks.cancelled', null, "Cancelled") }
    ];
}

export function eventLevelOptions(t) {
    return [
        { value: 'info', label: t('c2.events.info', null, "Info") },
        { value: 'warn', label: t('c2.events.warn', null, "Warning") },
        { value: 'critical', label: t('c2.events.critical', null, "Critical") }
    ];
}

export function eventCategoryOptions(t) {
    return [
        { value: 'listener', label: t('c2.events.listener', null, "Listener") },
        { value: 'session', label: t('c2.events.session', null, "Session") },
        { value: 'task', label: t('c2.events.task', null, "Task") },
        { value: 'payload', label: t('c2.events.payload', null, 'Payload') },
        { value: 'opsec', label: t('c2.events.opsec', null, 'OPSEC') }
    ];
}

export function sessionStatusOptions(t) {
    return [
        { value: 'active', label: t('c2.sessions.active', null, "Active") },
        { value: 'sleeping', label: t('c2.sessions.sleeping', null, "Sleeping") },
        { value: 'dead', label: t('c2.sessions.dead', null, "Dead") },
        { value: 'killed', label: t('c2.sessions.killed', null, "Terminated") }
    ];
}

/** Task/event polling interval: the requirements specify 5-second polling. */
export const POLL_INTERVAL = 5000;

export const TIME_PRESETS = [
    { value: '15m', ms: 15 * 60 * 1000 },
    { value: '1h', ms: 60 * 60 * 1000 },
    { value: '24h', ms: 24 * 60 * 60 * 1000 },
    { value: '7d', ms: 7 * 24 * 60 * 60 * 1000 },
    { value: 'all', ms: 0 }
];

function presetLabel(t, ns, value) {
    switch (value) {
        case '15m': return t(`c2.${ns}.preset15m`, null, 'Last 15 min');
        case '1h': return t(`c2.${ns}.preset1h`, null, 'Last 1 hour');
        case '24h': return t(`c2.${ns}.preset24h`, null, 'Last 24 hours');
        case '7d': return t(`c2.${ns}.preset7d`, null, 'Last 7 days');
        case 'all': return t(`c2.${ns}.presetAll`, null, 'All');
        default: return value;
    }
}

/** Quick time range → since (RFC3339); all returns an empty string. */
export function presetToSince(preset) {
    const item = TIME_PRESETS.find(entry => entry.value === preset);
    if (!item || !item.ms) return '';
    return new Date(Date.now() - item.ms).toISOString();
}

export function TimePresetBar({ value, onChange, ns = 'tasks' }) {
    const t = useT();
    return (
        <Space spacing={6} wrap className="c2-time-presets">
            <Text type="tertiary" size="small">{t('c2.tasks.timePresets', null, "Quick")}</Text>
            {TIME_PRESETS.map(preset => (
                <Button
                    key={preset.value}
                    size="small"
                    theme={preset.value === value ? 'solid' : 'borderless'}
                    type={preset.value === value ? 'primary' : 'tertiary'}
                    onClick={() => onChange(preset.value)}
                >
                    {presetLabel(t, ns, preset.value)}
                </Button>
            ))}
        </Space>
    );
}

export function formatDurationMs(ms) {
    const value = Number(ms);
    if (!Number.isFinite(value) || value <= 0) return '—';
    if (value < 1000) return translate('c2.fmt.durationMs', { n: Math.round(value) }, '{{n}}ms');
    if (value < 60_000) return translate('c2.fmt.durationSec', { n: (value / 1000).toFixed(1) }, "{{n}}s");
    return translate('c2.fmt.durationMin', { n: Math.round(value / 60_000) }, "{{n}}m");
}

export function TimeText({ value }) {
    const t = useT();
    if (!value) return <Text type="tertiary">—</Text>;
    return (
        <span className="c2-time-text" title={formatDateTime(value)}>
            {relativeTime(value, t)}
        </span>
    );
}

export function truncateMiddle(text, max = 42) {
    const value = String(text || '');
    if (value.length <= max) return value;
    const side = Math.floor((max - 1) / 2);
    return `${value.slice(0, side)}…${value.slice(value.length - side)}`;
}

export const LISTENER_STATUS_COLOR = { running: 'green', stopped: 'grey', error: 'red' };
export const TASK_STATUS_COLOR = {
    queued: 'amber', sent: 'blue', running: 'blue', success: 'green', failed: 'red', cancelled: 'grey'
};
export const SESSION_STATUS_COLOR = { active: 'green', sleeping: 'amber', dead: 'grey', killed: 'red' };
export const EVENT_LEVEL_COLOR = { info: 'blue', warn: 'amber', critical: 'red' };
