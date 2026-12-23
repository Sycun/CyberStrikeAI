/** 任务专属加密测试凭据库（AES-256-GCM 静态加密，前端永不回显明文，支撑多账号越权对照）。 */
import { useEffect, useMemo, useRef, useState } from 'react';
import { Button, Form, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconPlus } from '@douyinfe/semi-icons';
import { useResource } from '../../components/hooks';
import { CredentialScopeSelect, CredentialScopeTags } from '../../components/CredentialScopeSelect';
import { confirmAction, DataTable, Drawer, ErrorBanner, SectionCard, toastError, toastSuccess } from '../../components/ui';
import {
    MAX_CREDENTIAL_SCOPE_LENGTH,
    buildCredentialScopeCandidates,
    joinCredentialScopes,
    parseCredentialScopes
} from '../../lib/credential-scope';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';

const { Text } = Typography;

const AUTH_KIND_LABELS = {
    password: t => t('deepAssessments.credentials.authPassword', null, '账号密码'),
    bearer: () => 'Bearer Token',
    cookie: () => 'Session Cookie',
    api_key: () => 'API Key',
    header: t => t('deepAssessments.credentials.authHeader', null, '自定义 Header'),
    other: t => t('deepAssessments.credentials.authOther', null, '其他凭据')
};
const authKindText = (t, value) => (AUTH_KIND_LABELS[value] ? AUTH_KIND_LABELS[value](t) : value);

