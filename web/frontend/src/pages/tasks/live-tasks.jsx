/** 运行中任务（Agent Loop）：只读视图 + 自动刷新 + 跳转会话。 */
import { useNavigate } from 'react-router-dom';
import { Button, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconRefresh } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useInterval, useResource } from '../../components/hooks';
import { DataTable, ErrorBanner, SectionCard } from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import { durationText, errorProp } from './helpers';

const { Text } = Typography;

const RUN_STATUS = {
    running: { labelKey: 'tasks.statusRunning', color: 'blue' },
    cancelling: { labelKey: 'tasks.statusCancelling', color: 'amber' },
    cleaning: { labelKey: 'tasks.statusCleaning', color: 'amber' }
};

export default function LiveTasks() {
    const t = useT();
    const navigate = useNavigate();
    const tasks = useResource(() => api.get('/agent-loop/tasks'), []);

    useInterval(() => tasks.reload({ silent: true }), 6000);

    const rows = Array.isArray(tasks.data?.tasks) ? tasks.data.tasks : [];

    const columns = [
        {
            title: t('tasks.title'),
            dataIndex: 'title',
            render: (value, record) => (
                <div className="task-live-title">
                    <span className="task-cell-message" title={value || record.message}>
                        {value || record.message || t('tasks.unnamedTask')}
                    </span>
                    <Text type="tertiary" size="small"><code>{record.runId || '—'}</code></Text>
                </div>
            )
        },
        {
            title: t('projects.status'),
            dataIndex: 'status',
            width: 110,
            render: value => {
                const meta = RUN_STATUS[String(value || '')];
                return <Tag size="small" color={meta ? meta.color : 'blue'}>{meta ? t(meta.labelKey) : (value || '—')}</Tag>;
            }
        },
        {
            title: t('tasks.conversationIdLabel'),
            dataIndex: 'conversationId',
            width: 230,
            render: value => <Text type="tertiary" size="small"><code>{value || '—'}</code></Text>
        },
        {
            title: t('tasks.startedAt'),
            dataIndex: 'startedAt',
            width: 165,
            render: value => <Text size="small">{formatDateTime(value)}</Text>
        },
        {
            title: t('tasks.duration'),
            dataIndex: 'startedAt',
            width: 110,
            render: value => <Text size="small">{durationText(value, null, t)}</Text>
        },
        {
            title: t('agents.actions'),
            dataIndex: 'conversationId',
            width: 110,
            render: value => (
                <Space>
                    <Button
                        size="small"
                        theme="borderless"
                        disabled={!value}
                        onClick={() => navigate(`/chat?conversation=${encodeURIComponent(value)}`)}
                    >
                        {t('tasks.viewConversation')}
                    </Button>
                </Space>
            )
        }
    ];

    return (
        <SectionCard
            title={t('tasks.liveAgentLoopTitle')}
            description={t('tasks.liveAgentLoopDesc')}
            extra={(
                <Button icon={<IconRefresh />} theme="borderless" loading={tasks.loading} onClick={() => tasks.reload()}>
                    {t('common.refresh')}
                </Button>
            )}
        >
            <ErrorBanner error={errorProp(tasks.error, t('common.loadFailed'))} onRetry={() => tasks.reload()} />
            <DataTable
                columns={columns}
                dataSource={rows}
                rowKey={record => record.runId || record.conversationId || 'unknown-task'}
                loading={tasks.loading}
                pagination={{ pageSize: 10 }}
                emptyText={t('tasks.noMatchingTasks')}
            />
        </SectionCard>
    );
}
