import { useCallback, useId, useMemo, useState } from 'react';
import { Button, Input, Select, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconRefresh } from '@douyinfe/semi-icons';
import { api } from '../../../lib/http';
import { useAuth } from '../../../lib/auth';
import { useT } from '../../../lib/i18n';
import { useDebounced, useResource } from '../../../components/hooks';
import {
    DataTable, ErrorBanner, SectionCard, StatGrid
} from '../../../components/ui';
import { formatDateTime, formatNumber, truncate } from '../../../lib/format';
import { LoadingBlock, PermissionBanner } from './common';

const { Text } = Typography;

function count(value = 0) {
    // Older responses omit optional counters. An explicit null means unavailable.
    if (value === null || value === '') return null;
    const number = Number(value);
    return Number.isFinite(number) && number >= 0 ? Math.trunc(number) : null;
}

function displayCount(value) {
    const number = count(value);
    return number === null ? '—' : formatNumber(number);
}

function cacheRate(summary) {
    const input = count(summary?.promptTokens);
    const cached = count(summary?.cachedTokens);
    if (!input || cached === null) return '—';
    return `${(Math.min(cached, input) / input * 100).toFixed(1)}%`;
}

const BREAKDOWN_COLUMNS = [
    ['events', 'settingsDisplay.events', '记录数'],
    ['modelCalls', 'dashboard.usageCalls', '模型调用'],
    ['promptTokens', 'dashboard.usageInput', '输入令牌'],
    ['completionTokens', 'dashboard.usageOutput', '输出令牌'],
    ['totalTokens', 'dashboard.usageTotal', '总令牌数'],
    ['cachedTokens', 'dashboard.usageCacheRead', '缓存读取']
];

function breakdownColumns(t, firstTitle) {
    return [
        { title: firstTitle, dataIndex: 'key', render: (value, row) => <Text strong>{row.label || value || '—'}</Text> },
        ...BREAKDOWN_COLUMNS.map(([dataIndex, key, fallback]) => ({
            title: t(key, null, fallback),
            dataIndex,
            align: 'right',
            render: value => displayCount(value)
        }))
    ];
}

