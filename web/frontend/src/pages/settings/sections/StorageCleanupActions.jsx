import { useRef, useState } from 'react';
import { Button, Modal } from '@douyinfe/semi-ui';
import { api } from '../../../lib/http';
import { useT } from '../../../lib/i18n';
import { formatBytes, formatNumber } from '../../../lib/format';
import { toastError, toastSuccess } from '../../../components/ui';

// Capacity includes disabled categories. A manual cleanup excludes them.
function estimate(status) {
    return status.categories.reduce((sum, row) => {
        if (row.enabled !== false) {
            sum.reclaimable_bytes += Number(row.reclaimable_bytes) || 0;
            sum.reclaimable_units += Number(row.reclaimable_units) || 0;
        }
        return sum;
    }, { reclaimable_bytes: 0, reclaimable_units: 0 });
}

export default function StorageCleanupActions({ status, clearStatus, allowed, busy, setBusy, setReport, setError, rescan }) {
    const t = useT();
    const [confirmation, setConfirmation] = useState(null);
    const running = useRef(false);
    const locked = !allowed || Boolean(busy);
    const canConfirm = !locked && Boolean(status?.categories?.length);
    const label = t('settingsStorage.cleanNow', null, '立即清理');

    const submit = async preview => {
        if (locked || running.current || (!preview && (!confirmation || !canConfirm))) return;
        running.current = true;
        setConfirmation(null);
        setBusy(preview ? 'preview' : 'clean');
        setError(null);
        setReport(null);
        try {
            const request = preview ? { dry_run: true } : { dry_run: false, confirm: true };
            const report = await api.post('/storage/cleanup', request);
            if (report?.dry_run !== preview || !report?.totals) {
                if (!preview) clearStatus();
                setError(new Error(t('settingsStorage.cleanupUnknown')));
                return;
            }
            setReport(report);
            if (preview) {
                toastSuccess(t('settingsStorage.previewTitle'));
                return;
            }
            if (!report.totals?.errors) toastSuccess(t('settingsStorage.cleanDone'));
            // A status failure must never cause the completed deletion to be retried.
            if (!await rescan()) setError(new Error(t('settingsStorage.rescanFailed')));
        } catch (error) {
            const unknown = !preview && (!error?.status || error.status >= 500);
            if (unknown) clearStatus();
            const problem = unknown ? new Error(t('settingsStorage.cleanupUnknown')) : error;
            setError(problem);
            toastError(problem, t('settingsStorage.cleanupFailed', null, '清理请求失败'));
        } finally {
            running.current = false;
            setBusy('');
        }
    };

    return (
        <>
            <Button loading={busy === 'preview'} disabled={locked} onClick={() => submit(true)}>
                {t('settingsStorage.preview', null, '预览可清理项')}
            </Button>
            <Button type="danger" theme="light" loading={busy === 'clean'} disabled={!canConfirm}
                onClick={() => setConfirmation(estimate(status))}>
                {label}
            </Button>
            <Modal title={label} visible={Boolean(confirmation)} okText={label} cancelText={t('common.cancel')}
                okButtonProps={{ type: 'danger', disabled: !canConfirm }}
                onCancel={() => setConfirmation(null)} onOk={() => submit(false)}>
                {confirmation && t('settingsStorage.confirmClean', {
                    size: formatBytes(confirmation.reclaimable_bytes), count: formatNumber(confirmation.reclaimable_units)
                })}
            </Modal>
        </>
    );
}
