/** Task-specific encrypted test credential vault (AES-256-GCM encryption at rest; plaintext is never echoed by the frontend, supporting multi-account authorization comparison). */
import { useRef, useState } from 'react';
import { Button, Form, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconPlus } from '@douyinfe/semi-icons';
import { useResource } from '../../components/hooks';
import { confirmAction, DataTable, Drawer, ErrorBanner, SectionCard, toastError, toastSuccess } from '../../components/ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';

const { Text } = Typography;

const AUTH_KIND_LABELS = {
    password: t => t('deepAssessments.credentials.authPassword', null, "Username & password"),
    bearer: () => 'Bearer Token',
    cookie: () => 'Session Cookie',
    api_key: () => 'API Key',
    header: t => t('deepAssessments.credentials.authHeader', null, "Custom header"),
    other: t => t('deepAssessments.credentials.authOther', null, "Other credentials")
};
const authKindText = (t, value) => (AUTH_KIND_LABELS[value] ? AUTH_KIND_LABELS[value](t) : value);

function CredentialEditor({ endpoint, item, onClose, onSaved }) {
    const t = useT();
    const formRef = useRef(null);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState(null);
    const isEdit = Boolean(item?.id);

    const submit = async values => {
        setSaving(true);
        setError(null);
        try {
            const payload = {
                label: String(values.label || '').trim(),
                role_tag: String(values.role_tag || '').trim(),
                auth_kind: values.auth_kind || 'password',
                username: String(values.username || '').trim(),
                target_scope: String(values.target_scope || '').trim(),
                secret: String(values.secret || ''),
                notes: String(values.notes || '').trim()
            };
            if (isEdit) {
                await api.put(`${endpoint}/${encodeURIComponent(item.id)}`, { ...payload, revision: item.revision });
            } else {
                await api.post(endpoint, payload);
            }
            toastSuccess(t('deepAssessments.credentials.saved', null, "Test credentials saved encrypted"));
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
                ? t('deepAssessments.credentials.editTitle', null, "Edit test credentials")
                : t('deepAssessments.credentials.addTitle', null, "Add test credentials")}
            aria-label={isEdit
                ? t('deepAssessments.credentials.editTitle', null, "Edit test credentials")
                : t('deepAssessments.credentials.addTitle', null, "Add test credentials")}
            onCancel={onClose}
            width={520}
            closable={!saving}
            closeOnEsc={!saving}
            maskClosable={!saving}
            footer={(
                <div className="assessment-form-actions">
                    <Button onClick={onClose} disabled={saving}>{t('common.cancel', null, "Cancel")}</Button>
                    <Button theme="solid" type="primary" onClick={() => formRef.current?.submitForm()} loading={saving}>
                        {t('deepAssessments.credentials.saveEncrypted', null, "Save encrypted")}
                    </Button>
                </div>
            )}
        >
            <Text type="tertiary">
                {t('deepAssessments.credentials.description', null, "Passwords/tokens are encrypted at rest with AES-256-GCM bound to the current assessment ID, and plaintext is never echoed in lists; active Workers can use the assessment_credentials tool per role for horizontal/vertical privilege comparison, and receipts are automatically redacted when stored.")}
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
                        label={t('deepAssessments.credentials.name', null, "Credential name")}
                        placeholder={t('deepAssessments.credentials.namePlaceholder', null, "Example: regular buyer account A")}
                        maxLength={120}
                        rules={[{ required: true, message: t('deepAssessments.credentials.nameRequired', null, "Enter a credential name") }]}
                    />
                    <Form.Input
                        field="role_tag"
                        label={t('deepAssessments.credentials.roleTag', null, "Role tag (recommended)")}
                        placeholder={t('deepAssessments.credentials.roleTagPlaceholder', null, "Example: admin / user_a / user_b")}
                        maxLength={80}
                    />
                    <Form.Select
                        field="auth_kind"
                        label={t('deepAssessments.credentials.authKind', null, "Authentication method")}
                        optionList={Object.entries(AUTH_KIND_LABELS).map(([value, label]) => ({ value, label: label(t) }))}
                        style={{ width: '100%' }}
                    />
                    <Form.Input
                        field="username"
                        label={t('deepAssessments.credentials.username', null, "Username / header name (optional)")}
                        placeholder={t('deepAssessments.credentials.usernamePlaceholder', null, "Example: alice@corp.test or X-Api-Key")}
                        maxLength={200}
                    />
                </div>
                <Form.Input
                    field="target_scope"
                    label={t('deepAssessments.credentials.targetScope', null, "Target scope or login endpoint (optional)")}
                    placeholder={t('deepAssessments.credentials.targetScopePlaceholder', null, "Example: https://app.example.com/api/login")}
                    maxLength={240}
                />
                <Form.Input
                    field="secret"
                    mode="password"
                    label={isEdit
                        ? t('deepAssessments.credentials.secretEditLabel', { hint: item.secret_hint || '' }, "Password / Token (leave blank to keep existing secret {{hint}})")
                        : t('deepAssessments.credentials.secretNewLabel', null, "Password / raw Token")}
                    placeholder={isEdit
                        ? t('deepAssessments.credentials.secretKeepPlaceholder', null, "Leave blank to keep the existing secret")
                        : t('deepAssessments.credentials.secretNewPlaceholder', null, "Enter the password, Bearer Token, or Cookie value")}
                    rules={isEdit ? [] : [{ required: true, message: t('deepAssessments.credentials.secretRequired', null, "Enter the password or token content") }]}
                />
                <Form.TextArea field="notes" label={t('deepAssessments.credentials.notes', null, "Test notes (optional)")} rows={2} maxLength={1000} />
                <ErrorBanner error={error} />
            </Form>
        </Drawer>
    );
}