function CredentialEditor({ endpoint, item, task, assetGraph, existingCredentials, onClose, onSaved }) {
    const t = useT();
    const formRef = useRef(null);
    const scopeSelectRef = useRef(null);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState(null);
    const [projectAssets, setProjectAssets] = useState([]);
    const [targetScopes, setTargetScopes] = useState(() =>
        parseCredentialScopes(item?.target_scopes?.length ? item.target_scopes : item?.target_scope)
    );
    const isEdit = Boolean(item?.id);

    useEffect(() => {
        setTargetScopes(parseCredentialScopes(item?.target_scopes?.length ? item.target_scopes : item?.target_scope));
    }, [item]);

    useEffect(() => {
        let cancelled = false;
        const projectId = String(task?.project_id || '').trim();
        if (!projectId) {
            setProjectAssets([]);
            return undefined;
        }
        api.get('/assets', { project_id: projectId, page: 1, page_size: 50 })
            .then(data => {
                if (!cancelled) setProjectAssets(Array.isArray(data?.assets) ? data.assets : []);
            })
            .catch(() => {
                if (!cancelled) setProjectAssets([]);
            });
        return () => { cancelled = true; };
    }, [task?.project_id]);

    const scopeOptions = useMemo(() => buildCredentialScopeCandidates({
        assets: [...(Array.isArray(assetGraph?.assets) ? assetGraph.assets : []), ...projectAssets],
        graphNodes: assetGraph?.nodes || [],
        declaredTexts: [task?.objective, task?.scope],
        existingCredentials
    }), [assetGraph?.assets, assetGraph?.nodes, projectAssets, task?.objective, task?.scope, existingCredentials]);

    const submit = async values => {
        const finalScopes = scopeSelectRef.current ? scopeSelectRef.current.flush() : targetScopes;
        const normalizedScope = joinCredentialScopes(finalScopes);
        if (normalizedScope.length > MAX_CREDENTIAL_SCOPE_LENGTH) {
            setError(new Error(t(
                'deepAssessments.credentials.targetScopeTooLong',
                { max: MAX_CREDENTIAL_SCOPE_LENGTH },
                `适用目标或登录入口总长度不能超过 ${MAX_CREDENTIAL_SCOPE_LENGTH} 字符`
            )));
            return;
        }
        setSaving(true);
        setError(null);
        try {
            const payload = {
                label: String(values.label || '').trim(),
                role_tag: String(values.role_tag || '').trim(),
                auth_kind: values.auth_kind || 'password',
                username: String(values.username || '').trim(),
                target_scope: normalizedScope,
                target_scopes: finalScopes,
                secret: String(values.secret || ''),
                notes: String(values.notes || '').trim()
            };
            if (isEdit) {
                await api.put(`${endpoint}/${encodeURIComponent(item.id)}`, { ...payload, revision: item.revision });
            } else {
                await api.post(endpoint, payload);
            }
            toastSuccess(t('deepAssessments.credentials.saved', null, '测试凭据已加密保存'));
            onSaved?.();
        } catch (err) {
            setError(err);
        } finally {
            setSaving(false);
        }
    };

    return (
        <Drawer
            visible
            title={isEdit
                ? t('deepAssessments.credentials.editTitle', null, '编辑测试凭据')
                : t('deepAssessments.credentials.addTitle', null, '新增测试凭据')}
            aria-label={isEdit
                ? t('deepAssessments.credentials.editTitle', null, '编辑测试凭据')
                : t('deepAssessments.credentials.addTitle', null, '新增测试凭据')}
            onCancel={onClose}
            width={520}
            closable={!saving}
            closeOnEsc={!saving}
            maskClosable={!saving}
            footer={(
                <div className="assessment-form-actions">
                    <Button onClick={onClose} disabled={saving}>{t('common.cancel', null, '取消')}</Button>
                    <Button theme="solid" type="primary" onClick={() => formRef.current?.submitForm()} loading={saving}>
                        {t('deepAssessments.credentials.saveEncrypted', null, '加密保存')}
                    </Button>
                </div>
            )}
        >
            <Text type="tertiary">
                {t('deepAssessments.credentials.description', null, '口令/令牌采用 AES-256-GCM 绑定当前测评 ID 静态加密存储，列表不回显明文；活跃 Worker 可通过 assessment_credentials 工具按角色取用做水平/垂直越权对照，回执落库自动脱敏。')}
            </Text>
            <Form
                getFormApi={inst => { formRef.current = inst; }}
                initValues={{ auth_kind: 'password', ...item, secret: '' }}
                labelPosition="top"
                onSubmit={submit}
                disabled={saving}
            >
                <div className="assessment-form-grid">
                    <Form.Input
                        field="label"
                        label={t('deepAssessments.credentials.name', null, '凭据名称')}
                        placeholder={t('deepAssessments.credentials.namePlaceholder', null, '例如：普通买家账号 A')}
                        maxLength={120}
                        rules={[{ required: true, message: t('deepAssessments.credentials.nameRequired', null, '请填写凭据名称') }]}
                    />
                    <Form.Input
                        field="role_tag"
                        label={t('deepAssessments.credentials.roleTag', null, '角色标识（推荐）')}
                        placeholder={t('deepAssessments.credentials.roleTagPlaceholder', null, '例如：admin / user_a / user_b')}
                        maxLength={80}
                    />
                    <Form.Select
                        field="auth_kind"
                        label={t('deepAssessments.credentials.authKind', null, '认证方式')}
                        optionList={Object.entries(AUTH_KIND_LABELS).map(([value, label]) => ({ value, label: label(t) }))}
                        style={{ width: '100%' }}
                    />
                    <Form.Input
                        field="username"
                        label={t('deepAssessments.credentials.username', null, '账号名 / Header 名（选填）')}
                        placeholder={t('deepAssessments.credentials.usernamePlaceholder', null, '例如：alice@corp.test 或 X-Api-Key')}
                        maxLength={200}
                    />
                </div>
                <Form.Slot label={t('deepAssessments.credentials.targetScope', null, '适用目标或登录入口（选填）')}>
                    <CredentialScopeSelect
                        ref={scopeSelectRef}
                        value={targetScopes}
                        onChange={setTargetScopes}
                        options={scopeOptions}
                        disabled={saving}
                        ariaLabel={t('deepAssessments.credentials.targetScope', null, '适用目标或登录入口（选填）')}
                        placeholder={t('deepAssessments.credentials.targetScopePlaceholder', null, '可多选关联目标，或输入/粘贴多个登录入口（支持 ; / ； 分隔）')}
                    />
                    <div style={{ marginTop: 4 }}>
                        <Text type="tertiary" size="small">
                            {t('deepAssessments.credentials.targetScopeHint', null, '统一账号可同时勾选或输入多个登录入口与适用子站，输入 ; / ； 或粘贴多行会自动拆分为多个标签。')}
                        </Text>
                    </div>
                </Form.Slot>
                <Form.Input
                    field="secret"
                    mode="password"
                    label={isEdit
                        ? t('deepAssessments.credentials.secretEditLabel', { hint: item.secret_hint || '' }, `密码 / Token（留空保留原密文 ${item.secret_hint || ''}）`)
                        : t('deepAssessments.credentials.secretNewLabel', null, '密码 / Token 原文')}
                    placeholder={isEdit
                        ? t('deepAssessments.credentials.secretKeepPlaceholder', null, '不修改密文请留空')
                        : t('deepAssessments.credentials.secretNewPlaceholder', null, '输入密码、Bearer Token 或 Cookie 值')}
                    rules={isEdit ? [] : [{ required: true, message: t('deepAssessments.credentials.secretRequired', null, '请填写密码或令牌内容') }]}
                />
                <Form.TextArea field="notes" label={t('deepAssessments.credentials.notes', null, '测试说明（选填）')} rows={2} maxLength={1000} />
                <ErrorBanner error={error} />
            </Form>
        </Drawer>
    );
}

