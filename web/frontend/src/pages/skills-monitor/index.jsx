import { Button, Space, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconRefresh } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import {
    DataTable, ErrorBanner, PageHeader, SectionCard, StatGrid, confirmAction, toastError, toastSuccess
} from '../../components/ui';
import { formatNumber, formatPercent } from '../../lib/format';

const { Text } = Typography;

export default function SkillsMonitorPage() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canDelete = hasPermission('skills:delete');
    const stats = useResource(() => api.get('/skills/stats'), []);
    const rows = Array.isArray(stats.data?.stats) ? stats.data.stats : [];
    const total = Number(stats.data?.total_calls || 0);
    const success = Number(stats.data?.total_success || 0);
    const rate = total > 0 ? success / total : null;

    const clearAll = () => confirmAction({
        title: t('skills.monitor.confirmClearAll'),
        content: t('skills.monitor.confirmClearAllContent'),
        onOk: async () => {
            await api.del('/skills/stats');
            toastSuccess(t('skills.monitor.statsCleared'));
            stats.reload();
        }
    });

    const clearOne = name => confirmAction({
        title: t('skills.monitor.confirmClearOne', { name }),
        onOk: async () => {
            await api.del(`/skills/${encodeURIComponent(name)}/stats`);
            toastSuccess(t('skills.monitor.cleared'));
            stats.reload();
        }
    });

    const columns = [
        { title: t('skills.monitor.skill'), dataIndex: 'skill_name', render: value => <Text strong>{value}</Text> },
        { title: t('skills.monitor.totalCalls'), dataIndex: 'total_calls', width: 120, render: value => formatNumber(value || 0) },
        { title: t('skills.monitor.success'), dataIndex: 'success_calls', width: 100, render: value => formatNumber(value || 0) },
        {
            title: t('skills.monitor.failed'), dataIndex: 'failed_calls', width: 100,
            render: value => (Number(value) > 0 ? <Text type="danger">{formatNumber(value)}</Text> : '0')
        },
        { title: t('skills.monitor.lastCall'), dataIndex: 'last_call_time', width: 180, render: value => value || '—' },
        {
            title: t('agents.actions'), width: 110, render: (_, record) => (
                canDelete && Number(record.total_calls) > 0
                    ? <Button size="small" theme="borderless" type="danger" icon={<IconDelete />} onClick={() => clearOne(record.skill_name)}>{t('skills.monitor.clear')}</Button>
                    : null
            )
        }
    ];

    return (
        <div>
            <PageHeader
                title={t('skills.monitorTitle')}
                description={stats.data?.skills_dir ? t('skills.monitor.dir', { dir: stats.data.skills_dir }) : t('skills.monitor.pageDescription')}
                extra={(
                    <Space>
                        <Button icon={<IconRefresh />} onClick={() => stats.reload()} loading={stats.loading}>{t('common.refresh')}</Button>
                        {canDelete && <Button type="danger" theme="light" onClick={clearAll}>{t('skills.monitor.clearAll')}</Button>}
                    </Space>
                )}
            />
            <StatGrid
                columns={4}
                metrics={[
                    { id: 'skills', label: t('skills.monitor.totalSkills'), value: formatNumber(stats.data?.total_skills || 0), loading: stats.loading },
                    { id: 'calls', label: t('skills.monitor.totalCalls'), value: formatNumber(total), loading: stats.loading },
                    { id: 'success', label: t('skills.monitor.successCount'), value: formatNumber(success), loading: stats.loading },
                    { id: 'rate', label: t('skills.monitor.successRate'), value: rate === null ? '—' : formatPercent(rate), tone: rate !== null && rate < 0.8 ? 'warning' : 'success', loading: stats.loading }
                ]}
            />
            <SectionCard title={t('skills.monitor.perSkill')}>
                <ErrorBanner error={stats.error} onRetry={() => stats.reload()} />
                <DataTable columns={columns} dataSource={rows} rowKey="skill_name" loading={stats.loading} pagination={{ pageSize: 20 }} />
            </SectionCard>
        </div>
    );
}
