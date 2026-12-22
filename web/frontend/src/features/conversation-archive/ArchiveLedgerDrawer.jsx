/** 对话“总结入账并归档”抽屉：AI 提炼非漏洞上下文与已测阴性路线，支持勾选/编辑后写入项目账本并归档会话。 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
    Banner, Button, Checkbox, Input, Select, Skeleton, Space, Tag, TextArea, Typography
} from '@douyinfe/semi-ui';
import { IconDelete, IconPlus, IconRefresh } from '@douyinfe/semi-icons';
import { archiveConversation, previewLedger, commitLedger, ledgerCounts } from './requests';
import { useT } from '../../lib/i18n';
import { activeProjectOptions } from '../../lib/project-options';
import { Drawer, toastError, toastSuccess, toastWarning } from '../../components/ui';
import { FACT_CATEGORIES, categoryOptionsFor } from '../../lib/project-categories';
import { errText } from '../../lib/api-error-text';

const { Text } = Typography;

const LEDGER_CATEGORIES = FACT_CATEGORIES.filter(item => (
    ['target', 'auth', 'infra', 'business', 'note', 'finding', 'chain', 'exploit', 'poc'].includes(item.value)
));

function makeEditableRows(items) {
    return (Array.isArray(items) ? items : []).map((item, idx) => ({
        _uid: `item-${Date.now()}-${idx}`,
        checked: true,
        fact_key: item.fact_key || '',
        category: item.category || 'note',
        summary: item.summary || '',
        body: item.body || '',
        asset_ids: Array.isArray(item.asset_ids) ? item.asset_ids : [],
        execution_ids: Array.isArray(item.execution_ids) ? item.execution_ids : [],
        links: Array.isArray(item.links) ? item.links : [],
        merge_mode: item.merge_mode || 'create'
    }));
}

export default function ArchiveLedgerDrawer({
    visible,
    conversation,
    defaultProjectId = '',
    fixedProject = false,
    projects = [],
    aiChannelId = '',
    onClose,
    onCompleted
}) {
    const t = useT();
    const convId = conversation?.id || '';
    const boundProjectId = conversation?.projectId || conversation?.project_id || '';
    const alreadyArchived = Boolean(conversation?.archived);

    const [projectId, setProjectId] = useState(boundProjectId || defaultProjectId || '');
    const [digest, setDigest] = useState('');
    const [rows, setRows] = useState([]);
    const [archiveAfter, setArchiveAfter] = useState(!alreadyArchived);
    const [extracting, setExtracting] = useState(false);
    const [saving, setSaving] = useState(false);
    const [previewError, setPreviewError] = useState('');
    const autoExtractedKey = useRef('');
    const committing = useRef(false);
    const previewSequence = useRef(0);

    const projectOptions = useMemo(
        () => activeProjectOptions(projects, t, { currentId: projectId }),
        [projectId, projects, t]
    );
    const categoryOptions = useMemo(
        () => categoryOptionsFor(t, LEDGER_CATEGORIES),
        [t]
    );

    const runPreview = useCallback(async (targetPid) => {
        const pid = String(targetPid || '').trim();
        if (!convId || !pid) return;
        const sequence = ++previewSequence.current;
        setExtracting(true);
        setPreviewError('');
        try {
            const res = await previewLedger(convId, {
                projectId: pid,
                aiChannelId: aiChannelId || undefined
            });
            if (sequence !== previewSequence.current) return;
            setDigest(String(res?.digest || '').trim());
            setRows(makeEditableRows(res?.items));
        } catch (error) {
            if (sequence !== previewSequence.current) return;
            setPreviewError(errText(error, t('projects.ledgerPreviewFailed', null, 'AI 提炼项目账本失败')));
        } finally {
            if (sequence === previewSequence.current) setExtracting(false);
        }
    }, [aiChannelId, convId, t]);

    useEffect(() => {
        if (!visible || !convId) {
            previewSequence.current++;
            setExtracting(false);
            autoExtractedKey.current = '';
            return;
        }
        const initialPid = boundProjectId || defaultProjectId || '';
        setProjectId(initialPid);
        setDigest('');
        setRows([]);
        setPreviewError('');
        setArchiveAfter(!alreadyArchived);
        if (initialPid) {
            const key = `${convId}:${initialPid}`;
            if (autoExtractedKey.current !== key) {
                autoExtractedKey.current = key;
                void runPreview(initialPid);
            }
        }
    }, [alreadyArchived, boundProjectId, convId, defaultProjectId, runPreview, visible]);

    const selectedRows = useMemo(
        () => rows.filter(row => row.checked && (row.summary.trim() || row.body.trim())),
        [rows]
    );

    const updateRow = (uid, patch) => {
        setRows(prev => prev.map(row => (row._uid === uid ? { ...row, ...patch } : row)));
    };

    const removeRow = (uid) => {
        setRows(prev => prev.filter(row => row._uid !== uid));
    };

    const addManualRow = () => {
        setRows(prev => ([
            ...prev,
            {
                _uid: `manual-${Date.now()}-${prev.length}`,
                checked: true,
                fact_key: 'test/',
                category: 'note',
                summary: '',
                body: '',
                asset_ids: [],
                execution_ids: [],
                links: [],
                merge_mode: 'create'
            }
        ]));
    };

    const handleCommit = async () => {
        if (!convId || extracting || committing.current) return;
        const pid = String(projectId || '').trim();
        if (selectedRows.length > 0 && !pid) {
            toastWarning(t('projects.ledgerProjectRequired', null, '请先选择目标项目'));
            return;
        }
        committing.current = true;
        setSaving(true);
        try {
            if (selectedRows.length === 0 && archiveAfter && !alreadyArchived) {
                const res = await archiveConversation(convId, true);
                toastSuccess(t('chat.archived', null, '对话已归档'));
                onCompleted?.(res);
                onClose?.();
                return;
            }
            const payloadItems = selectedRows.map(row => ({
                fact_key: row.fact_key.trim(),
                category: row.category || 'note',
                summary: row.summary.trim(),
                body: row.body.trim(),
                asset_ids: row.asset_ids,
                execution_ids: row.execution_ids,
                links: row.links
            }));
            const shouldArchive = alreadyArchived ? true : archiveAfter;
            const res = await commitLedger(convId, {
                projectId: pid,
                digest,
                items: payloadItems,
                archive: shouldArchive
            });
            const { created, updated } = ledgerCounts(res);
            if (shouldArchive && !alreadyArchived) {
                toastSuccess(t('projects.ledgerCommitArchiveSuccess', { created, updated },
                    `已沉淀至项目账本（新建 ${created} / 更新 ${updated}）并归档对话`));
            } else {
                toastSuccess(t('projects.ledgerCommitSuccess', { created, updated },
                    `已写入项目账本（新建 ${created} / 更新 ${updated}）`));
            }
            onCompleted?.(res);
            onClose?.();
        } catch (error) {
            toastError(errText(error, t('projects.ledgerCommitFailed', null, '保存项目账本失败')));
        } finally {
            committing.current = false;
            setSaving(false);
        }
    };

    let okText = t('projects.ledgerCommitOnly', null, '仅写入账本');
    if (selectedRows.length === 0 && archiveAfter && !alreadyArchived) {
        okText = t('projects.ledgerArchiveOnly', null, '不写账本，直接归档');
    } else if (archiveAfter && !alreadyArchived) {
        okText = t('projects.ledgerCommitAndArchive', null, '写入账本并归档');
    }
    const okDisabled = extracting || (selectedRows.length === 0 && (!archiveAfter || alreadyArchived));

    return (
        <Drawer
            visible={visible}
            title={t('projects.ledgerDrawerTitle', null, '总结至项目账本并归档')}
            width={720}
            onCancel={() => { if (!committing.current) onClose?.(); }}
            onOk={handleCommit}
            okText={okText}
            confirmLoading={saving}
            okButtonProps={{ disabled: okDisabled }}
        >
            <div className="project-ledger-drawer">
                <div className="project-ledger-meta">
                    <Text strong>{conversation?.title || convId}</Text>
                    <Text type="tertiary" size="small"><code>{convId}</code></Text>
                </div>

                {!fixedProject && !boundProjectId && (
                    <div className="project-ledger-project-row">
                        <Text strong size="small">{t('projects.ledgerTargetProject', null, '目标项目')}</Text>
                        <Space style={{ width: '100%' }}>
                            <Select
                                value={projectId}
                                disabled={saving}
                                optionList={projectOptions}
                                placeholder={t('projects.ledgerSelectProjectPlaceholder', null, '选择要沉淀账本的目标项目')}
                                onChange={val => {
                                    const nextPid = String(val || '');
                                    if (nextPid === projectId) return;
                                    previewSequence.current++;
                                    setProjectId(nextPid);
                                    setDigest('');
                                    setRows([]);
                                    setPreviewError('');
                                    setExtracting(false);
                                    if (nextPid) void runPreview(nextPid);
                                }}
                                style={{ flex: 1, minWidth: 260 }}
                            />
                        </Space>
                    </div>
                )}

                <div className="project-ledger-toolbar">
                    <Text strong size="small">
                        {t('projects.ledgerItemsTitle', { selected: selectedRows.length, total: rows.length },
                            `待写入账本条目 (${selectedRows.length}/${rows.length})`)}
                    </Text>
                    <Space>
                        <Button
                            size="small"
                            icon={<IconPlus />}
                            onClick={addManualRow}
                            disabled={extracting || saving}
                        >
                            {t('projects.ledgerAddManualItem', null, '+ 手动新增条目')}
                        </Button>
                        <Button
                            size="small"
                            icon={<IconRefresh />}
                            loading={extracting}
                            disabled={!projectId || saving}
                            onClick={() => runPreview(projectId)}
                        >
                            {t('projects.ledgerExtractBtn', null, 'AI 重新提炼')}
                        </Button>
                    </Space>
                </div>

                {previewError ? (
                    <Banner type="warning" bordered closeIcon={null} description={previewError} />
                ) : null}

                {extracting ? (
                    <div className="project-ledger-loading">
                        <Text type="tertiary" size="small">
                            {t('projects.ledgerExtracting', null, '正在使用当前模型提炼会话关键认知与已测路线…')}
                        </Text>
                        <Skeleton placeholder={<Skeleton.Paragraph rows={6} />} loading />
                    </div>
                ) : null}

                {!extracting && digest ? (
                    <Banner
                        type="info"
                        bordered
                        closeIcon={null}
                        title={t('projects.ledgerDigestTitle', null, '会话沉淀摘要')}
                        description={digest}
                    />
                ) : null}

                {!extracting && rows.length === 0 ? (
                    <Banner
                        type="info"
                        bordered
                        closeIcon={null}
                        description={t('projects.ledgerNoItemsHint', null, '未提炼出额外的非漏洞增量条目；你可直接归档对话，或手动新增账本条目。')}
                    />
                ) : null}

                {!extracting && rows.map(row => (
                    <div key={row._uid} className="project-ledger-item-card">
                        <div className="project-ledger-item-head">
                            <Space wrap>
                                <Checkbox
                                    checked={row.checked}
                                    onChange={event => updateRow(row._uid, { checked: event.target.checked })}
                                />
                                <Tag size="small" color={row.merge_mode === 'update' ? 'amber' : 'green'} type="light">
                                    {row.merge_mode === 'update'
                                        ? t('projects.ledgerMergeUpdate', null, '合并更新')
                                        : t('projects.ledgerMergeCreate', null, '新建')}
                                </Tag>
                                {row.asset_ids.length > 0 && (
                                    <Tag size="small" color="blue" type="light">
                                        {t('projects.ledgerLinkedAssets', { count: row.asset_ids.length }, `关联资产 ${row.asset_ids.length}`)}
                                    </Tag>
                                )}
                                {row.execution_ids.length > 0 && (
                                    <Tag size="small" color="cyan" type="light">
                                        {t('projects.ledgerLinkedReceipts', { count: row.execution_ids.length }, `回执 ${row.execution_ids.length}`)}
                                    </Tag>
                                )}
                            </Space>
                            <Button
                                size="small"
                                theme="borderless"
                                type="danger"
                                icon={<IconDelete />}
                                aria-label={t('projects.ledgerRemoveItem', null, '移除条目')}
                                title={t('projects.ledgerRemoveItem', null, '移除条目')}
                                onClick={() => removeRow(row._uid)}
                            />
                        </div>
                        <div className="project-ledger-item-grid">
                            <Input
                                size="small"
                                value={row.fact_key}
                                placeholder={t('projects.ledgerFactKeyPlaceholder', null, '例如 target/api.example.com 或 test/api-graphql')}
                                onChange={value => updateRow(row._uid, { fact_key: value })}
                            />
                            <Select
                                size="small"
                                value={row.category}
                                optionList={categoryOptions}
                                onChange={value => updateRow(row._uid, { category: value })}
                                style={{ width: 170 }}
                            />
                        </div>
                        <Input
                            size="small"
                            value={row.summary}
                            placeholder={t('projects.ledgerSummaryPlaceholder', null, '单行摘要：对象 + 关键事实或已测排除结论')}
                            onChange={value => updateRow(row._uid, { summary: value })}
                        />
                        <TextArea
                            rows={4}
                            value={row.body}
                            placeholder={t('projects.ledgerBodyPlaceholder', null, '详细上下文、已测条件、证据与复测触发条件（Markdown）')}
                            onChange={value => updateRow(row._uid, { body: value })}
                        />
                    </div>
                ))}

                {!alreadyArchived && (
                    <div className="project-ledger-footer-opt">
                        <Checkbox
                            checked={archiveAfter}
                            onChange={event => setArchiveAfter(event.target.checked)}
                        >
                            {t('projects.ledgerArchiveCheckbox', null, '保存账本后同时归档该对话（从活跃对话列表中隐藏，保留原始消息与证据）')}
                        </Checkbox>
                    </div>
                )}
            </div>
        </Drawer>
    );
}
