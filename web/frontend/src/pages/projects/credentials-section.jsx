import { useCallback, useEffect, useState } from 'react';
import { Button, Divider, Input, Select, Space, Table, Tag, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { confirmAction, toastError, toastSuccess } from '../../components/ui';
import { errText } from './helpers';

const { Text } = Typography;

const AUTH_KIND_OPTIONS = [
    { value: 'bearer', label: 'Bearer Token' },
    { value: 'cookie', label: 'Cookie' },
    { value: 'password', label: '账号密码' },
    { value: 'header', label: '自定义 Header' },
    { value: 'api_key', label: 'API Key' },
    { value: 'other', label: '其他' }
];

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
            toastError(errText(err, t('projects.credLoadFail', null, '读取项目凭据失败')));
        } finally {
            setLoading(false);
        }
    }, [projectId, t]);

    useEffect(() => { load(); }, [load]);

    const createCredential = async () => {
        if (!draft.label.trim() || !draft.secret.trim()) {
            toastError(t('projects.credRequired', null, '请填写凭据名称与密钥/密码值'));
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
            toastSuccess(t('projects.credCreated', null, '项目加密凭据已保存'));
            setDraft(EMPTY_DRAFT);
            setShowCreate(false);
            await load();
        } catch (err) {
            toastError(errText(err, t('projects.credCreateFail', null, '创建凭据失败')));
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
                        <Button size="small" onClick={() => setShowCreate(v => !v)}>
                            {showCreate ? t('common.cancel', null, '取消') : t('projects.credAddBtn', null, '新增凭据')}
                        </Button>
                    )}
                </Space>

                {showCreate && canWrite && (
                    <div style={{ marginTop: 12, padding: 12, border: '1px solid var(--semi-color-border)', borderRadius: 6 }}>
                        <Space wrap style={{ width: '100%', marginBottom: 8 }}>
                            <Input placeholder="名称（如：测试管理员 Token）" value={draft.label} onChange={v => setDraft(p => ({ ...p, label: v }))} style={{ width: 220 }} />
                            <Select value={draft.auth_kind} onChange={v => setDraft(p => ({ ...p, auth_kind: v }))} optionList={AUTH_KIND_OPTIONS} style={{ width: 150 }} />
                            <Input placeholder="角色标签（如 admin/user）" value={draft.role_tag} onChange={v => setDraft(p => ({ ...p, role_tag: v }))} style={{ width: 170 }} />
                            <Input placeholder="用户名（可选）" value={draft.username} onChange={v => setDraft(p => ({ ...p, username: v }))} style={{ width: 160 }} />
                        </Space>
                        <Space wrap style={{ width: '100%', marginBottom: 8 }}>
                            <Input placeholder="绑定目标范围（如 app.example.com, 10.0.0.0/24）" value={draft.target_scope} onChange={v => setDraft(p => ({ ...p, target_scope: v }))} style={{ width: 320 }} />
                            <Input placeholder="用途白名单（逗号分隔，如 http_auth,idor_compare）" value={draft.allowed_purposes} onChange={v => setDraft(p => ({ ...p, allowed_purposes: v }))} style={{ width: 280 }} />
                            <Input placeholder="过期日期（YYYY-MM-DD 或 RFC3339，可选）" value={draft.expires_at} onChange={v => setDraft(p => ({ ...p, expires_at: v }))} style={{ width: 240 }} />
                        </Space>
                        <Space wrap style={{ width: '100%', marginBottom: 8 }}>
                            <Input mode="password" placeholder="密钥 / Token / Cookie / 密码值（加密保存，不回显）" value={draft.secret} onChange={v => setDraft(p => ({ ...p, secret: v }))} style={{ width: 380 }} />
                            <Input placeholder="备注（可选）" value={draft.notes} onChange={v => setDraft(p => ({ ...p, notes: v }))} style={{ width: 240 }} />
                            <Button theme="solid" loading={busy} onClick={createCredential}>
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
                            title: '名称',
                            dataIndex: 'label',
                            render: (v, r) => (
                                <Space spacing={6}>
                                    <Text strong>{v}</Text>
                                    {r.role_tag ? <Tag size="small" color="blue">{r.role_tag}</Tag> : null}
                                </Space>
                            )
                        },
                        { title: '类型', dataIndex: 'auth_kind', width: 95 },
                        { title: '掩码', dataIndex: 'secret_hint', width: 100 },
                        { title: '目标范围', dataIndex: 'target_scope', render: v => v || '-' },
                        {
                            title: '用途限制',
                            dataIndex: 'allowed_purposes',
                            render: v => (Array.isArray(v) && v.length > 0 ? v.join(', ') : '不限')
                        },
                        {
                            title: '状态',
                            dataIndex: 'status',
                            width: 90,
                            render: v => <Tag size="small" color={STATUS_COLORS[v] || 'grey'}>{v}</Tag>
                        },
                        {
                            title: '过期时间',
                            dataIndex: 'expires_at',
                            width: 150,
                            render: v => (v ? new Date(v).toLocaleDateString() : '长期')
                        },
                        {
                            title: '操作',
                            width: 130,
                            render: (_, r) => canWrite ? (
                                <Space spacing={6}>
                                    {r.status !== 'revoked' && (
                                        <Button size="small" type="warning" onClick={() => revokeCredential(r)}>撤销</Button>
                                    )}
                                    <Button size="small" type="danger" onClick={() => deleteCredential(r)}>删除</Button>
                                </Space>
                            ) : null
                        }
                    ]}
                />
            </div>
        </>
    );
}
