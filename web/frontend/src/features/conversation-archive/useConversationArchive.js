import { useCallback, useRef, useState } from 'react';
import { toastError, toastSuccess, toastWarning } from '../../components/ui';
import { errText } from '../../lib/api-error-text';
import { archiveBatch, archiveConversation } from './requests';

function showBatchResult(t, { archived, summarize }, { succeeded, failed, created, updated }) {
    if (failed > 0) {
        toastWarning(t('chat.batchArchivePartial', { succeeded, failed }, `已完成 ${succeeded} 个，${failed} 个失败`));
    } else if (summarize) {
        toastSuccess(t('chat.batchSummarizedArchived', { count: succeeded, created, updated },
            `已归档 ${succeeded} 个对话，沉淀新建 ${created} / 更新 ${updated} 条账本事实`));
    } else if (archived) {
        toastSuccess(t('chat.batchArchived', { count: succeeded }, `已归档 ${succeeded} 个对话`));
    } else {
        toastSuccess(t('chat.batchRestored', { count: succeeded }, `已恢复 ${succeeded} 个对话`));
    }
}

// Each page owns its selection and refresh policy. The ref closes the gap
// between a click and React rendering the disabled controls.
export function useConversationArchive(t, onChanged) {
    const inFlight = useRef(false);
    const [pending, setPending] = useState('');
    const submit = useCallback(async (ids, options, batch) => {
        if (inFlight.current || !ids.length) return false;
        inFlight.current = true;
        const { archived, summarize } = options;
        setPending(batch ? (summarize ? 'summarize' : archived ? 'archive' : 'restore') : 'single');
        try {
            if (batch) {
                showBatchResult(t, options, await archiveBatch(ids, options));
            } else {
                await archiveConversation(ids[0], archived);
                toastSuccess(archived
                    ? t('chat.archived', null, '对话已归档')
                    : t('chat.restored', null, '对话已恢复'));
            }
        } catch (error) {
            toastError(errText(error, t('chat.archiveFailed', null, '归档操作失败')));
            return false;
        } finally {
            inFlight.current = false;
            setPending('');
        }
        onChanged(ids, batch);
        return true;
    }, [onChanged, t]);

    const toggleArchive = useCallback(item => {
        if (!item?.id) return false;
        return submit([item.id], { archived: !item.archived }, false);
    }, [submit]);
    const batchArchive = useCallback((ids, options) => {
        if (!Array.isArray(ids)) return false;
        return submit(ids, { archived: true, ...options }, true);
    }, [submit]);
    return { toggleArchive, batchArchive, pending };
}
