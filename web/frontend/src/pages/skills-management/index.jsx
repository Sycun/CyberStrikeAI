import { useEffect, useState } from 'react';
import { Button, Form, Input, List, Space, Tag, TextArea, Typography } from '@douyinfe/semi-ui';
import { IconDelete, IconPlus, IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useDebounced, useResource } from '../../components/hooks';
import { DataTable, ErrorBanner, KeyValueList, MarkdownView, PageHeader, SectionCard, confirmAction, toastError, toastSuccess, Drawer } from '../../components/ui';
import { formatBytes, formatDateTime } from '../../lib/format';

const { Text } = Typography;

export default function SkillsManagementPage() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canWrite = hasPermission('skills:write');
    const canDelete = hasPermission('skills:delete');
    const [search, setSearch] = useState('');
    const debounced = useDebounced(search, 300);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [detail, setDetail] = useState(null);
    const [editor, setEditor] = useState(null);
    const [saving, setSaving] = useState(false);

    const skills = useResource(
        () => api.get('/skills', { search: debounced || undefined, limit: pageSize, offset: (page - 1) * pageSize }),
        [debounced, page, pageSize]
    );
    const rows = Array.isArray(skills.data?.skills) ? skills.data.skills : [];
    const total = Number(skills.data?.total || 0);

    const save = async () => {
        const values = await editor.form.validate();
        setSaving(true);
        try {
            await api.post('/skills', {
                name: values.name.trim(),
                description: values.description.trim(),
                content: values.content
            });
            toastSuccess(t('skills.created'));
            setEditor(null);
            skills.reload();
        } catch (error) {
            toastError(error, t('skills.createFailed'));
        } finally {
            setSaving(false);
        }
    };

    const remove = row => confirmAction({
        title: t('skills.confirmDelete', { name: row.name }),
        content: t('skills.deleteContent'),
        onOk: async () => {
            await api.del(`/skills/${encodeURIComponent(row.id || row.name)}`);
            toastSuccess(t('agents.deleted'));
            skills.reload();
        }
    });

    const columns = [
        {
            title: t('skills.skill'), dataIndex: 'name', render: (value, record) => (
                <Space vertical spacing={0} align="start">
                    <Text strong>{value || record.id}</Text>
                    <Text type="tertiary" ellipsis={{ showTooltip: true }} style={{ maxWidth: 420 }}>{record.description}</Text>
                </Space>
            )
        },
        { title: t('skills.version'), dataIndex: 'version', width: 100, render: value => value || '—' },
        { title: t('skills.files'), dataIndex: 'file_count', width: 80, render: value => String(value ?? '—') },
        { title: t('skills.size'), dataIndex: 'file_size', width: 100, render: value => formatBytes(value) },
        { title: t('skills.updatedAt'), dataIndex: 'mod_time', width: 170, render: value => (value ? formatDateTime(value) : '—') },
        {
            title: t('agents.actions'), width: 140, render: (_, record) => (
                <Space>
                    <Button size="small" theme="borderless" onClick={() => setDetail(record)}>{t('agents.details')}</Button>
                    {canDelete && <Button size="small" theme="borderless" type="danger" icon={<IconDelete />} onClick={() => remove(record)} />}
                </Space>
            )
        }
    ];

    return (
        <div>
            <PageHeader
                title={t('skills.managementTitle')}
                description={t('skills.pageDescription')}
                extra={(
                    <Space>
                        <Button icon={<IconRefresh />} onClick={() => skills.reload()} loading={skills.loading}>{t('common.refresh')}</Button>
                        {canWrite && <Button theme="solid" type="primary" icon={<IconPlus />} onClick={() => setEditor({ form: {} })}>{t('skills.create')}</Button>}
                    </Space>
                )}
            />
            <SectionCard title={t('skills.count', { count: total })}>
                <ErrorBanner error={skills.error} onRetry={() => skills.reload()} />
                <DataTable
                    columns={columns}
                    dataSource={rows}
                    rowKey={record => record.id || record.name}
                    loading={skills.loading}
                    pagination={{
                        currentPage: page,
                        pageSize,
                        total,
                        onPageChange: setPage,
                        onPageSizeChange: size => { setPageSize(size); setPage(1); }
                    }}
                    toolbar={<Input prefix={<IconSearch />} value={search} onChange={value => { setSearch(value); setPage(1); }} placeholder={t('skills.searchPlaceholder')} style={{ width: 280 }} />}
                />
            </SectionCard>

            <Drawer title={t('skills.create')} visible={Boolean(editor)} key="new-skill" onCancel={() => setEditor(null)} onOk={save} confirmLoading={saving} width={720}>
                <Form getFormApi={form => setEditor(current => (current ? { ...current, form } : current))}>
                    <Form.Input field="name" label={t('skills.dirNameLabel')} placeholder={t('skills.dirNamePlaceholder')} rules={[{ required: true, message: t('skills.dirNameRequired') }, { pattern: /^[a-z0-9-]+$/, message: t('skills.dirNamePattern') }]} />
                    <Form.Input field="description" label={t('agents.description')} rules={[{ required: true, message: t('skills.descriptionRequired') }]} />
                    <Form.TextArea field="content" label={t('skills.contentLabel')} rules={[{ required: true, message: t('skills.contentRequired') }]} autosize={{ minRows: 10, maxRows: 24 }} />
                </Form>
            </Drawer>

            <SkillDetail skill={detail} onClose={() => setDetail(null)} canWrite={canWrite} />
        </div>
    );
}