export default function TaskCredentialsCard({ id, task, assetGraph, canWrite, reloadToken }) {
    const t = useT();
    const endpoint = `/deep-assessments/${id}/credentials`;
    const resource = useResource(() => api.get(endpoint), [endpoint, reloadToken]);
    const items = resource.data?.credentials || [];
    const [editing, setEditing] = useState(null);

    const removeCred = record => {
        confirmAction({
            title: t('deepAssessments.credentials.deleteTitle', null, '删除测试凭据'),
            content: t('deepAssessments.credentials.deleteContent', { label: record.label }, `确认删除测试凭据「${record.label}」？`),
            okText: t('deepAssessments.credentials.delete', null, '删除'),
            onOk: async () => {
                try {
                    await api.del(`${endpoint}/${encodeURIComponent(record.id)}`);
                    toastSuccess(t('deepAssessments.credentials.deleted', null, '已删除测试凭据'));
                    resource.reload();
                } catch (err) {
                    toastError(err, t('deepAssessments.credentials.deleteFailed', null, '删除失败'));
                }
            }
        });
    };

    const columns = [
        { title: t('deepAssessments.credentials.colLabel', null, '凭据名称'), dataIndex: 'label', render: (v, r) => <Text strong>{v || r.id}</Text> },
        {
            title: t('deepAssessments.credentials.colRoleTag', null, '角色标签'),
            dataIndex: 'role_tag',
            width: 120,
            render: v => v ? <Tag size="small" color="cyan">{v}</Tag> : '—'
        },
        {
            title: t('deepAssessments.credentials.colAuthKind', null, '认证类型'),
            dataIndex: 'auth_kind',
            width: 130,
            render: v => <Tag size="small">{authKindText(t, v) || v}</Tag>
        },
        { title: t('deepAssessments.credentials.colUsername', null, '账号 / 标识'), dataIndex: 'username', render: v => v || '—' },
        { title: t('deepAssessments.credentials.colSecretHint', null, '密文掩码'), dataIndex: 'secret_hint', width: 120, render: v => <Text code>{v || '••••'}</Text> },
        {
            title: t('deepAssessments.credentials.colScope', null, '适用范围'),
            dataIndex: 'target_scope',
            render: (v, r) => <CredentialScopeTags scope={v} scopes={r.target_scopes} emptyText="—" />
        },
        ...(canWrite ? [{
            title: t('common.actions', null, '操作'),
            width: 140,
            render: (_, record) => (
                <Space>
                    <Button size="small" theme="borderless" onClick={() => setEditing(record)}>{t('deepAssessments.credentials.edit', null, '编辑')}</Button>
                    <Button size="small" type="danger" theme="borderless" icon={<IconDelete />} onClick={() => removeCred(record)} />
                </Space>
            )
        }] : [])
    ];

    return (
        <SectionCard
            title={t('deepAssessments.credentials.sectionTitle', null, '任务专属测试凭据库（静态加密）')}
            description={t('deepAssessments.credentials.sectionDescription', null, '配置多角色测试账号（如 admin / user_a / user_b）供 Worker 按需执行越权与鉴权对比，口令加密存储且回执自动脱敏。')}
            extra={canWrite ? (
                <Button icon={<IconPlus />} size="small" onClick={() => setEditing({ auth_kind: 'password' })}>
                    {t('deepAssessments.credentials.add', null, '新增凭据')}
                </Button>
            ) : null}
        >
            <ErrorBanner error={resource.error} onRetry={resource.reload} />
            <DataTable
                columns={columns}
                dataSource={items}
                rowKey="id"
                loading={resource.loading}
                pagination={false}
                emptyText={t('deepAssessments.credentials.empty', null, '暂未配置测试账号凭据。')}
            />
            {editing && canWrite ? (
                <CredentialEditor
                    endpoint={endpoint}
                    item={editing}
                    task={task}
                    assetGraph={assetGraph}
                    existingCredentials={items}
                    onClose={() => setEditing(null)}
                    onSaved={() => {
                        setEditing(null);
                        resource.reload();
                    }}
                />
            ) : null}
        </SectionCard>
    );
}