export default function TokenUsageSection() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canReadOverall = hasPermission('dashboard:read');
    const canReadConversation = hasPermission('chat:read');
    const filtersId = useId();
    const [overallDays, setOverallDays] = useState(7);
    const [conversationDays, setConversationDays] = useState(365);
    const [limit, setLimit] = useState(20);
    const [projectInput, setProjectInput] = useState('');
    const projectId = useDebounced(projectInput.trim(), 400);
    const [selectedConversation, setSelectedConversation] = useState(null);
    const [pickerOpen, setPickerOpen] = useState(false);
    const [pickerInput, setPickerInput] = useState('');
    const conversationSearch = useDebounced(pickerInput.trim(), 300);
    const conversationId = canReadConversation ? selectedConversation?.value : undefined;
    const days = conversationId ? conversationDays : overallDays;
    const canQueryUsage = Boolean(conversationId) || canReadOverall;
    const loadPicker = canReadConversation && pickerOpen;
    const picker = useResource(async () => {
        const result = await api.get('/conversations', { search: conversationSearch || undefined, limit: 50 });
        return (result?.conversations || []).map(conversation => ({
            value: conversation.id,
            label: [
                conversation.title || t('chat.untitled', null, '未命名对话'),
                formatDateTime(conversation.updatedAt || conversation.createdAt)
            ].join(' · ')
        }));
    }, [loadPicker, conversationSearch, t], { skip: !loadPicker });
    const pickerOptions = picker.data || [];
    const options = selectedConversation && !pickerOptions.some(option => option.value === selectedConversation.value)
        ? [selectedConversation, ...pickerOptions]
        : pickerOptions;

    const usageProjectId = conversationId ? undefined : projectId || undefined;
    const scopeKey = JSON.stringify([conversationId, usageProjectId, days, limit]);
    const loader = useCallback(async () => ({
        scopeKey,
        result: conversationId
            ? await api.get(`/conversations/${encodeURIComponent(conversationId)}/token-usage`, { days, limit })
            : await api.get('/usage/tokens', { days, limit, project_id: usageProjectId })
    }), [conversationId, days, limit, scopeKey, usageProjectId]);
    const usage = useResource(loader, [loader, canQueryUsage], { skip: !canQueryUsage });
    const data = canQueryUsage && !usage.error && !usage.loading && scopeKey === usage.data?.scopeKey
        ? usage.data.result : null;

    const summary = data?.summary || {};
    const metrics = useMemo(() => ([
        { id: 'total', label: t('tokenUsageUI.usageTotal', null, '总 Token'), value: displayCount(summary.totalTokens) },
        { id: 'input', label: t('tokenUsageUI.usageInput', null, '输入 Token'), value: displayCount(summary.promptTokens) },
        { id: 'output', label: t('tokenUsageUI.usageOutput', null, '输出 Token'), value: displayCount(summary.completionTokens) },
        { id: 'cache', label: t('tokenUsageUI.usageCacheRead', null, '缓存读取'), value: displayCount(summary.cachedTokens) },
        { id: 'cacheWrite', label: t('tokenUsageUI.usageCacheWrite', null, '缓存写入'), value: displayCount(summary.cacheWriteTokens) },
        { id: 'reasoning', label: t('tokenUsageUI.usageReasoning', null, '推理 Token'), value: displayCount(summary.reasoningTokens) },
        { id: 'calls', label: t('tokenUsageUI.usageCalls', null, '模型调用'), value: displayCount(summary.modelCalls) },
        {
            id: 'rate',
            label: t('tokenUsageUI.usageCacheRate', null, '缓存命中率'),
            value: cacheRate(summary),
            detail: t('tokenUsageUI.cacheNote', null, '缓存读取是输入的一部分，不重复计入总量')
        }
    ]), [summary, t]);

    if (!canReadOverall && !canReadConversation) {
        return <PermissionBanner permission="dashboard:read" label={t('settings.nav.tokenUsage', null, '读取 Token 用量')} />;
    }

    const byDay = Array.isArray(data?.byDay) ? data.byDay : [];
    const byModel = Array.isArray(data?.byModel) ? data.byModel : [];
    const recent = Array.isArray(data?.recent) ? data.recent : [];
    const today = data?.today || {};
    const pickerLabel = t('tokenUsageUI.selectConversation', null, '搜索并选择会话');

    return (
        <>
            {canQueryUsage && <ErrorBanner error={usage.error} onRetry={usage.reload} />}
            <SectionCard
                title={t('settings.nav.tokenUsage', null, 'Token 用量')}
            >
                <div className="settings-token-filters">
                    {canReadConversation && (
                        <>
                            <span id={filtersId + '-conversation'} hidden>{pickerLabel}</span>
                            <Select
                                className="settings-token-conversation"
                                aria-labelledby={filtersId + '-conversation'}
                                placeholder={pickerLabel}
                                value={conversationId}
                                optionList={options}
                                filter
                                remote
                                showClear
                                loading={picker.loading}
                                onSearch={setPickerInput}
                                onDropdownVisibleChange={open => {
                                    setPickerOpen(open);
                                    if (!open) setPickerInput('');
                                }}
                                onChange={value => setSelectedConversation(options.find(option => option.value === value) || null)}
                            />
                        </>
                    )}
                    <span id={filtersId + '-days'} hidden>{t('settings.usageDays', null, '时间范围')}</span>
                    <Select
                        aria-labelledby={filtersId + '-days'}
                        value={days}
                        onChange={value => (conversationId ? setConversationDays : setOverallDays)(Number(value))}
                        style={{ width: 120 }}
                        optionList={[7, 30, 90, 365].map(value => ({
                            value, label: t('tokenUsageUI.periodDays', { count: value }, `${value} 天`)
                        }))}
                    />
                    <span id={filtersId + '-limit'} hidden>{t('tokenUsageUI.recentTitle', null, '最近记录')}</span>
                    <Select
                        aria-labelledby={filtersId + '-limit'}
                        value={limit}
                        onChange={value => setLimit(Number(value))}
                        style={{ width: 130 }}
                        optionList={[20, 50, 100, 200].map(value => ({
                            value, label: t('tokenUsageUI.recentLimit', { count: value }, `最近 ${value} 条`)
                        }))}
                    />
                    {canReadOverall && !conversationId && (
                        <Input
                            value={projectInput}
                            onChange={value => setProjectInput(value)}
                            placeholder={t('settingsDisplay.projectIdOptional', null, '项目 ID（可选）')}
                            style={{ width: 180 }}
                            showClear
                        />
                    )}
                    <Button icon={<IconRefresh />} onClick={usage.reload} loading={usage.loading} disabled={!canQueryUsage}>
                        {t('common.refresh', null, '刷新')}
                    </Button>
                </div>
                {canReadConversation && <ErrorBanner error={picker.error} onRetry={picker.reload} />}
                {canQueryUsage && (usage.loading || !usage.error) && !data && <LoadingBlock rows={3} />}
                {data && (
                    <>
                        <StatGrid metrics={metrics} columns={4} />
                        <Space spacing={8} wrap>
                            <Tag size="small" color="blue">
                                {t('tokenUsageUI.todayTotal', { total: displayCount(today.totalTokens) }, `今日 ${displayCount(today.totalTokens)} tokens`)}
                            </Tag>
                            <Tag size="small" color="grey">
                                {t('tokenUsageUI.todayCalls', { calls: displayCount(today.modelCalls) }, `今日 ${displayCount(today.modelCalls)} 次模型调用`)}
                            </Tag>
                            <Tag size="small" color="green">
                                {t('tokenUsageUI.todayCache', { rate: cacheRate(today) }, `今日缓存命中 ${cacheRate(today)}`)}
                            </Tag>
                        </Space>
                    </>
                )}
            </SectionCard>

            {data && (
                <>
                    <SectionCard title={t('tokenUsageUI.trendTitle', null, '每日用量')}>
                        <DataTable
                            columns={breakdownColumns(t, t('tokenUsageUI.colDay', null, '日期'))}
                            dataSource={byDay}
                            rowKey="key"
                            loading={usage.loading}
                            pagination={false}
                            emptyText={t('tokenUsageUI.noDailyData', null, '暂无每日用量记录')}
                        />
                    </SectionCard>

                    <SectionCard title={t('tokenUsageUI.modelTitle', null, '按模型')}>
                        <DataTable
                            columns={breakdownColumns(t, t('tokenUsageUI.colModel', null, '模型'))}
                            dataSource={byModel}
                            rowKey="key"
                            loading={usage.loading}
                            pagination={false}
                            emptyText={t('common.noData', null, '暂无数据')}
                        />
                    </SectionCard>

                    <SectionCard title={t('tokenUsageUI.recentTitle', null, '最近记录')}>
                        <DataTable
                            columns={[
                                {
                                    title: t('tokenUsageUI.colTime', null, '时间'),
                                    dataIndex: 'createdAt',
                                    width: 180,
                                    render: value => formatDateTime(value)
                                },
                                { title: t('tokenUsageUI.colModel', null, '模型'), dataIndex: 'model', render: value => value || '—' },
                                { title: t('settingsDisplay.usageSource', null, '用量来源'), dataIndex: 'source', render: value => value || '—' },
                                { title: t('settingsDisplay.orchestration', null, '协作方式'), dataIndex: 'orchestration', render: value => value || '—' },
                                {
                                    title: t('settingsDisplay.tokensBreakdown', null, '输入 / 输出 / 总令牌数'),
                                    align: 'right',
                                    render: (_, row) => `${displayCount(row.promptTokens)} / ${displayCount(row.completionTokens)} / ${displayCount(row.totalTokens)}`
                                },
                                {
                                    title: t('settingsDisplay.conversation', null, '对话'),
                                    dataIndex: 'conversationId',
                                    width: 200,
                                    render: value => <Text type="tertiary">{truncate(value || '—', 18)}</Text>
                                }
                            ]}
                            dataSource={recent}
                            rowKey="id"
                            loading={usage.loading}
                            pagination={{ pageSize: 10, showSizeChanger: false }}
                            emptyText={t('common.noData', null, '暂无数据')}
                        />
                    </SectionCard>
                </>
            )}
        </>
    );
}