function SkillDetail({ skill, onClose, canWrite }) {
    const t = useT();
    const [files, setFiles] = useState([]);
    const [activeFile, setActiveFile] = useState('');
    const [content, setContent] = useState('');
    const [loading, setLoading] = useState(false);
    const [saving, setSaving] = useState(false);

    useEffect(() => {
        if (!skill) return;
        setFiles([]);
        setActiveFile('');
        setContent('');
        api.get(`/skills/${encodeURIComponent(skill.id || skill.name)}/files`)
            .then(payload => setFiles(Array.isArray(payload?.files) ? payload.files : []))
            .catch(() => setFiles([]));
    }, [skill]);

    const openFile = async path => {
        setLoading(true);
        try {
            const payload = await api.get(`/skills/${encodeURIComponent(skill.id || skill.name)}/file`, { path });
            setActiveFile(path);
            setContent(payload?.content || '');
        } catch (error) {
            toastError(error, t('skills.readFileFailed'));
        } finally {
            setLoading(false);
        }
    };

    const saveFile = async () => {
        setSaving(true);
        try {
            await api.put(`/skills/${encodeURIComponent(skill.id || skill.name)}/file`, { path: activeFile, content });
            toastSuccess(t('skills.fileSaved'));
        } catch (error) {
            toastError(error, t('skills.saveFileFailed'));
        } finally {
            setSaving(false);
        }
    };

    const fileList = files.map(item => (typeof item === 'string' ? item : item.path || item.name));

    return (
        <Drawer title={skill?.name || t('skills.detailTitle')} visible={Boolean(skill)} onCancel={onClose} width={860}>
            {skill && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                    <KeyValueList items={[
                        { label: t('skills.dirNameLabel'), value: skill.id || skill.dir_name },
                        { label: t('skills.version'), value: skill.version || '—' },
                        { label: t('skills.path'), value: skill.path },
                        { label: t('skills.fileCount'), value: skill.file_count },
                        { label: t('skills.triggers'), value: Array.isArray(skill.triggers) ? skill.triggers.join(', ') : '—' },
                        { label: t('skills.tags'), value: Array.isArray(skill.tags) ? skill.tags.join(', ') : '—' }
                    ]} />
                    <Text type="tertiary">{skill.description}</Text>
                    <div style={{ display: 'grid', gridTemplateColumns: '220px minmax(0, 1fr)', gap: 12 }}>
                        <div style={{ border: '1px solid var(--semi-color-border)', borderRadius: 8, maxHeight: 420, overflow: 'auto' }}>
                            <List
                                dataSource={fileList}
                                renderItem={item => (
                                    <List.Item
                                        main={<Text size="small" ellipsis={{ showTooltip: true }}>{item}</Text>}
                                        onClick={() => openFile(item)}
                                        style={{ cursor: 'pointer', background: item === activeFile ? 'var(--semi-color-primary-light-default)' : undefined }}
                                    />
                                )}
                                emptyContent={t('skills.noFiles')}
                            />
                        </div>
                        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                            <Space>
                                <Text strong>{activeFile || t('skills.selectFileHint')}</Text>
                                {canWrite && activeFile && <Button size="small" loading={saving} onClick={saveFile}>{t('common.save')}</Button>}
                            </Space>
                            {activeFile
                                ? <TextArea value={content} onChange={setContent} autosize={{ minRows: 20, maxRows: 30 }} disabled={!canWrite} />
                                : <MarkdownView content={skill.description || '—'} />}
                            {loading && <Text type="tertiary">{t('skills.reading')}</Text>}
                        </div>
                    </div>
                </div>
            )}
        </Drawer>
    );
}
