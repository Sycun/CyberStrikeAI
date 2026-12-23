import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Button, Divider, Input, Select, Space, Table, Tag, Typography } from '@douyinfe/semi-ui';
import { CredentialScopeSelect, CredentialScopeTags } from '../../components/CredentialScopeSelect';
import {
    MAX_CREDENTIAL_SCOPE_LENGTH,
    buildCredentialScopeCandidates,
    joinCredentialScopes,
    parseCredentialScopes
} from '../../lib/credential-scope';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { confirmAction, toastError, toastSuccess } from '../../components/ui';
import { errText } from './helpers';

const { Text } = Typography;

function authKindOptions(t) {
    return [
        { value: 'bearer', label: 'Bearer Token' },
        { value: 'cookie', label: 'Cookie' },
        { value: 'password', label: t('projects.credKindPassword', null, '账号密码') },
        { value: 'header', label: t('projects.credKindHeader', null, '自定义 Header') },
        { value: 'api_key', label: 'API Key' },
        { value: 'other', label: t('projects.credKindOther', null, '其他') }
    ];
}

const STATUS_COLORS = { active: 'green', expired: 'amber', revoked: 'red' };

const EMPTY_DRAFT = {
    label: '',
    auth_kind: 'bearer',
    role_tag: '',
    username: '',
    target_scopes: [],
    allowed_purposes: '',
    expires_at: '',
    secret: '',
    notes: ''
};

