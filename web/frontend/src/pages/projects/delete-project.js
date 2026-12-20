import { api } from '../../lib/http';
import { confirmAction, toastError, toastSuccess, toastWarning } from '../../components/ui';

export function confirmProjectDeletion(t, project, onDeleted) {
    const name = project.name || project.id;
    confirmAction({
        title: t('projects.deleteProject', null, "Delete project"),
        content: t('projects.confirmDeleteProject', { name },
            "Permanently delete “{{name}}” and all its conversations, vulnerabilities, deep assessments, assets, project memory and server files? This cannot be undone."),
        okText: t('projects.deletePermanently', null, "Delete permanently"),
        cancelText: t('common.cancel', null, "Cancel"),
        onOk: async () => {
            try {
                const result = await api.del(`/projects/${encodeURIComponent(project.id)}`);
                if (result?.cleanup_pending) {
                    toastWarning(t('projects.cleanupPending', null, "Project records deleted. The server will retry file cleanup automatically."));
                } else {
                    toastSuccess(t('projects.projectDeleted', null, "Project permanently deleted"));
                }
                onDeleted(project.id);
            } catch (error) {
                toastError(error, t('projects.deleteFailed', null, "Delete failed"));
            }
        }
    });
}
