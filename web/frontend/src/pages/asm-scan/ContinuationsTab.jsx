import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Button, Input, Select, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconComment, IconSearch } from '@douyinfe/semi-icons';
import { useInterval, useResource } from '../../components/hooks';
import { formatDateTime } from '../../lib/format';
import { useT } from '../../lib/i18n';
import { DataTable, ErrorBanner, SectionCard } from '../../components/ui';
import { asmApi, continuationStatusMeta, providerMeta, taskStatusMeta } from './api';

const { Text } = Typography;

function buildStatusFilterOptions(t) {
    return [
        { value: '', label: t('asmScan.continuations.filterAll', null, "All linkage statuses") },
        { value: 'waiting,ready,queued,running,retry', label: t('asmScan.continuations.filterActive', null, "In progress / awaiting wake-up") },
        { value: 'completed', label: t('asmScan.continuations.filterCompleted', null, "Successfully woken") },
        { value: 'agent_consumed', label: t('asmScan.status.contAgentConsumed', null, "Agent has already read it") },
        { value: 'user_stopped', label: t('asmScan.continuations.filterUserStopped', null, "Cancelled by user stopping the conversation") },
        { value: 'failed,cancelled', label: t('asmScan.continuations.filterFailed', null, "Failed / scan terminated") }
    ];
}

export default function ContinuationsTab({ refreshKey = 0 }) {
    const t = useT();
    const navigate = useNavigate();
    const [status, setStatus] = useState('');
    const [query, setQuery] = useState('');
    const [appliedQuery, setAppliedQuery] = useState('');
    const [page, setPage] = useState(1);

    const contRes = useResource(
        () => asmApi.listContinuations({ status, query: appliedQuery, page, page_size: 20 }),
        [status, appliedQuery, page, refreshKey]
    );

    const items = Array.isArray(contRes.data?.items) ? contRes.data.items : [];
    const total = Number(contRes.data?.total || 0);
    const hasActive = items.some(item => ['waiting', 'ready', 'queued', 'running', 'retry'].includes(item.status));

    useInterval(() => {
        contRes.reload({ silent: true });
    }, hasActive ? 6000 : null);

    const columns = [
        {
            title: t('projects.tabConversations', null, "Bound conversations"),
            dataIndex: 'conversation_title',
            render: (_, row) => (
                <Space vertical align="start" spacing={2}>
                    <Text strong>{row.conversation_title || row.conversation_id}</Text>
                    <Text type="tertiary" size="small" className="asm-mono">{row.conversation_id}</Text>
                </Space>
            )
        },
        {
            title: t('asmScan.continuations.colTrigger', null, "Trigger source / policy"),
            dataIndex: 'trigger_source',
            width: 190,
            render: (_, row) => (
                <Space wrap spacing={4}>
                    <Tag color={row.trigger_source === 'task_center' ? 'purple' : 'blue'}>
                        {row.trigger_source === 'task_center' ? t('asmScan.continuations.triggerTaskCenter', null, "Managed by task center") : t('asmScan.continuations.triggerAgentMcp', null, "Dispatched by Agent MCP")}
                    </Tag>
                    <Tag color="cyan">{row.delivery_mode || 'after_turn'}</Tag>
                </Space>
            )
        },
        {
            title: t('asmScan.continuations.colStatus', null, "Linkage status"),
            dataIndex: 'status',
            width: 200,
            render: (_, row) => {
                const st = continuationStatusMeta(row.status);
                return (
                    <Space vertical align="start" spacing={2}>
                        <Tag color={st.color}>{st.label}</Tag>
                        {row.last_error && <Text type="danger" size="small">{row.last_error}</Text>}
                    </Space>
                );
            }
        },
        {
            title: t('asmScan.continuations.colTasks', null, "Bound ASM tasks"),
            dataIndex: 'tasks',
            render: tasks => (
                <Space vertical align="start" spacing={4}>
                    {(Array.isArray(tasks) ? tasks : []).map(task => (
                        <Space key={task.id} spacing={6} wrap>
                            <Tag size="small" color={taskStatusMeta(task.status).color}>{taskStatusMeta(task.status).label}</Tag>
                            <Text size="small">{providerMeta(task.provider).label} · {task.name || task.target}</Text>
                            <Text type="tertiary" size="small" className="asm-mono">({task.id})</Text>
                        </Space>
                    ))}
                </Space>
            )
        },
        {
            title: t('common.updatedAt', null, "Updated"),
            dataIndex: 'updated_at',
            width: 165,
            render: v => formatDateTime(v)
        },
        {
            title: t('common.actions', null, "Actions"),
            key: 'action',
            width: 120,
            render: (_, row) => (
                <Button
                    size="small"
                    icon={<IconComment />}
                    onClick={() => navigate(`/chat?conversation=${encodeURIComponent(row.conversation_id)}`)}
                >
                    {t('chatFilesPage.openChat', null, "Open chat")}
                </Button>
            )
        }
    ];

    return (
        <>
            <ErrorBanner error={contRes.error} onRetry={contRes.reload} />
            <SectionCard
                title={t('asmScan.continuations.queueTitle', null, "Agent async continuation queue")}
                extra={<Text type="tertiary" size="small">{t('asmScan.continuations.total', { total }, "{{total}} records in total")}</Text>}
            >
                <div className="asm-toolbar">
                    <div className="asm-filter-bar">
                        <Select
                            optionList={buildStatusFilterOptions(t)}
                            value={status}
                            onChange={val => { setStatus(val || ''); setPage(1); }}
                            style={{ width: 180 }}
                        />
                        <Input
                            prefix={<IconSearch />}
                            value={query}
                            onChange={setQuery}
                            onEnterPress={() => { setAppliedQuery(query.trim()); setPage(1); }}
                            placeholder={t('asmScan.continuations.searchPlaceholder', null, "Search conversation ID, task name or target")}
                            style={{ width: 250 }}
                            showClear
                        />
                        <Button onClick={() => { setAppliedQuery(query.trim()); setPage(1); }}>{t('retrievalLogs.filter', null, "Filter")}</Button>
                    </div>
                </div>
                <DataTable
                    columns={columns}
                    dataSource={items}
                    loading={contRes.loading}
                    emptyText={t('asmScan.continuations.emptyText', null, "No ASM Agent continuation records")}
                    pagination={{
                        currentPage: page,
                        pageSize: 20,
                        total,
                        onPageChange: next => setPage(next)
                    }}
                />
            </SectionCard>
        </>
    );
}
