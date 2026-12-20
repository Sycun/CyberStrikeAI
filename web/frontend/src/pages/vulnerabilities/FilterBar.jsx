/** Vulnerability filter bar: keyword + severity/status/project/source/task tags/deep assessment; options come from filter-options. */
import { useEffect, useId, useRef, useState } from 'react';
import { Button, Input, Select } from '@douyinfe/semi-ui';
import { IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { useDebounced } from '../../components/hooks';
import { hasActiveFilters, severityOptions, shortId, statusOptions } from './shared';

function withEmpty(label, options) {
    return [{ value: '', label }, ...options];
}

export default function FilterBar({ t, filters, options, projectOptions, hasGroupFilters, onChange, onReset }) {
    const archiveLabel = useId();
    const idLabel = useId();
    const [keyword, setKeyword] = useState(filters.q);
    const debounced = useDebounced(keyword, 380);
    const lastEmitted = useRef(filters.q);

    // Write back to the URL after typing pauses to avoid firing a request on every keystroke.
    useEffect(() => {
        if (debounced === lastEmitted.current) return;
        lastEmitted.current = debounced;
        onChange('q', debounced);
    }, [debounced, onChange]);

    // Refill the input when an external reset or deep link changes q.
    useEffect(() => {
        if (filters.q === lastEmitted.current) return;
        lastEmitted.current = filters.q;
        setKeyword(filters.q);
    }, [filters.q]);

    const conversationTags = Array.isArray(options?.conversation_tags) ? options.conversation_tags : [];
    const taskTags = Array.isArray(options?.task_tags) ? options.task_tags : [];
    const assessmentIds = Array.isArray(options?.assessment_ids) ? options.assessment_ids : [];

    return (
        <div className="vulnerability-filter-bar">
            <Input
                className="vulnerability-filter-search"
                prefix={<IconSearch />}
                value={keyword}
                showClear
                placeholder={t('vulnerabilityPage.searchKeyword', null, "Search title, description, type, target…")}
                aria-label={t('vulnerabilityPage.searchKeyword', null, "Search title, description, type, target…")}
                onChange={value => setKeyword(value)}
            />
            <Select
                className="vulnerability-filter-select"
                value={filters.severity}
                placeholder={t('vulnerabilityPage.severity', null, "Severity")}
                optionList={withEmpty(t('vulnerabilityPage.allSeverities', null, "All severities"), severityOptions(t))}
                onChange={value => onChange('severity', value || '')}
            />
            <Select
                className="vulnerability-filter-select"
                value={filters.status}
                placeholder={t('vulnerabilityPage.status', null, "Status")}
                optionList={withEmpty(t('dashboard.allStatuses', null, "All statuses"), statusOptions(t))}
                onChange={value => onChange('status', value || '')}
            />
            <span id={archiveLabel} hidden>{t('vulnerabilityPage.archiveStatus', null, "Archive status")}</span>
            <Select
                className="vulnerability-filter-select"
                value={filters.archived}
                aria-labelledby={archiveLabel}
                optionList={[
                    { value: '', label: t('vulnerabilityPage.unarchived', null, "Unarchived") },
                    { value: 'true', label: t('projects.statusArchived', null, "Archived") },
                    { value: 'all', label: t('vulnerabilityPage.allArchiveStates', null, "All archive states") }
                ]}
                onChange={value => onChange('archived', value || '')}
            />
            <Select
                className="vulnerability-filter-select vulnerability-filter-select--wide"
                value={filters.project_id}
                placeholder={t('vulnerabilityPage.detailProject', null, "Project")}
                filter
                optionList={withEmpty(t('vulnerabilityPage.allProjects', null, "All projects"), projectOptions)}
                onChange={value => onChange('project_id', value || '')}
            />
            <Select
                className="vulnerability-filter-select"
                value={filters.conversation_tag}
                placeholder={t('vulnerabilityPage.conversationTag', null, "Conversation tag")}
                filter
                optionList={withEmpty(
                    t('vulnerabilityPage.allSources', null, "All sources"),
                    conversationTags.map(tag => ({ value: tag, label: tag }))
                )}
                onChange={value => onChange('conversation_tag', value || '')}
            />
            <Select
                className="vulnerability-filter-select"
                value={filters.task_tag}
                placeholder={t('vulnerabilityPage.taskTag', null, "Task tag")}
                filter
                optionList={withEmpty(
                    t('vulnerabilityPage.allTaskTags', null, "All task tags"),
                    taskTags.map(tag => ({ value: tag, label: tag }))
                )}
                onChange={value => onChange('task_tag', value || '')}
            />
            <Select
                className="vulnerability-filter-select"
                value={filters.assessment_id}
                placeholder={t('vulnerabilityPage.assessmentTask', null, "Deep assessment")}
                filter
                optionList={withEmpty(
                    t('vulnerabilityPage.allAssessments', null, "All assessments"),
                    assessmentIds.map(id => ({ value: id, label: shortId(id, 12) }))
                )}
                onChange={value => onChange('assessment_id', value || '')}
            />
            {['conversation_id', 'task_id'].map(key => {
                const name = key === 'conversation_id' ? t('vulnerabilityPage.detailConversationId') : t('vulnerabilityPage.detailTaskId');
                const ids = options?.[key + 's'] || [];
                return (
                    <div key={key}><span hidden id={idLabel + key}>{name}</span>
                    <Select className="vulnerability-filter-select" filter allowCreate showClear
                        aria-labelledby={idLabel + key} placeholder={name} value={filters[key] || undefined}
                        optionList={Array.from(new Set([...ids, filters[key]].filter(Boolean))).map(id => ({ value: id, label: id }))}
                        onChange={value => onChange(key, value || '')} /></div>
                );
            })}
            <div className="vulnerability-filter-actions">
                <Button
                    icon={<IconRefresh />}
                    theme="borderless"
                    disabled={!hasActiveFilters(filters) && !filters.sort && !hasGroupFilters}
                    onClick={onReset}
                >
                    {t('vulnerabilityPage.clearAll', null, "Reset all")}
                </Button>
            </div>
        </div>
    );
}