export default function TaskCredentialsCard({ id, canWrite, reloadToken }) {
    const t = useT();
    const endpoint = `/deep-assessments/${id}/credentials`;
    const resource = useResource(() => api.get(endpoint), [endpoint, reloadToken]);
    const items = resource.data?.credentials || [];
    const [editing, setEditing] = useState(null);

    const removeCred = record => {
        confirmAction({
            title: t('deepAssessments.credentials.deleteTitle', null, "Delete test credential"),
            content: t('deepAssessments.credentials.deleteContent', { label: record.label }, "Delete test credential \"{{label}}\"?"),
            okText: t('deepAssessments.credentials.delete', null, "Delete"),
            onOk: async () => {
                try {
                    await api.del(`${endpoint}/${encodeURIComponent(record.id)}`);
                    toastSuccess(t('deepAssessments.credentials.deleted', null, "Test credential deleted"));
                    resource.reload();
                } catch (err) {
                    toastError(err, t('deepAssessments.credentials.deleteFailed', null, "Delete failed"));
                }
            }
        });
    };

    const columns = [
        { title: t('deepAssessments.credentials.colLabel', null, "Credential name"), dataIndex: 'label', render: (v, r) => <Text strong>{v || r.id}</Text> },
        {
            title: t('deepAssessments.credentials.colRoleTag', null, "Role tag"),
            dataIndex: 'role_tag',
            width: 120,
            render: v => v ? <Tag size="small" color="cyan">{v}</Tag> : '—'
        },
        {
            title: t('deepAssessments.credentials.colAuthKind', null, "Auth type"),
            dataIndex: 'auth_kind',
            width: 130,
            render: v => <Tag size="small">{authKindText(t, v) || v}</Tag>
        },
        { title: t('deepAssessments.credentials.colUsername', null, "Account / identifier"), dataIndex: 'username', render: v => v || '—' },
        { title: t('deepAssessments.credentials.colSecretHint', null, "Secret mask"), dataIndex: 'secret_hint', width: 120, render: v => <Text code>{v || '••••'}</Text> },
        { title: t('deepAssessments.credentials.colScope', null, "Scope"), dataIndex: 'target_scope', render: v => v || '—' },
        ...(canWrite ? [{
            title: t('common.actions', null, "Actions"),
            width: 140,
            render: (_, record) => (
                <Space>
                    <Button size="small" theme="borderless" onClick={() => setEditing(record)}>{t('deepAssessments.credentials.edit', null, "Edit")}</Button>
                    <Button size="small" type="danger" theme="borderless" icon={<IconDelete />} onClick={() => removeCred(record)} />
                </Space>
            )
        }] : [])
    ];

    return (
        <SectionCard
            title={t('deepAssessments.credentials.sectionTitle', null, "Task-specific test credential vault (encrypted at rest)")}
            description={t('deepAssessments.credentials.sectionDescription', null, "Configure multi-role test accounts (e.g. admin / user_a / user_b) so Workers can run authorization and privilege comparison on demand; secrets are stored encrypted and receipts are automatically redacted.")}
            extra={canWrite ? (
                <Button icon={<IconPlus />} size="small" onClick={() => setEditing({ auth_kind: 'password' })}>
                    {t('deepAssessments.credentials.add', null, "Add credential")}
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
                emptyText={t('deepAssessments.credentials.empty', null, "No test account credentials configured yet.")}
            />
            {editing && canWrite ? (
                <CredentialEditor
                    endpoint={endpoint}
                    item={editing}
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
