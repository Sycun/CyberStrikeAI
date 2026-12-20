import { useCallback, useEffect, useState } from 'react';
import { Button, Divider, Input, Select, Space, Table, Tag, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { confirmAction, toastError, toastSuccess } from '../../components/ui';
import { errText } from './helpers';

const { Text } = Typography;

function authKindOptions(t) {
    return [
        { value: 'bearer', label: 'Bearer Token' },
        { value: 'cookie', label: 'Cookie' },
        { value: 'password', label: t('projects.credKindPassword', null, "Username & password") },
        { value: 'header', label: t('projects.credKindHeader', null, "Custom header") },
        { value: 'api_key', label: 'API Key' },
        { value: 'other', label: t('projects.credKindOther', null, "Other") }
    ];
}

const STATUS_COLORS = { active: 'green', expired: 'amber', revoked: 'red' };

const EMPTY_DRAFT = {
    label: '',
    auth_kind: 'bearer',
    role_tag: '',
    username: '',
    target_scope: '',
    allowed_purposes: '',
    expires_at: '',
    secret: '',
    notes: ''
};

export default function ProjectCredentialsSection({ projectId, canWrite }) {
    const t = useT();
    const [items, setItems] = useState([]);
    const [loading, setLoading] = useState(false);
    const [showCreate, setShowCreate] = useState(false);
    const [draft, setDraft] = useState(EMPTY_DRAFT);
    const [busy, setBusy] = useState(false);

    const load = useCallback(async () => {
        if (!projectId) return;
        setLoading(true);
        try {
            const res = await api.get(`/projects/${projectId}/credentials`);
            setItems(Array.isArray(res?.credentials) ? res.credentials : []);
        } catch (err) {
            toastError(errText(err, t('projects.credLoadFail', null, "Failed to load project credentials")));
        } finally {
            setLoading(false);
        }
    }, [projectId, t]);

    useEffect(() => { load(); }, [load]);

    const createCredential = async () => {
        if (!draft.label.trim() || !draft.secret.trim()) {
            toastError(t('projects.credRequired', null, "Enter a credential name and secret or password"));
            return;
        }
        setBusy(true);
        try {
            const purposes = draft.allowed_purposes
                .split(/[,，\s]+/)
                .map(s => s.trim())
                .filter(Boolean);
            await api.post(`/projects/${projectId}/credentials`, {
                label: draft.label.trim(),
                auth_kind: draft.auth_kind,
                role_tag: draft.role_tag.trim(),
                username: draft.username.trim(),
                target_scope: draft.target_scope.trim(),
                allowed_purposes: purposes,
                expires_at: draft.expires_at.trim(),
                secret: draft.secret,
                notes: draft.notes.trim()
            });
            toastSuccess(t('projects.credCreated', null, "Encrypted project credential saved"));
            setDraft(EMPTY_DRAFT);
            setShowCreate(false);
            await load();
        } catch (err) {
            toastError(errText(err, t('projects.credCreateFail', null, "Failed to create credential")));
        } finally {
            setBusy(false);
        }
    };

    const revokeCredential = item => {
        confirmAction({
            title: t('projects.credRevokeTitle', null, "Revoke project credential"),
            content: t('projects.credRevokeConfirm', { label: item.label }, "Revoke \"{{label}}\" now? Agents will no longer be able to retrieve this credential from any entry point."),
            type: 'warning',
            onOk: async () => {
                try {
                    await api.post(`/projects/${projectId}/credentials/${item.id}/revoke`, { reason: 'operator_revoked' });
                    toastSuccess(t('projects.credRevoked', null, "Credential revoked"));
                    await load();
                } catch (err) {
                    toastError(errText(err, t('projects.credRevokeFail', null, "Revoke failed")));
                }
            }
        });
    };

    const deleteCredential = item => {
        confirmAction({
            title: t('projects.credDeleteTitle', null, "Delete project credential"),
            content: t('projects.credDeleteConfirm', { label: item.label }, "Permanently delete credential \"{{label}}\"?"),
            type: 'danger',
            onOk: async () => {
                try {
                    await api.delete(`/projects/${projectId}/credentials/${item.id}`);
                    toastSuccess(t('projects.credDeleted', null, "Credential deleted"));
                    await load();
                } catch (err) {
                    toastError(errText(err, t('projects.credDeleteFail', null, "Delete failed")));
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
                        <Text strong>{t('projects.credentialsTitle', null, "Encrypted project credentials")}</Text>
                        <div>
                            <Text type="tertiary" size="small">
                                {t('projects.credentialsHint', null, "Stored with AES-256-GCM encryption for controlled retrieval within this project (chat, multi-agent, workflows and batch tasks) by scope, purpose and expiry. Plaintext is never displayed.")}
                            </Text>
                        </div>
                    </div>
                    {canWrite && (
                        <Button size="small" onClick={() => setShowCreate(v => !v)}>
                            {showCreate ? t('common.cancel', null, "Cancel") : t('projects.credAddBtn', null, "Add credential")}
                        </Button>
                    )}
                </Space>

                {showCreate && canWrite && (
                    <div style={{ marginTop: 12, padding: 12, border: '1px solid var(--semi-color-border)', borderRadius: 6 }}>
                        <Space wrap style={{ width: '100%', marginBottom: 8 }}>
                            <Input placeholder={t('projects.credLabelPlaceholder', null, "Name (e.g. test admin token)")} value={draft.label} onChange={v => setDraft(p => ({ ...p, label: v }))} style={{ width: 220 }} />
                            <Select value={draft.auth_kind} onChange={v => setDraft(p => ({ ...p, auth_kind: v }))} optionList={authKindOptions(t)} style={{ width: 150 }} />
                            <Input placeholder={t('projects.credRoleTagPlaceholder', null, "Role tag (e.g. admin/user)")} value={draft.role_tag} onChange={v => setDraft(p => ({ ...p, role_tag: v }))} style={{ width: 170 }} />
                            <Input placeholder={t('projects.credUsernamePlaceholder', null, "Username (optional)")} value={draft.username} onChange={v => setDraft(p => ({ ...p, username: v }))} style={{ width: 160 }} />
                        </Space>
                        <Space wrap style={{ width: '100%', marginBottom: 8 }}>
                            <Input placeholder={t('projects.credTargetScopePlaceholder', null, "Bound target scope (e.g. app.example.com, 10.0.0.0/24)")} value={draft.target_scope} onChange={v => setDraft(p => ({ ...p, target_scope: v }))} style={{ width: 320 }} />
                            <Input placeholder={t('projects.credPurposesPlaceholder', null, "Allowed purposes (comma-separated, e.g. http_auth,idor_compare)")} value={draft.allowed_purposes} onChange={v => setDraft(p => ({ ...p, allowed_purposes: v }))} style={{ width: 280 }} />
                            <Input placeholder={t('projects.credExpiresPlaceholder', null, "Expiry date (YYYY-MM-DD or RFC3339, optional)")} value={draft.expires_at} onChange={v => setDraft(p => ({ ...p, expires_at: v }))} style={{ width: 240 }} />
                        </Space>
                        <Space wrap style={{ width: '100%', marginBottom: 8 }}>
                            <Input mode="password" placeholder={t('projects.credSecretPlaceholder', null, "Secret / Token / Cookie / password value (stored encrypted, never shown)")} value={draft.secret} onChange={v => setDraft(p => ({ ...p, secret: v }))} style={{ width: 380 }} />
                            <Input placeholder={t('projects.credNotesPlaceholder', null, "Notes (optional)")} value={draft.notes} onChange={v => setDraft(p => ({ ...p, notes: v }))} style={{ width: 240 }} />
                            <Button theme="solid" loading={busy} onClick={createCredential}>
                                {t('projects.credSaveBtn', null, "Save encrypted")}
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
                    empty={t('projects.credEmpty', null, "No encrypted project credentials yet")}
                    columns={[
                        {
                            title: t('projects.credColLabel', null, "Name"),
                            dataIndex: 'label',
                            render: (v, r) => (
                                <Space spacing={6}>
                                    <Text strong>{v}</Text>
                                    {r.role_tag ? <Tag size="small" color="blue">{r.role_tag}</Tag> : null}
                                </Space>
                            )
                        },
                        { title: t('projects.credColKind', null, "Type"), dataIndex: 'auth_kind', width: 95 },
                        { title: t('projects.credColMask', null, "Masked"), dataIndex: 'secret_hint', width: 100 },
                        { title: t('projects.credColTargetScope', null, "Target scope"), dataIndex: 'target_scope', render: v => v || '-' },
                        {
                            title: t('projects.credColPurposes', null, "Allowed purposes"),
                            dataIndex: 'allowed_purposes',
                            render: v => (Array.isArray(v) && v.length > 0 ? v.join(', ') : t('projects.credUnlimited', null, "Unlimited"))
                        },
                        {
                            title: t('common.status', null, "Status"),
                            dataIndex: 'status',
                            width: 90,
                            render: v => <Tag size="small" color={STATUS_COLORS[v] || 'grey'}>{v}</Tag>
                        },
                        {
                            title: t('projects.credColExpires', null, "Expires at"),
                            dataIndex: 'expires_at',
                            width: 150,
                            render: v => (v ? new Date(v).toLocaleDateString() : t('projects.credPermanent', null, "No expiry"))
                        },
                        {
                            title: t('common.actions', null, "Actions"),
                            width: 130,
                            render: (_, r) => canWrite ? (
                                <Space spacing={6}>
                                    {r.status !== 'revoked' && (
                                        <Button size="small" type="warning" onClick={() => revokeCredential(r)}>{t('rbac.revoke', null, "Revoke")}</Button>
                                    )}
                                    <Button size="small" type="danger" onClick={() => deleteCredential(r)}>{t('common.delete', null, "Delete")}</Button>
                                </Space>
                            ) : null
                        }
                    ]}
                />
            </div>
        </>
    );
}
