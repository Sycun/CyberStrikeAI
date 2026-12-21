/** 关联会话：活跃/已归档切换、打开会话、总结至项目账本并归档、批量归档恢复、沉淀攻击链与解除项目绑定。 */
import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Button, Select, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { useAuth } from '../../lib/auth';
import { useResource } from '../../components/hooks';
import {
    DataTable, ErrorBanner, SectionCard, confirmAction, toastError, toastSuccess, toastWarning
} from '../../components/ui';
import { formatDateTime } from '../../lib/format';
import ArchiveLedgerDrawer from './ArchiveLedgerDrawer';
import { errorProp, errText } from './helpers';

const { Text } = Typography;

export default function ConversationsPanel({ projectId, canWrite, onChanged }) {
    const t = useT();
    const navigate = useNavigate();
    const { hasPermission } = useAuth();
    const canWriteChat = hasPermission('chat:write');

    const [archiveFilter, setArchiveFilter] = useState('active');
    const [selectedRowKeys, setSelectedRowKeys] = useState([]);
    const [batchBusy, setBatchBusy] = useState('');
    const [ledgerTarget, setLedgerTarget] = useState(null);

    const conversations = useResource(
        () => api.get(`/projects/${projectId}/conversations`, {
            limit: 100,
            ...(archiveFilter === 'archived' ? { archived: 'true' } : archiveFilter === 'all' ? { archived: 'all' } : {})
        }),
        [projectId, archiveFilter]
    );

    useEffect(() => {
        setSelectedRowKeys([]);
    }, [projectId, archiveFilter]);

    const rows = conversations.data?.conversations || [];
    const activeTotal = conversations.data?.active_total ?? (archiveFilter === 'active' ? rows.length : 0);
    const archivedTotal = conversations.data?.archived_total ?? (archiveFilter === 'archived' ? rows.length : 0);

    const toggleArchive = async (record) => {
        const nextArchived = !record.archived;
        try {
            await api.put(`/conversations/${encodeURIComponent(record.id)}/archive`, { archived: nextArchived });
            toastSuccess(nextArchived
                ? t('chat.archived', null, '对话已归档')
                : t('chat.restored', null, '对话已恢复'));
            conversations.reload({ silent: true });
            onChanged?.();
        } catch (error) {
            toastError(errText(error, t('chat.archiveFailed', null, '归档操作失败')));
        }
    };

    const runBatchArchive = async ({ archived, summarize = false }) => {
        if (!selectedRowKeys.length || batchBusy) return;
        setBatchBusy(summarize ? 'summarize' : archived ? 'archive' : 'restore');
        try {
            const res = await api.post('/conversations/batch-archive', {
                ids: selectedRowKeys,
                archived,
                summarize,
                projectId
            });
            const succeeded = Array.isArray(res?.succeeded) ? res.succeeded.length : 0;
            const failed = Array.isArray(res?.failed) ? res.failed.length : 0;
            const created = Number(res?.facts_created || 0);
            const updated = Number(res?.facts_updated || 0);
            if (failed > 0) {
                toastWarning(t('chat.batchArchivePartial', { succeeded, failed }, `已完成 ${succeeded} 个，${failed} 个失败`));
            } else if (summarize) {
                toastSuccess(t('chat.batchSummarizedArchived', { count: succeeded, created, updated },
                    `已归档 ${succeeded} 个对话，沉淀新建 ${created} / 更新 ${updated} 条账本事实`));
            } else if (archived) {
                toastSuccess(t('chat.batchArchived', { count: succeeded }, `已归档 ${succeeded} 个对话`));
            } else {
                toastSuccess(t('chat.batchRestored', { count: succeeded }, `已恢复 ${succeeded} 个对话`));
            }
            setSelectedRowKeys([]);
            conversations.reload({ silent: true });
            onChanged?.();
        } catch (error) {
            toastError(errText(error, t('chat.archiveFailed', null, '归档操作失败')));
        } finally {
            setBatchBusy('');
        }
    };

    const promote = (record) => {
        confirmAction({
            title: t('projects.promoteAttackChain', null, '沉淀攻击链'),
            content: t('projects.confirmPromoteAttackChain', null, '将该对话的攻击链沉淀到本项目？会创建/更新事实与关系边。'),
            okText: t('projects.promoteAttackChain', null, '沉淀攻击链'),
            danger: false,
            onOk: async () => {
                try {
                    const result = await api.post(`/projects/${projectId}/promote-attack-chain/${record.id}`);
                    toastSuccess(t('projects.promoteAttackChainSuccess', {
                        facts_created: result?.facts_created || 0,
                        facts_updated: result?.facts_updated || 0,
                        edges_created: result?.edges_created || 0
                    }, `已沉淀：新建 ${result?.facts_created || 0} / 更新 ${result?.facts_updated || 0} / 边 ${result?.edges_created || 0}`));
                    conversations.reload({ silent: true });
                    onChanged?.();
                } catch (error) {
                    toastError(errText(error, t('projects.promoteAttackChainFailed', null, '沉淀失败')));
                }
            }
        });
    };

    const unbind = (record) => {
        confirmAction({
            title: t('projects.unbind', null, '解绑'),
            content: t('projects.confirmUnbindConversation', null, '解除该对话与当前项目的绑定？'),
            okText: t('projects.unbind', null, '解绑'),
            onOk: async () => {
                try {
                    await api.put(`/conversations/${record.id}/project`, { projectId: '' });
                    toastSuccess(t('projects.projectUnbound', null, '已解除项目绑定'));
                    conversations.reload({ silent: true });
                    onChanged?.();
                } catch (error) {
                    toastError(errText(error, t('projects.unbindFailed', null, '解绑失败')));
                }
            }
        });
    };

    const columns = [
        {
            title: t('projects.titleLabel', null, '标题'),
            dataIndex: 'title',
            render: (value, record) => (
                <Space spacing={6}>
                    <button
                        type="button"
                        className="project-link-button"
                        onClick={() => navigate(`/chat?conversation=${encodeURIComponent(record.id)}`)}
                        title={value || record.id}
                    >
                        {value || t('projects.untitledConversation', null, '未命名对话')}
                    </button>
                    {record.archived && (
                        <Tag size="small" color="grey">{t('chat.archivedTag', null, '已归档')}</Tag>
                    )}
                </Space>
            )
        },
        {
            title: 'ID',
            dataIndex: 'id',
            width: 220,
            render: value => <Text type="tertiary" size="small"><code>{value}</code></Text>
        },
        {
            title: t('projects.updated', null, '更新'),
            dataIndex: 'updated_at',
            width: 165,
            render: (value, record) => (
                <Text size="small">{formatDateTime(value || record.updatedAt || record.created_at || record.createdAt)}</Text>
            )
        },
        {
            title: t('common.actions', null, '操作'),
            dataIndex: 'id',
            width: 360,
            render: (value, record) => (
                <Space spacing={2} wrap>
                    <Button
                        size="small"
                        theme="borderless"
                        onClick={() => navigate(`/chat?conversation=${encodeURIComponent(record.id)}`)}
                    >
                        {t('projects.open', null, '打开')}
                    </Button>
                    <Button
                        size="small"
                        theme="borderless"
                        type="primary"
                        disabled={!canWrite || !canWriteChat}
                        onClick={() => setLedgerTarget(record)}
                    >
                        {record.archived
                            ? t('projects.extractToLedger', null, '提炼入账')
                            : t('projects.summarizeAndArchive', null, '总结并归档')}
                    </Button>
                    <Button
                        size="small"
                        theme="borderless"
                        disabled={!canWriteChat}
                        onClick={() => toggleArchive(record)}
                    >
                        {record.archived
                            ? t('projects.restoreConversation', null, '恢复')
                            : t('projects.archiveConversation', null, '归档')}
                    </Button>
                    <Button
                        size="small"
                        theme="borderless"
                        disabled={!canWrite}
                        title={t('projects.promoteAttackChainTitle', null, '将对话攻击链沉淀为项目事实与边')}
                        onClick={() => promote(record)}
                    >
                        {t('projects.promoteAttackChain', null, '沉淀攻击链')}
                    </Button>
                    <Button
                        size="small"
                        theme="borderless"
                        disabled={!canWriteChat}
                        title={t('projects.unbindProjectTitle', null, '解除项目绑定')}
                        onClick={() => unbind(record)}
                    >
                        {t('projects.unbind', null, '解绑')}
                    </Button>
                </Space>
            )
        }
    ];

    const toolbar = (
        <Space wrap>
            <Select
                value={archiveFilter}
                onChange={setArchiveFilter}
                style={{ width: 175 }}
                optionList={[
                    { value: 'active', label: t('projects.convFilterActive', { count: activeTotal }, `活跃对话 (${activeTotal})`) },
                    { value: 'archived', label: t('projects.convFilterArchived', { count: archivedTotal }, `已归档 (${archivedTotal})`) },
                    { value: 'all', label: t('projects.convFilterAll', null, '全部对话') }
                ]}
            />
            {selectedRowKeys.length > 0 && canWriteChat && (
                <>
                    {archiveFilter !== 'archived' && canWrite && (
                        <Button
                            size="small"
                            type="primary"
                            theme="solid"
                            loading={batchBusy === 'summarize'}
                            disabled={Boolean(batchBusy)}
                            onClick={() => runBatchArchive({ archived: true, summarize: true })}
                        >
                            {t('chat.batchSummarizeArchive', null, '总结并归档')} ({selectedRowKeys.length})
                        </Button>
                    )}
                    {archiveFilter !== 'archived' && (
                        <Button
                            size="small"
                            loading={batchBusy === 'archive'}
                            disabled={Boolean(batchBusy)}
                            onClick={() => runBatchArchive({ archived: true, summarize: false })}
                        >
                            {t('chat.batchArchive', null, '批量归档')} ({selectedRowKeys.length})
                        </Button>
                    )}
                    {archiveFilter !== 'active' && (
                        <Button
                            size="small"
                            loading={batchBusy === 'restore'}
                            disabled={Boolean(batchBusy)}
                            onClick={() => runBatchArchive({ archived: false, summarize: false })}
                        >
                            {t('chat.batchRestore', null, '批量恢复')} ({selectedRowKeys.length})
                        </Button>
                    )}
                </>
            )}
        </Space>
    );

    const emptyText = archiveFilter === 'archived'
        ? t('projects.noArchivedConversations', null, '暂无已归档的项目对话')
        : t('projects.noBoundConversations', null, '暂无绑定对话；在对话页选择本项目即可关联');

    return (
        <SectionCard
            title={t('projects.tabConversations', null, '关联对话')}
            description={t('projects.boundConversationsHint', null, '绑定到本项目的对话；点击可打开会话')}
            extra={<Tag size="small" color="blue" type="light">{rows.length}</Tag>}
        >
            <ErrorBanner error={errorProp(conversations.error)} onRetry={conversations.reload} />
            <DataTable
                columns={columns}
                dataSource={rows}
                rowKey="id"
                loading={conversations.loading}
                toolbar={toolbar}
                rowSelection={canWriteChat ? {
                    selectedRowKeys,
                    onChange: keys => setSelectedRowKeys(keys || [])
                } : undefined}
                pagination={{ pageSize: 10 }}
                emptyText={emptyText}
                onRefresh={() => conversations.reload()}
            />
            <ArchiveLedgerDrawer
                visible={Boolean(ledgerTarget)}
                conversation={ledgerTarget}
                defaultProjectId={projectId}
                fixedProject
                onClose={() => setLedgerTarget(null)}
                onCompleted={() => {
                    conversations.reload({ silent: true });
                    onChanged?.();
                }}
            />
        </SectionCard>
    );
}