export default function ProjectCredentialsSection({ projectId, scopeTargets = [], canWrite }) {
    const t = useT();
    const scopeSelectRef = useRef(null);
    const [items, setItems] = useState([]);
    const [projectAssets, setProjectAssets] = useState([]);
    const [loading, setLoading] = useState(false);
    const [showCreate, setShowCreate] = useState(false);
    const [editingItem, setEditingItem] = useState(null);
    const [draft, setDraft] = useState(EMPTY_DRAFT);
    const [busy, setBusy] = useState(false);

    const load = useCallback(async () => {
        if (!projectId) return;
        setLoading(true);
        try {
            const res = await api.get(`/projects/${projectId}/credentials`);
            setItems(Array.isArray(res?.credentials) ? res.credentials : []);
        } catch (err) {
            toastError(errText(err, t('projects.credLoadFail', null, '读取项目凭据失败')));
        } finally {
            setLoading(false);
        }
    }, [projectId, t]);

    useEffect(() => { load(); }, [load]);

    useEffect(() => {
        if (!showCreate || !projectId) return undefined;
        let cancelled = false;
        api.get('/assets', { project_id: projectId, page: 1, page_size: 50 })
            .then(data => {
                if (!cancelled) setProjectAssets(Array.isArray(data?.assets) ? data.assets : []);
            })
            .catch(() => {
                if (!cancelled) setProjectAssets([]);
            });
        return () => { cancelled = true; };
    }, [showCreate, projectId]);

    const scopeOptions = useMemo(() => buildCredentialScopeCandidates({
        assets: projectAssets,
        scopeTargets,
        existingCredentials: items
    }), [projectAssets, scopeTargets, items]);

    const resetEditor = () => {
        setDraft(EMPTY_DRAFT);
        setEditingItem(null);
        setShowCreate(false);
    };

    const startEdit = item => {
        setEditingItem(item);
        setDraft({
            label: item.label || '',
            auth_kind: item.auth_kind || 'bearer',
            role_tag: item.role_tag || '',
            username: item.username || '',
            target_scopes: parseCredentialScopes(item.target_scopes?.length ? item.target_scopes : item.target_scope),
            allowed_purposes: Array.isArray(item.allowed_purposes) ? item.allowed_purposes.join(', ') : '',
            expires_at: item.expires_at ? String(item.expires_at).slice(0, 10) : '',
            secret: '',
            notes: item.notes || ''
        });
        setShowCreate(true);
    };

    const saveCredential = async () => {
        const isEdit = Boolean(editingItem?.id);
        if (!draft.label.trim() || (!isEdit && !draft.secret.trim())) {
            toastError(t('projects.credRequired', null, '请填写凭据名称与密钥/密码值'));
            return;
        }
        const finalScopes = scopeSelectRef.current ? scopeSelectRef.current.flush() : draft.target_scopes;
        const normalizedScope = joinCredentialScopes(finalScopes);
        if (normalizedScope.length > MAX_CREDENTIAL_SCOPE_LENGTH) {
            toastError(t(
                'deepAssessments.credentials.targetScopeTooLong',
                { max: MAX_CREDENTIAL_SCOPE_LENGTH },
                `适用目标或登录入口总长度不能超过 ${MAX_CREDENTIAL_SCOPE_LENGTH} 字符`
            ));
            return;
        }
        setBusy(true);
        try {
            const purposes = draft.allowed_purposes
                .split(/[;；,，\s]+/)
                .map(s => s.trim())
                .filter(Boolean);
            const payload = {
                label: draft.label.trim(),
                auth_kind: draft.auth_kind,
                role_tag: draft.role_tag.trim(),
                username: draft.username.trim(),
                target_scope: normalizedScope,
                target_scopes: finalScopes,
                allowed_purposes: purposes,
                expires_at: isEdit && !draft.expires_at.trim() && editingItem?.expires_at ? 'clear' : draft.expires_at.trim(),
                secret: draft.secret,
                notes: draft.notes.trim()
            };
            if (isEdit) {
                await api.put(`/projects/${projectId}/credentials/${encodeURIComponent(editingItem.id)}`, {
                    ...payload,
                    expected_revision: editingItem.revision
                });
            } else {
                await api.post(`/projects/${projectId}/credentials`, payload);
            }
            toastSuccess(t('projects.credCreated', null, '项目加密凭据已保存'));
            resetEditor();
            await load();
        } catch (err) {
            toastError(errText(
                err,
                isEdit
                    ? t('projects.credUpdateFail', null, '更新凭据失败')
                    : t('projects.credCreateFail', null, '创建凭据失败')
            ));
        } finally {
            setBusy(false);
        }
    };

    const revokeCredential = item => {
        confirmAction({
            title: t('projects.credRevokeTitle', null, '撤销项目凭据'),
            content: t('projects.credRevokeConfirm', { label: item.label }, `确认立即撤销「${item.label}」？撤销后所有入口的 Agent 将无法再提取该凭据。`),
            type: 'warning',
            onOk: async () => {
                try {
                    await api.post(`/projects/${projectId}/credentials/${item.id}/revoke`, { reason: 'operator_revoked' });
                    toastSuccess(t('projects.credRevoked', null, '凭据已撤销'));
                    await load();
                } catch (err) {
                    toastError(errText(err, t('projects.credRevokeFail', null, '撤销失败')));
                }
            }
        });
    };

    const deleteCredential = item => {
        confirmAction({
            title: t('projects.credDeleteTitle', null, '删除项目凭据'),
            content: t('projects.credDeleteConfirm', { label: item.label }, `确认永久删除凭据「${item.label}」？`),
            type: 'danger',
            onOk: async () => {
                try {
                    await api.delete(`/projects/${projectId}/credentials/${item.id}`);
                    toastSuccess(t('projects.credDeleted', null, '凭据已删除'));
                    await load();
                } catch (err) {
                    toastError(errText(err, t('projects.credDeleteFail', null, '删除失败')));
                }
            }
        });
    };

    return (
        <>
            <Divider margin="12px" />
            <div className="project-form-field">
                <Space style={{ justifyContent: 'space-between', width: '100%' }}>
                    <div>
                        <Text strong>{t('projects.credentialsTitle', null, '项目加密凭据库')}</Text>
                        <div>
                            <Text type="tertiary" size="small">
                                {t('projects.credentialsHint', null, 'AES-256-GCM 加密保存，供本项目下普通对话、多代理、工作流与批量任务按范围/用途/有效期受控提取（绝不回显明文）。')}
                            </Text>
                        </div>
                    </div>
                    {canWrite && (
                        <Button
                            size="small"
                            onClick={() => {
                                if (showCreate) resetEditor();
                                else {
                                    setEditingItem(null);
                                    setDraft(EMPTY_DRAFT);
                                    setShowCreate(true);
                                }
                            }}
                        >
                            {showCreate ? t('common.cancel', null, '取消') : t('projects.credAddBtn', null, '新增凭据')}
                        </Button>
                    )}
                </Space>

                {showCreate && canWrite && (
                    <div style={{ marginTop: 12, padding: 12, border: '1px solid var(--semi-color-border)', borderRadius: 6 }}>
                        <Space wrap style={{ width: '100%', marginBottom: 8 }}>
                            <Input placeholder={t('projects.credLabelPlaceholder', null, '名称（如：测试管理员 Token）')} value={draft.label} onChange={v => setDraft(p => ({ ...p, label: v }))} style={{ width: 220 }} />
                            <Select value={draft.auth_kind} onChange={v => setDraft(p => ({ ...p, auth_kind: v }))} optionList={authKindOptions(t)} style={{ width: 150 }} />
                            <Input placeholder={t('projects.credRoleTagPlaceholder', null, '角色标签（如 admin/user）')} value={draft.role_tag} onChange={v => setDraft(p => ({ ...p, role_tag: v }))} style={{ width: 170 }} />
                            <Input placeholder={t('projects.credUsernamePlaceholder', null, '用户名（可选）')} value={draft.username} onChange={v => setDraft(p => ({ ...p, username: v }))} style={{ width: 160 }} />
                        </Space>
                        <Space wrap style={{ width: '100%', marginBottom: 8 }}>
                            <CredentialScopeSelect
                                ref={scopeSelectRef}
                                value={draft.target_scopes}
                                onChange={scopes => setDraft(p => ({ ...p, target_scopes: scopes }))}
                                options={scopeOptions}
                                disabled={busy}
                                ariaLabel={t('projects.credColTargetScope', null, '目标范围')}
                                placeholder={t('projects.credTargetScopePlaceholder', null, '绑定目标范围（可多选或用 ; / ； / 逗号分隔，如 app.example.com; 10.0.0.0/24）')}
                                style={{ width: 380, maxWidth: '100%' }}
                            />
                            <Input placeholder={t('projects.credPurposesPlaceholder', null, '用途白名单（逗号分隔，如 http_auth,idor_compare）')} value={draft.allowed_purposes} onChange={v => setDraft(p => ({ ...p, allowed_purposes: v }))} style={{ width: 280 }} />
                            <Input placeholder={t('projects.credExpiresPlaceholder', null, '过期日期（YYYY-MM-DD 或 RFC3339，可选）')} value={draft.expires_at} onChange={v => setDraft(p => ({ ...p, expires_at: v }))} style={{ width: 240 }} />
                        </Space>
                        <Space wrap style={{ width: '100%', marginBottom: 8 }}>
                            <Input
                                mode="password"
                                placeholder={editingItem
                                    ? t('projects.credSecretKeepPlaceholder', null, '密钥 / 密码（不修改请留空）')
                                    : t('projects.credSecretPlaceholder', null, '密钥 / Token / Cookie / 密码值（加密保存，不回显）')}
                                value={draft.secret}
                                onChange={v => setDraft(p => ({ ...p, secret: v }))}
                                style={{ width: 380 }}
                            />
                            <Input placeholder={t('projects.credNotesPlaceholder', null, '备注（可选）')} value={draft.notes} onChange={v => setDraft(p => ({ ...p, notes: v }))} style={{ width: 240 }} />
                            <Button theme="solid" loading={busy} onClick={saveCredential}>
                                {t('projects.credSaveBtn', null, '加密保存')}
                            </Button>
                        </Space>
                    </div>
                )}

                <Table
                    size="small"
                    style={{ marginTop: 12 }}
                    loading={loading}
                    pagination={false}
                    rowKey="id"
                    dataSource={items}
                    empty={t('projects.credEmpty', null, '暂无项目加密凭据')}
                    columns={[
                        {
                            title: t('projects.credColLabel', null, '名称'),
                            dataIndex: 'label',
                            render: (v, r) => (
                                <Space spacing={6}>
                                    <Text strong>{v}</Text>
                                    {r.role_tag ? <Tag size="small" color="blue">{r.role_tag}</Tag> : null}
                                </Space>
                            )
                        },
                        { title: t('projects.credColKind', null, '类型'), dataIndex: 'auth_kind', width: 95 },
                        { title: t('projects.credColMask', null, '掩码'), dataIndex: 'secret_hint', width: 100 },
                        {
                            title: t('projects.credColTargetScope', null, '目标范围'),
                            dataIndex: 'target_scope',
                            render: (v, r) => <CredentialScopeTags scope={v} scopes={r.target_scopes} emptyText="-" />
                        },
                        {
                            title: t('projects.credColPurposes', null, '用途限制'),
                            dataIndex: 'allowed_purposes',
                            render: v => (Array.isArray(v) && v.length > 0 ? v.join(', ') : t('projects.credUnlimited', null, '不限'))
                        },
                        {
                            title: t('common.status', null, '状态'),
                            dataIndex: 'status',
                            width: 90,
                            render: v => <Tag size="small" color={STATUS_COLORS[v] || 'grey'}>{v}</Tag>
                        },
                        {
                            title: t('projects.credColExpires', null, '过期时间'),
                            dataIndex: 'expires_at',
                            width: 150,
                            render: v => (v ? new Date(v).toLocaleDateString() : t('projects.credPermanent', null, '长期'))
                        },
                        {
                            title: t('common.actions', null, '操作'),
                            width: 175,
                            render: (_, r) => canWrite ? (
                                <Space spacing={6}>
                                    {r.status !== 'revoked' && (
                                        <Button size="small" onClick={() => startEdit(r)}>{t('common.edit', null, '编辑')}</Button>
                                    )}
                                    {r.status !== 'revoked' && (
                                        <Button size="small" type="warning" onClick={() => revokeCredential(r)}>{t('rbac.revoke', null, '撤销')}</Button>
                                    )}
                                    <Button size="small" type="danger" onClick={() => deleteCredential(r)}>{t('common.delete', null, '删除')}</Button>
                                </Space>
                            ) : null
                        }
                    ]}
                />
            </div>
        </>
    );
}
