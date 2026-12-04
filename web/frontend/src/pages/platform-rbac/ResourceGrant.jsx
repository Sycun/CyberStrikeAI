import { useId, useState } from 'react';
import { Button, Form, Input, Select, Space, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useDebounced, useResource } from '../../components/hooks';
import { Drawer, ErrorBanner, toastSuccess } from '../../components/ui';
import { useT } from '../../lib/i18n';

const types = [
    ['project', 'rbac.resTypeProject'], ['conversation', 'rbac.resTypeConversation'], ['asset', 'rbac.resTypeAsset'],
    ['vulnerability', 'rbac.resTypeVulnerability'], ['deep_assessment', 'rbac.resTypeDeepAssessment'], ['batch_task', 'rbac.resTypeBatchTask'],
];

export default function ResourceGrant({ users, onCancel, onSaved }) {
    const t = useT();
    const typeLabels = types.map(([value, key]) => [value, t(key)]);
    const formId = useId();
    const [type, setType] = useState(types[0][0]);
    const [query, setQuery] = useState('');
    const [offset, setOffset] = useState(0);
    const [picked, setPicked] = useState([]);
    const [error, setError] = useState(null);
    const [saving, setSaving] = useState(false);
    const q = useDebounced(query, 250);
    const result = useResource(async () => ({
        type, q, offset, payload: await api.get('/rbac/resources', { type, q, limit: 20, offset })
    }), [type, q, offset]);
    const match = result.data?.type === type && result.data.q === q && result.data.offset === offset;
    const data = match ? result.data.payload : null;
    const resources = Array.isArray(data?.resources) ? data.resources : [];
    const optionMap = new Map([...picked, ...resources.map(item => [item.id, item.label || item.id])]);

    const submit = async values => {
        if (saving) return;
        setError(null);
        const manual = String(values.ids || '').split(/[\s,，;；]+/).filter(Boolean);
        const ids = [...new Set([...picked.map(([id]) => id), ...manual])];
        if (!ids.length || ids.length > 100) {
            setError(new Error(t('rbac.grantIdRange')));
            return;
        }
        setSaving(true);
        try {
            await api.post('/rbac/resource-assignments', {
                user_id: values.user_id, resource_type: type, resource_ids: ids
            });
            toastSuccess(t('rbac.grantSaved'));
            onSaved();
        } catch (err) {
            setError(err);
        } finally {
            setSaving(false);
        }
    };

    return (
        <Drawer
            visible
            title={t('rbac.addAssignment')}
            width={560}
            closable={!saving}
            maskClosable={!saving}
            closeOnEsc={!saving}
            onCancel={onCancel}
            formId={formId}
            okText={t('rbac.saveGrant')}
            confirmLoading={saving}
            cancelButtonProps={{ disabled: saving }}
        >
            <Form id={formId} onSubmit={submit} initValues={{ resource_type: type }}>
                <Form.Select field="user_id" label={t('rbac.userCol')} filter
                    optionList={users.map(user => ({ value: user.id, label: user.display_name || user.username }))}
                    rules={[{ required: true, message: t('rbac.selectUserRequired') }]} />
                <Form.Select field="resource_type" label={t('rbac.resourceType')}
                    optionList={typeLabels.map(([value, label]) => ({ value, label }))}
                    onChange={value => { setType(value); setPicked([]); setQuery(''); setOffset(0); }} />
                <Form.Slot label={t('rbac.searchById')}>
                    <Input aria-label={t('rbac.searchById')} value={query} onChange={value => { setQuery(value); setOffset(0); }} />
                </Form.Slot>
                <Form.Slot label={t('rbac.selectResources')}>
                    <Space wrap>
                        <Button size="small" disabled={offset === 0 || result.loading} onClick={() => setOffset(value => Math.max(0, value - 20))}>{t('common.previous')}</Button>
                        <Typography.Text type="tertiary">{offset + resources.length} / {data?.total ?? '—'}</Typography.Text>
                        <Button size="small" disabled={!data?.has_more || result.loading} onClick={() => setOffset(value => value + 20)}>{t('common.next')}</Button>
                    </Space>
                    <Select multiple style={{ width: '100%', marginTop: 8 }} loading={result.loading}
                        value={picked.map(([id]) => id)}
                        aria-label={t('rbac.selectResources')}
                        optionList={[...optionMap].map(([value, label]) => ({ value, label }))}
                        onChange={values => setPicked((values || []).map(id => [id, optionMap.get(id) || id]))} />
                </Form.Slot>
                <Form.TextArea field="ids" label={t('rbac.manualIds')} placeholder={t('rbac.manualIdsPlaceholder')} rows={2} />
                <ErrorBanner error={error || result.error} />
            </Form>
        </Drawer>
    );
}
