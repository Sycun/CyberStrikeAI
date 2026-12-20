export function isArchivedProject(project) {
    return (project?.status || 'active') === 'archived';
}

export function formatProjectOptionLabel(project, t, fallbackLabel = '') {
    const base = project?.name || project?.id || fallbackLabel;
    if (!isArchivedProject(project)) return base;
    return `${base}（${t('projects.statusArchived', null, "Archived")}）`;
}

/**
 * Project dropdown options for create/bind forms: only active projects are listed;
 * if the current record is already bound to an archived project (currentId), keep
 * that option and mark it "Archived".
 */
export function activeProjectOptions(projects, t, { currentId = '', disableCurrentArchived = false, fallbackLabel = '' } = {}) {
    const seen = new Set();
    const out = [];
    (Array.isArray(projects) ? projects : []).forEach(project => {
        if (!project?.id || seen.has(project.id)) return;
        const archived = isArchivedProject(project);
        if (archived && project.id !== currentId) return;
        seen.add(project.id);
        out.push({
            value: project.id,
            label: formatProjectOptionLabel(project, t, fallbackLabel),
            ...(archived && disableCurrentArchived ? { disabled: true } : {})
        });
    });
    return out;
}
