import { useRef, useState } from 'react';
import { Button, Form, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconPlus } from '@douyinfe/semi-icons';
import { Link } from 'react-router-dom';
import { useResource } from '../../components/hooks';
import { DataTable, Drawer, ErrorBanner, SectionCard, toastSuccess } from '../../components/ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';

const { Text } = Typography;
const PAGE_SIZE = 20;
const kindText = (t, value) => {
    switch (value) {
        case 'cloud_access_key': return t('deepAssessments.surface.kinds.cloud_access_key', null, 'AK/SK');
        case 'credential': return t('deepAssessments.surface.kinds.credential', null, "Account credentials");
        case 'api_token': return t('deepAssessments.surface.kinds.api_token', null, 'API Key / Token');
        case 'other': return t('deepAssessments.surface.kinds.other', null, "Other");
        default: return value;
    }
};
const kindOptions = t => ['cloud_access_key', 'credential', 'api_token', 'other'].map(value => ({
    value, label: kindText(t, value)
}));

function SurfaceItemEditor({ endpoint, item, onClose, onSaved }) {
    const t = useT();
    const form = useRef(null);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState(null);
    const title = item.id
        ? t('deepAssessments.surface.edit', null, "Edit clue")
        : t('deepAssessments.surface.add', null, "Add clue");
    const options = kindOptions(t);

    const submit = async ({ kind, summary = '', location = '', fact_id = '' }) => {
        setSaving(true);
        setError(null);
        const body = { kind, summary: summary.trim(), location: location.trim(), fact_id: fact_id.trim() };
        try {
            if (item.id) {
                await api.put(`${endpoint}/${encodeURIComponent(item.id)}`, { ...body, revision: item.revision });
            } else {
                await api.post(endpoint, body);
            }
            toastSuccess(t('deepAssessments.surface.saved', null, "Attack surface clue saved"));
            onSaved();
        } catch (error) {
            setError(error);
        } finally {
            setSaving(false);
        }
    };

    return (
        <Drawer
            visible
            title={title}
            aria-label={title}
            onCancel={onClose}
            width={520}
            closable={!saving}
            closeOnEsc={!saving}
            maskClosable={!saving}
            footer={(
                <div className="assessment-form-actions">
                    <Button onClick={onClose} disabled={saving}>{t('common.cancel', null, "Cancel")}</Button>
                    <Button theme="solid" onClick={() => form.current?.submitForm()} loading={saving} disabled={saving}>
                        {t('common.save', null, "Save")}
                    </Button>
                </div>
            )}
        >
            <Text type="tertiary">{t('deepAssessments.surface.redactionHint', null, "Enter redacted information. Keep original keys, passwords, and tokens at the evidence source.")}</Text>
            <Form
                getFormApi={instance => { form.current = instance; }}
                initValues={item}
                labelPosition="top"
                onSubmit={submit}
                disabled={saving}
            >
                <Form.RadioGroup
                    field="kind"
                    label={t('deepAssessments.surface.kind', null, "Type")}
                    options={options}
                    direction="vertical"
                    rules={[{ required: true, message: t('deepAssessments.surface.kindRequired', null, "Select a clue type") }]}
                />
                <Form.Input
                    field="summary"
                    label={t('deepAssessments.surface.summary', null, "Redacted summary")}
                    maxLength={120}
                    rules={[{ required: true, whitespace: true, message: t('deepAssessments.surface.summaryRequired', null, "Enter a redacted summary") }]}
                />
                <Form.Input field="location" label={t('deepAssessments.surface.location', null, "Location")} maxLength={240} />
                <Form.Input
                    field="fact_id"
                    label={t('deepAssessments.surface.factId', null, "Fact ID (optional)")}
                    placeholder={t('deepAssessments.surface.factHint', null, "Copy the ID from the fact details in this assessment")}
                    maxLength={128}
                />
                <ErrorBanner error={error} />
            </Form>
        </Drawer>
    );
}

export default function SurfaceItems({ id, canWrite, reloadToken }) {
    const t = useT();
    const [offset, setOffset] = useState(0);
    const [edit, setEdit] = useState(null);
    const endpoint = `/deep-assessments/${id}/surface-items`;
    const resource = useResource(() => api.get(endpoint, { offset }), [endpoint, offset, reloadToken]);
    const items = resource.data?.items || [];

    const columns = [
        {
            title: t('deepAssessments.surface.kind', null, "Type"), dataIndex: 'kind', width: 135,
            render: value => <Tag size="small">{kindText(t, value)}</Tag>
        },
        { title: t('deepAssessments.surface.summary', null, "Redacted summary"), dataIndex: 'summary' },
        { title: t('deepAssessments.surface.location', null, "Location"), dataIndex: 'location', render: value => value || '—' },
        {
            title: t('deepAssessments.surface.evidence', null, "Evidence"), dataIndex: 'fact_id', width: 145,
            render: value => value ? (
                <Link to={`?${new URLSearchParams({ id, tab: 'evidence-path', fact_id: value })}`}>
                    {t('deepAssessments.surface.viewEvidence', null, "View evidence path")}
                </Link>
            ) : '—'
        },
        ...(canWrite ? [{
            title: t('deepAssessments.actions', null, "Actions"), key: 'actions', width: 95,
            render: (_, item) => (
                <Button size="small" theme="borderless" onClick={() => setEdit(item)}>
                    {t('deepAssessments.surface.edit', null, "Edit clue")}
                </Button>
            )
        }] : [])
    ];

    return (
        <SectionCard
            title={t('deepAssessments.surface.title', null, "Attack surface clues")}
            extra={canWrite && (
                <Button icon={<IconPlus />} size="small" onClick={() => setEdit({ kind: 'cloud_access_key' })}>
                    {t('deepAssessments.surface.add', null, "Add clue")}
                </Button>
            )}
        >
            <ErrorBanner error={resource.error} onRetry={resource.reload} />
            <DataTable
                columns={columns}
                dataSource={items}
                rowKey="id"
                loading={resource.loading}
                pagination={false}
                emptyText={t('deepAssessments.surface.empty', null, "No attack surface clues yet.")}
            />
            {(offset > 0 || resource.data?.has_more) && (
                <div className="assessment-pager">
                    <Space>
                        <Button size="small" disabled={offset === 0} onClick={() => setOffset(value => value - PAGE_SIZE)}>
                            {t('deepAssessments.previous', null, "Previous")}
                        </Button>
                        <Button size="small" disabled={!resource.data?.has_more} onClick={() => setOffset(value => value + PAGE_SIZE)}>
                            {t('deepAssessments.next', null, "Next")}
                        </Button>
                    </Space>
                </div>
            )}
            {edit && canWrite && (
                <SurfaceItemEditor
                    endpoint={endpoint}
                    item={edit}
                    onClose={() => setEdit(null)}
                    onSaved={() => {
                        setEdit(null);
                        if (offset === 0) resource.reload();
                        else setOffset(0);
                    }}
                />
            )}
        </SectionCard>
    );
}
