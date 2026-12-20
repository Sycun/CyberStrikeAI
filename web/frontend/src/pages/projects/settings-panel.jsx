/** Project settings: metadata, scope JSON, archive/restore, and delete. */
import { useEffect, useId, useState } from 'react';
import { Button, Divider, Input, Radio, RadioGroup, Select, Space, Switch, TextArea, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { SectionCard, confirmAction, toastError, toastSuccess } from '../../components/ui';
import { projectStatusOptions, errText } from './helpers';
import ProjectCredentialsSection from './credentials-section';

const { Text } = Typography;

function scopeExample(t) {
    return {
        targets: ['https://example.com'],
        exclude: ['*.cdn.example.com'],
        notes: t('projects.scopeNoteAuthorizedWebOnly', null, "Authorized for Web application layer testing only")
    };
}

function readScopeObject(raw) {
    try {
        const scope = raw.trim() ? JSON.parse(raw) : {};
        return scope && typeof scope === 'object' && !Array.isArray(scope) ? scope : null;
    } catch {
        return null;
    }
}

export default function SettingsPanel({ project, canWrite, canDelete, onChanged, onDelete }) {
    const t = useT();
    const labelId = useId();
    const [form, setForm] = useState({ name: '', description: '', scope_json: '', lessons_mode: 'off', status: 'active', pinned: false });
    const [saving, setSaving] = useState(false);

    useEffect(() => {
        if (!project) return;
        setForm({
            name: project.name || '',
            description: project.description || '',
            scope_json: project.scope_json || '',
            lessons_mode: project.lessons_mode || 'off',
            status: project.status || 'active',
            pinned: Boolean(project.pinned)
        });
    }, [project]);

    const update = patch => setForm(prev => ({ ...prev, ...patch }));
    const scope = readScopeObject(form.scope_json);
    const constraints = scope?.constraints ?? [];
    const editableConstraints = Array.isArray(constraints) &&
        constraints.every(rule => rule && typeof rule === 'object' && !Array.isArray(rule));
    const updateScope = patch => setForm(prev => {
        const current = readScopeObject(prev.scope_json);
        return current ? { ...prev, scope_json: JSON.stringify({ ...current, ...patch }, null, 2) } : prev;
    });
    const updateConstraint = (index, patch) => updateScope({
        constraints: constraints.map((rule, i) => i === index ? { ...rule, ...patch } : rule)
    });
    const noiseProfiles = [
        { value: 'off', label: t('projects.noiseOff', null, "Off") },
        { value: 'quiet', label: t('projects.noiseQuiet', null, "Quiet") },
        { value: 'balanced', label: t('projects.noiseBalanced', null, "Balanced") },
        { value: 'aggressive', label: t('projects.noiseAggressive', null, "Maintenance window") }
    ];
    const constraintKinds = [
        { value: 'allow', label: t('projects.constraintAllow', null, "Allow") },
        { value: 'deny', label: t('projects.constraintDeny', null, "Deny") }
    ];

    const formatScope = () => {
        const raw = form.scope_json.trim();
        if (!raw) return;
        try {
            update({ scope_json: JSON.stringify(JSON.parse(raw), null, 2) });
        } catch (error) {
            toastError(t('projects.invalidJson', null, "Invalid JSON format") + ': ' + errText(error, ''));
        }
    };

    const insertExample = () => update({ scope_json: JSON.stringify(scopeExample(t), null, 2) });

    const save = async () => {
        const name = form.name.trim();
        if (!name) {
            toastError(t('projects.enterProjectName', null, "Please enter project name"));
            return;
        }
        const scopeRaw = form.scope_json.trim();
        if (scopeRaw) {
            try {
                JSON.parse(scopeRaw);
            } catch (error) {
                toastError(t('projects.invalidScopeJson', null, "Invalid scope JSON, please fix it first or click Format"));
                return;
            }
        }
        setSaving(true);
        try {
            await api.put(`/projects/${project.id}`, {
                name,
                description: form.description,
                scope_json: scopeRaw,
                ...(form.lessons_mode !== (project.lessons_mode || 'off') ? { lessons_mode: form.lessons_mode } : {}),
                ...(form.status !== (project.status || 'active') ? { status: form.status } : {}),
                pinned: Boolean(form.pinned)
            });
            toastSuccess(t('projects.saved', null, "Saved"));
            onChanged?.();
        } catch (error) {
            toastError(errText(error, t('projects.saveFailed', null, "Save failed")));
        } finally {
            setSaving(false);
        }
    };

    const archived = (project?.status || 'active') === 'archived';

    const toggleArchive = () => {
        confirmAction({
            title: archived ? t('projects.restoreProjectActive', null, "Restore to active") : t('projects.archiveProject', null, "Archive"),
            content: archived
                ? t('projects.confirmRestoreProjectActive', null, "Project memory and vulnerabilities archived with the project will become active. Individually archived vulnerabilities will stay in the archive.")
                : t('projects.confirmArchiveProject', null, "Project memory and linked vulnerabilities will be archived with this project. You can review them from the archived project. Continue?"),
            okText: t('common.confirm', null, "Confirm"),
            danger: !archived,
            onOk: async () => {
                try {
                    await api.put(`/projects/${project.id}`, { status: archived ? 'active' : 'archived' });
                    toastSuccess(t('projects.saved', null, "Saved"));
                    onChanged?.();
                } catch (error) {
                    toastError(errText(error, t('projects.operationFailed', null, "Operation failed")));
                }
            }
        });
    };

    if (!project) {
        return (
            <SectionCard title={t('projects.tabSettings', null, "Settings")}>
                <Text type="tertiary">{t('projects.selectOrCreateTitle', null, "Select or create a project")}</Text>
            </SectionCard>
        );
    }

    return (
        <SectionCard
            title={t('projects.settingsIntroTitle', null, "Project settings")}
            description={t('projects.settingsIntroHint', null, "Configure project metadata and Agent authorization boundary; takes effect immediately for bound conversations after saving.")}
            extra={(
                <Button type="primary" loading={saving} disabled={!canWrite} onClick={save}>
                    {t('projects.saveSettings', null, "Save changes")}
                </Button>
            )}
        >
            <div className="project-form-grid">
                <div className="project-form-field">
                    <Text strong size="small">{t('projects.projectName', null, "Project name")}</Text>
                    <Input value={form.name} disabled={!canWrite} onChange={value => update({ name: value })} />
                    <Text type="tertiary" size="small">{t('projects.saveChangesHint', null, "Click save to sync changes to server")}</Text>
                </div>
                <div className="project-form-field">
                    <Text strong size="small">{t('projects.status', null, "Status")}</Text>
                    <Select
                        value={form.status}
                        disabled={!canWrite}
                        optionList={projectStatusOptions(t)}
                        onChange={value => update({ status: value })}
                        style={{ width: '100%' }}
                    />
                    <div className="project-switch-row">
                        <Switch checked={form.pinned} disabled={!canWrite} onChange={checked => update({ pinned: checked })} />
                        <Text size="small">{t('projects.pinProject', null, "Pin project (show first in list)")}</Text>
                    </div>
                </div>
            </div>

            <div className="project-form-field">
                <Text strong size="small">{t('projects.projectDescription', null, "Project description")}</Text>
                <TextArea
                    value={form.description}
                    rows={3}
                    maxCount={4000}
                    disabled={!canWrite}
                    placeholder={t('projects.editDescriptionPlaceholder', null, "Client/task notes, contacts, collaboration…")}
                    onChange={value => update({ description: value })}
                />
            </div>

            <div className="project-form-field">
                <Space>
                    <Text strong size="small">{t('projects.scopeJsonLabel', null, "Scope JSON")}</Text>
                    <Button size="small" theme="borderless" disabled={!canWrite} onClick={formatScope}>
                        {t('projects.formatJson', null, "Format")}
                    </Button>
                    <Button size="small" theme="borderless" disabled={!canWrite} onClick={insertExample}>
                        {t('projects.example', null, "Example")}
                    </Button>
                </Space>
                <TextArea
                    value={form.scope_json}
                    rows={8}
                    disabled={!canWrite}
                    placeholder={'{\n  "targets": ["https://example.com"]\n}'}
                    onChange={value => update({ scope_json: value })}
                />
                <Text type="tertiary" size="small">
                    {t('projects.scopeStructuredHint', null, "Targets, exclusions and constraints share this JSON. Added targets need explicit authorization.")}
                </Text>
                {!scope || !editableConstraints ? (
                    <Text type="warning" size="small">
                        {t('projects.scopeStructuredInvalid', null, "Fix the scope object and constraints list in the JSON editor.")}
                    </Text>
                ) : (
                    <>
                        <div className="project-form-field">
                            <Text strong size="small">{t('projects.scopeConstraints', null, "Operation constraints")}</Text>
                            {constraints.map((rule, index) => (
                                <Space key={index} wrap>
                                    <Text size="small"><span id={`${labelId}-constraint-${index}`}>{t('projects.constraintKind', null, "Constraint type")}</span></Text>
                                    <RadioGroup
                                        type="button"
                                        aria-labelledby={`${labelId}-constraint-${index}`}
                                        disabled={!canWrite}
                                        value={rule.kind}
                                        onChange={event => updateConstraint(index, { kind: event.target.value })}
                                    >
                                        {constraintKinds.map(({ value, label }) => <Radio key={value} value={value}>{label}</Radio>)}
                                    </RadioGroup>
                                    <Input
                                        aria-label={t('projects.constraintText', null, "Constraint text")}
                                        value={typeof rule.text === 'string' ? rule.text : ''}
                                        disabled={!canWrite}
                                        onChange={value => updateConstraint(index, { text: value })}
                                    />
                                    <Text size="small">{rule.origin === 'goals'
                                        ? t('projects.constraintGoals', null, "Goal suggestion pending confirmation")
                                        : t('projects.constraintHuman', null, "Human")}</Text>
                                    <Button size="small" disabled={!canWrite} onClick={() => updateScope({
                                        constraints: constraints.filter((_, i) => i !== index)
                                    })}>
                                        {t('common.delete', null, "Delete")}
                                    </Button>
                                </Space>
                            ))}
                            <Button size="small" disabled={!canWrite} onClick={() => updateScope({
                                constraints: [...constraints, { kind: 'deny', text: '', origin: 'human' }]
                            })}>
                                {t('projects.addScopeConstraint', null, "Add constraint")}
                            </Button>
                        </div>
                        <div className="project-form-field">
                            <Text strong size="small"><span id={`${labelId}-noise`}>{t('projects.noiseProfile', null, "Noise profile")}</span></Text>
                            <RadioGroup
                                type="button"
                                aria-labelledby={`${labelId}-noise`}
                                disabled={!canWrite}
                                value={scope.noise_profile || 'off'}
                                onChange={event => updateScope({ noise_profile: event.target.value })}
                            >
                                {noiseProfiles.map(({ value, label }) => <Radio key={value} value={value}>{label}</Radio>)}
                            </RadioGroup>
                        </div>
                        <div className="project-switch-row">
                            <Switch
                                aria-labelledby={`${labelId}-strict-targets`}
                                checked={Boolean(scope.strict_targets)}
                                disabled={!canWrite}
                                onChange={checked => updateScope({ strict_targets: checked })}
                            />
                            <Text size="small">
                                <span id={`${labelId}-strict-targets`}>
                                    {t('projects.strictTargets', null, "Enforce the project allowlist in addition to exclusions across all entry points")}
                                </span>
                            </Text>
                        </div>
                    </>
                )}
            </div>

            <div className="project-switch-row">
                <Switch
                    aria-labelledby={`${labelId}-lessons`}
                    checked={form.lessons_mode === 'shadow' || form.lessons_mode === 'inject'}
                    disabled={!canWrite}
                    onChange={checked => update({ lessons_mode: checked ? 'shadow' : 'off' })}
                />
                <Text size="small"><span id={`${labelId}-lessons`}>{t('projects.lessonsMode', null, "Disposition shadow audit")}</span></Text>
                {(form.lessons_mode === 'shadow' || form.lessons_mode === 'inject') ? (
                    <>
                        <Switch
                            aria-labelledby={`${labelId}-lessons-inject`}
                            checked={form.lessons_mode === 'inject'}
                            disabled={!canWrite}
                            onChange={checked => update({ lessons_mode: checked ? 'inject' : 'shadow' })}
                        />
                        <Text size="small"><span id={`${labelId}-lessons-inject`}>{t('projects.lessonsInject', null, "Include active lessons in context")}</span></Text>
                    </>
                ) : null}
            </div>

            <ProjectCredentialsSection projectId={project?.id} canWrite={canWrite} />

            <Divider margin="12px" />
            <div className="project-danger-zone">
                <div>
                    <Text strong>{t('projects.dangerZoneTitle', null, "Danger zone")}</Text>
                    <div>
                        <Text type="tertiary" size="small">
                            {t('projects.dangerZoneHint', null, "Archived projects can be restored. Permanent deletion removes project data and server files.")}
                        </Text>
                    </div>
                </div>
                <Space>
                    <Button disabled={!canWrite} onClick={toggleArchive}>
                        {archived ? t('projects.restoreProjectActive', null, "Restore to active") : t('projects.archiveProject', null, "Archive")}
                    </Button>
                    <Button type="danger" disabled={!canDelete} onClick={() => onDelete(project)}>
                        {t('projects.deleteProject', null, "Delete project")}
                    </Button>
                </Space>
            </div>
        </SectionCard>
    );
}
