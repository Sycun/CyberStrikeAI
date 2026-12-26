/**
 * C2 任务下发：POST /c2/tasks，支持直接下拉选择在线/历史会话（免手抄会话 ID），也兼容手动输入会话 ID。
 */
import { useEffect, useMemo, useState } from 'react';
import { Button, Input, Select, Space, Typography } from '@douyinfe/semi-ui';
import { Drawer, toastWarning } from '../../components/ui';
import { useT } from '../../lib/i18n';
import * as c2 from '../c2-sessions/components/c2-api';
import { TASK_TYPES } from '../c2-sessions/components/c2-shared';

const { Text } = Typography;

const COMMAND_TYPES = new Set(['shell', 'exec']);
const PATH_TYPES = new Set(['ls', 'download', 'cd']);

const fieldStyle = { display: 'flex', flexDirection: 'column', gap: 6, marginBottom: 14 };

export default function CreateTaskModal({ visible, defaultSessionId, onCancel, onSubmit, submitting }) {
    const t = useT();
    const [sessionId, setSessionId] = useState(defaultSessionId || '');
    const [taskType, setTaskType] = useState('shell');
    const [command, setCommand] = useState('');
    const [timeoutSeconds, setTimeoutSeconds] = useState('60');
    const [extra, setExtra] = useState('');
    const [sessions, setSessions] = useState([]);
    const [loadingSessions, setLoadingSessions] = useState(false);

    useEffect(() => {
        if (!visible) return undefined;
        let cancelled = false;
        setSessionId(defaultSessionId || '');
        setTaskType('shell');
        setCommand('');
        setTimeoutSeconds('60');
        setExtra('');
        setLoadingSessions(true);
        c2.listSessions({ limit: 200 })
            .then(payload => {
                if (!cancelled) setSessions(Array.isArray(payload?.sessions) ? payload.sessions : []);
            })
            .catch(() => {
                if (!cancelled) setSessions([]);
            })
            .finally(() => {
                if (!cancelled) setLoadingSessions(false);
            });
        return () => { cancelled = true; };
    }, [visible, defaultSessionId]);

    const sessionOptions = useMemo(() => {
        const list = sessions.map(item => {
            const host = item.hostname || item.id;
            const userIp = [item.username, item.internalIp || item.externalIp].filter(Boolean).join('@');
            const statusLabel = t(`c2.sessions.${item.status || 'active'}`, null, item.status || '');
            const summary = [host, userIp ? `(${userIp})` : '', statusLabel ? `[${statusLabel}]` : '', `· ${item.id}`]
                .filter(Boolean)
                .join(' ');
            return { value: item.id, label: summary };
        });
        if (sessionId && !list.some(item => item.value === sessionId)) {
            list.unshift({ value: sessionId, label: sessionId });
        }
        return list;
    }, [sessions, sessionId, t]);

    const handleSubmit = () => {
        const resolvedSessionId = String(sessionId || '').trim();
        if (!resolvedSessionId) {
            toastWarning(t('c2.tasks.labelSession', null, '请填写会话 ID'));
            return;
        }
        const payload = {};
        const trimmedCmd = String(command || '').trim();
        if (COMMAND_TYPES.has(taskType)) {
            payload.command = trimmedCmd;
            const timeout = Number(timeoutSeconds);
            if (Number.isFinite(timeout) && timeout > 0) payload.timeout_seconds = timeout;
        } else if (PATH_TYPES.has(taskType)) {
            payload.path = trimmedCmd;
        } else if (trimmedCmd) {
            payload.path = trimmedCmd;
        }
        const trimmedExtra = String(extra || '').trim();
        if (trimmedExtra) {
            try {
                Object.assign(payload, JSON.parse(trimmedExtra));
            } catch {
                payload.raw = trimmedExtra;
            }
        }
        onSubmit({
            session_id: resolvedSessionId,
            task_type: taskType || 'shell',
            payload,
            source: 'manual'
        });
    };

    return (
        <Drawer
            visible={visible}
            title={t('c2.tasks.createTitle', null, '下发任务')}
            footer={(
                <Space>
                    <Button onClick={onCancel}>{t('c2.tasks.cancelFilters', null, '取消')}</Button>
                    <Button theme="solid" type="primary" loading={submitting} onClick={handleSubmit}>
                        {t('c2.tasks.createSubmit', null, '下发')}
                    </Button>
                </Space>
            )}
            width={560}
            onCancel={onCancel}
        >
            <div style={fieldStyle}>
                <Text strong size="small">{t('c2.tasks.labelSession', null, '会话')} *</Text>
                <Select
                    key={`session-${loadingSessions ? 'loading' : sessions.length}`}
                    value={sessionId || undefined}
                    onSelect={value => setSessionId(value ? String(value) : '')}
                    onChange={value => setSessionId(value ? String(value) : '')}
                    placeholder="s_xxxxxxxx"
                    optionList={sessionOptions}
                    loading={loadingSessions}
                    motion={false}
                    filter
                    allowCreate
                    showClear
                    style={{ width: '100%' }}
                />
            </div>

            <div style={fieldStyle}>
                <Text strong size="small">{t('c2.tasks.labelType', null, '类型')}</Text>
                <Select
                    value={taskType}
                    onChange={value => setTaskType(value || 'shell')}
                    optionList={TASK_TYPES}
                    style={{ width: '100%' }}
                />
            </div>

            <div style={fieldStyle}>
                <Text strong size="small">
                    {COMMAND_TYPES.has(taskType) ? t('c2.tasks.labelCommand', null, '命令') : t('c2.tasks.labelPath', null, '路径')}
                </Text>
                <Input
                    value={command}
                    onChange={setCommand}
                    onEnterPress={handleSubmit}
                    placeholder={COMMAND_TYPES.has(taskType) ? 'whoami' : '/etc/passwd'}
                />
            </div>

            {COMMAND_TYPES.has(taskType) && (
                <div style={fieldStyle}>
                    <Text strong size="small">{t('c2.tasks.labelTimeout', null, '超时（秒）')}</Text>
                    <Input
                        value={timeoutSeconds}
                        onChange={setTimeoutSeconds}
                        placeholder="60"
                    />
                </div>
            )}

            <div style={fieldStyle}>
                <Text strong size="small">{t('c2.tasks.labelExtraPayload', null, '附加参数（JSON，可选）')}</Text>
                <Input
                    value={extra}
                    onChange={setExtra}
                    placeholder='{"key":"value"}'
                />
            </div>

            <Text type="tertiary" size="small">
                {t('c2.tasks.createHint', null, '任务入队后由植入体在下次心跳拉取；危险类型可能需要人机协同审批。')}
            </Text>
        </Drawer>
    );
}
