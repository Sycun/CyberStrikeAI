/** 规则先在本页暂存，保存时使用 If-Match 防止覆盖其他人的修改。 */
import { useCallback, useEffect, useState } from 'react';
import { Button, Space, Switch, Tag, Typography } from '@douyinfe/semi-ui';
import { IconPlayCircle, IconPlus, IconRefresh, IconShieldStroked, IconTick } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import {
    ErrorBanner, PageHeader, SectionCard, confirmAction, toastError, toastSuccess
} from '../../components/ui';
import { arrayMove } from '../../components/SortableTable';
import RuleEditor from './RuleEditor';
import RuleList from './RuleList';
import { TestDrawer } from './TestPanel';
import { MAX_RULES, configWriteScope, isDirty, newRuleId, normalizeConfig, requestConfig, ruleName } from './utils';
import './page.css';

const { Text } = Typography;

export default function ToolGuardPage() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canRead = hasPermission('config:read');
    const hasWrite = hasPermission('config:write');
    const accessPath = hasPermission('auth:self') ? '/rbac/me' : '/auth/validate';
    const [writeScope, setWriteScope] = useState(null);
    const canWrite = hasWrite && writeScope === 'all';
    const [config, setConfig] = useState(null);
    const [saved, setSaved] = useState(null);
    const [etag, setEtag] = useState('');
    const [loading, setLoading] = useState(canRead);
    const [loadError, setLoadError] = useState(null);
    const [actionError, setActionError] = useState(null);
    const [saving, setSaving] = useState(false);
    const [editor, setEditor] = useState(null);
    const [testing, setTesting] = useState(false);
    const busy = loading || saving;
    const dirty = isDirty(config, saved);

    const acceptResponse = useCallback(async response => {
        const normalized = normalizeConfig(await response.json());
        setConfig(normalized);
        setSaved(normalized);
        setEtag(response.headers.get('ETag') || '');
        setActionError(null);
        setLoadError(null);
    }, []);

    const load = useCallback(async () => {
        if (!canRead) return;
        setLoading(true);
        setLoadError(null);
        try {
            // 只读账号无需额外请求。范围查询失败时仍可查看和验证规则。
            const [response, scope] = await Promise.all([
                api.raw('/tool-guard'),
                hasWrite ? api.get(accessPath).then(configWriteScope).catch(() => null) : 'none'
            ]);
            setWriteScope(scope);
            await acceptResponse(response);
        } catch (error) {
            setLoadError(error);
        } finally {
            setLoading(false);
        }
    }, [canRead, hasWrite, accessPath, acceptResponse]);

    useEffect(() => { load(); }, [load]);

    const reloadSafely = () => {
        if (!dirty) { load(); return; }
        confirmAction({
            title: t('toolGuard.reloadTitle'),
            content: t('toolGuard.reloadConfirm'),
            okText: t('common.refresh'),
            cancelText: t('common.cancel'),
            onOk: load
        });
    };

    const update = patch => {
        if (!canWrite || busy) return;
        setConfig(current => ({ ...current, ...patch }));
        setActionError(null);
    };

    const editRule = index => {
        const rule = config.rules[index] || { id: newRuleId(), name: '', enabled: true, pattern: '', message: '' };
        setEditor({ index, rule });
    };

    const replaceRule = (index, rule) => {
        const rules = [...config.rules];
        rules[index] = rule;
        update({ rules });
    };

    const deleteRule = index => {
        confirmAction({
            title: t('toolGuard.deleteTitle', { name: ruleName(t, config.rules[index]) }),
            content: t('toolGuard.deleteHint'),
            okText: t('toolGuard.deleteRule'),
            cancelText: t('common.cancel'),
            onOk: () => update({ rules: config.rules.filter((_, i) => i !== index) })
        });
    };

    const moveRule = (index, delta) => {
        const target = index + delta;
        if (target < 0 || target >= config.rules.length) return;
        const rules = [...config.rules];
        [rules[index], rules[target]] = [rules[target], rules[index]];
        update({ rules });
    };

    const reorderRules = (fromIndex, toIndex) => {
        if (fromIndex < 0 || toIndex < 0 || fromIndex >= config.rules.length || toIndex >= config.rules.length || fromIndex === toIndex) {
            return;
        }
        update({ rules: arrayMove(config.rules, fromIndex, toIndex) });
    };

    const save = async () => {
        if (!canWrite || busy || !dirty) return;
        if (!etag) {
            setActionError(new Error(t('toolGuard.versionRequired')));
            return;
        }
        setSaving(true);
        setActionError(null);
        try {
            await acceptResponse(await api.raw('/tool-guard', {
                method: 'PUT',
                body: requestConfig(config),
                headers: { 'If-Match': etag }
            }));
            toastSuccess(t('toolGuard.saveSuccess'));
        } catch (error) {
            // 编辑期间权限发生变化时保留未保存的草稿，并停止继续写入。
            if (error.status === 403) setWriteScope('none');
            setActionError(error);
            toastError(error, t('toolGuard.saveFailed'));
        } finally {
            setSaving(false);
        }
    };

    if (!canRead) {
        return (
            <div className="tool-guard-page">
                <PageHeader title={t('toolGuard.title')} />
                <ErrorBanner error={new Error(t('toolGuard.noPermission'))} />
            </div>
        );
    }

    const ruleCount = config?.rules.length || 0;
    const enabledCount = config?.rules.filter(rule => rule.enabled).length || 0;
    const conflict = ['tool_guard_conflict', 'tool_guard_version_required'].includes(actionError?.payload?.code);
    return (
        <div className="tool-guard-page">
            <PageHeader title={t('toolGuard.title')} description={t('toolGuard.description')}
                extra={(
                    <>
                        {dirty && <>
                            <Tag color="amber">{t('toolGuard.unsaved')}</Tag>
                            <Button disabled={busy} onClick={() => { setConfig(saved); setActionError(null); }}>{t('toolGuard.reset')}</Button>
                        </>}
                        <Button icon={<IconRefresh />} onClick={reloadSafely} loading={loading} disabled={saving}>
                            {t('common.refresh')}
                        </Button>
                        {canWrite && <Button theme="solid" icon={<IconTick />} loading={saving}
                            disabled={!dirty || busy} onClick={save}>{t('toolGuard.save')}</Button>}
                    </>
                )}
            />
            {loading && !config && <SectionCard><Text type="tertiary">{t('toolGuard.loading')}</Text></SectionCard>}
            <ErrorBanner error={loadError} onRetry={reloadSafely} />
            <ErrorBanner error={actionError} onRetry={conflict ? reloadSafely : undefined} />

            {config && (
                <>
                    <SectionCard bodyClassName="tool-guard-policy">
                        <IconShieldStroked size="extra-large" className={config.enabled ? 'is-enabled' : ''} />
                        <div>
                            <Text strong>{t(config.enabled ? 'toolGuard.protectionOn' : 'toolGuard.protectionOff')}</Text>
                            <Text type="tertiary" size="small">{t('toolGuard.scopeHint')}</Text>
                            {!canWrite && <Text type={writeScope === null ? 'warning' : 'secondary'} size="small">
                                {t(writeScope === null ? 'toolGuard.scopeUnavailable' : 'toolGuard.readOnly')}
                            </Text>}
                        </div>
                        <Switch checked={config.enabled} disabled={!canWrite || busy}
                            onChange={enabled => update({ enabled })} aria-label={t('toolGuard.enabled')} />
                    </SectionCard>

                    <SectionCard
                        title={(
                            <Space wrap>
                                {t('toolGuard.rulesTitle')}
                                <Text size="small" type="tertiary">
                                    {t('toolGuard.ruleCount', { enabled: enabledCount, total: ruleCount })}
                                </Text>
                            </Space>
                        )}
                        description={t('toolGuard.rulesHint')}
                        extra={(
                            <Space wrap>
                                <Button icon={<IconPlayCircle />} disabled={busy || !ruleCount} onClick={() => setTesting(true)}>
                                    {t('toolGuard.testAll')}
                                </Button>
                                {canWrite && <Button theme="solid" icon={<IconPlus />} disabled={busy || ruleCount >= MAX_RULES}
                                    onClick={() => editRule(ruleCount)}>{t('toolGuard.addRule')}</Button>}
                            </Space>
                        )}
                    >
                        {ruleCount >= MAX_RULES && <Text type="warning" size="small">{t('toolGuard.tooManyRules')}</Text>}
                        <RuleList rules={config.rules} saved={saved.rules} canWrite={canWrite} disabled={busy}
                            onToggle={(index, enabled) => replaceRule(index, { ...config.rules[index], enabled })}
                            onMove={moveRule} onReorder={reorderRules} onEdit={editRule} onDelete={deleteRule} />
                    </SectionCard>

                    {editor && <RuleEditor initial={editor.rule} adding={editor.index === ruleCount}
                        canWrite={canWrite} onCancel={() => setEditor(null)}
                        onApply={rule => { replaceRule(editor.index, rule); setEditor(null); }} />}
                    <TestDrawer visible={testing} config={config} onCancel={() => setTesting(false)} />
                </>
            )}
        </div>
    );
}
