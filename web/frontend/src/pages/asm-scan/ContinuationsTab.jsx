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
        { value: '', label: t('asmScan.continuations.filterAll', null, '全部联动状态') },
        { value: 'waiting,ready,queued,running,retry', label: t('asmScan.continuations.filterActive', null, '进行中 / 待唤醒') },
        { value: 'completed', label: t('asmScan.continuations.filterCompleted', null, '已成功唤醒') },
        { value: 'agent_consumed', label: t('asmScan.status.contAgentConsumed', null, 'Agent 已主动读取') },
        { value: 'user_stopped', label: t('asmScan.continuations.filterUserStopped', null, '用户手动停止取消') },
        { value: 'failed,cancelled', label: t('asmScan.continuations.filterFailed', null, '失败 / 扫描终止') }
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
            title: t('projects.tabConversations', null, '关联对话'),
            dataIndex: 'conversation_title',
            render: (_, row) => (
                <Space vertical align="start" spacing={2}>
                    <Text strong>{row.conversation_title || row.conversation_id}</Text>
                    <Text type="tertiary" size="small" className="asm-mono">{row.conversation_id}</Text>
                </Space>
            )
        },
        {
            title: t('asmScan.continuations.colTrigger', null, '触发来源 / 策略'),
            dataIndex: 'trigger_source',
            width: 190,
            render: (_, row) => (
                <Space wrap spacing={4}>
                    <Tag color={row.trigger_source === 'task_center' ? 'purple' : 'blue'}>
                        {row.trigger_source === 'task_center' ? t('asmScan.continuations.triggerTaskCenter', null, '任务中心托管') : t('asmScan.continuations.triggerAgentMcp', null, 'Agent MCP 下发')}
                    </Tag>
                    <Tag color="cyan">{row.delivery_mode || 'after_turn'}</Tag>
                </Space>
            )
        },
        {
            title: t('asmScan.continuations.colStatus', null, '联动状态'),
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
            title: t('asmScan.continuations.colTasks', null, '绑定 ASM 任务'),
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
            title: t('common.updatedAt', null, '更新时间'),
            dataIndex: 'updated_at',
            width: 165,
            render: v => formatDateTime(v)
        },
        {
            title: t('common.actions', null, '操作'),
            key: 'action',
            width: 120,
            render: (_, row) => (
                <Button
                    size="small"
                    icon={<IconComment />}
                    onClick={() => navigate(`/chat?conversation=${encodeURIComponent(row.conversation_id)}`)}
                >
                    {t('chatFilesPage.openChat', null, '打开对话')}
                </Button>
            )
        }
    ];

    return (
        <>
            <ErrorBanner error={contRes.error} onRetry={contRes.reload} />
            <SectionCard
                title={t('asmScan.continuations.queueTitle', null, 'Agent 异步续跑队列')}
                extra={<Text type="tertiary" size="small">{t('asmScan.continuations.total', { total }, '共 {{total}} 条记录')}</Text>}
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
                            placeholder={t('asmScan.continuations.searchPlaceholder', null, '搜索对话 ID、任务名称或目标')}
                            style={{ width: 250 }}
                            showClear
                        />
                        <Button onClick={() => { setAppliedQuery(query.trim()); setPage(1); }}>{t('retrievalLogs.filter', null, '筛选')}</Button>
                    </div>
                </div>
                <DataTable
                    columns={columns}
                    dataSource={items}
                    loading={contRes.loading}
                    emptyText={t('asmScan.continuations.emptyText', null, '暂无 ASM Agent 联动记录')}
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
