import { useState } from 'react';
import { Button, Select, Space, Switch, Tag, Typography } from '@douyinfe/semi-ui';
import { useResource } from './hooks';
import { CopyButton, ErrorBanner, confirmAction, toastError, toastSuccess } from './ui';
import { api } from '../lib/http';
import { useAuth } from '../lib/auth';
import { useI18n } from '../lib/i18n';
import { formatDateTime } from '../lib/format';

export default function RobotAlerts() {
    const { t, lang } = useI18n();
    const { hasPermission } = useAuth();
    const canSubscribe = hasPermission('vulnerability:read');
    const bindings = useResource(() => api.get('/auth/robot-bindings'), []);
    const alerts = useResource(() => api.get('/vulnerability-alerts/subscription'), [], { skip: !canSubscribe });
    const [code, setCode] = useState(null);
    const [busy, setBusy] = useState(false);
    const subscription = alerts.data?.subscription;
    const issueCode = async alertsOnly => {
        setBusy(true);
        try {
            const issued = await api.post(
                '/auth/robot-binding-code',
                undefined,
                alertsOnly ? { query: { purpose: 'alerts' } } : undefined
            );
            setCode({ ...issued, alertsOnly: Boolean(alertsOnly) });
        } catch (error) { toastError(error); }
        finally { setBusy(false); }
    };
    const update = async patch => {
        setBusy(true);
        try {
            const saved = await api.put('/vulnerability-alerts/subscription', {
                enabled: subscription.enabled, min_severity: subscription.min_severity, ...patch
            });
            alerts.setData(previous => ({ ...previous, subscription: saved }));
            toastSuccess(t('vulnerabilityPage.alertSaved'));
        } catch (error) { toastError(error); }
        finally { setBusy(false); }
    };
    const unbind = binding => confirmAction({
        title: t('robotAlerts.unbind'),
        content: binding.platform + ' · ' + binding.external_user_hint,
        onOk: async () => {
            try {
                await api.del('/auth/robot-bindings/' + encodeURIComponent(binding.id));
                await bindings.reload();
                if (canSubscribe) await alerts.reload();
            } catch (error) { toastError(error); }
        }
    });
    return <Space vertical align="start" spacing={14}>
        <ErrorBanner error={bindings.error} onRetry={bindings.reload} />
        {canSubscribe && <ErrorBanner error={alerts.error} onRetry={alerts.reload} />}
        {subscription && <>
            <Space><Switch checked={subscription.enabled} disabled={busy} onChange={enabled => update({ enabled })}
                aria-label={t('vulnerabilityPage.alertEnabled')} />{t('vulnerabilityPage.alertEnabled')}</Space>
            <Space>{t('vulnerabilityPage.alertMinimum')}
                <Select value={subscription.min_severity} disabled={busy} aria-label={t('vulnerabilityPage.alertMinimum')}
                    optionList={['critical','high','medium','low','info'].map(value => ({
                        value, label: t('dashboard.severity' + value[0].toUpperCase() + value.slice(1), null, value)
                    }))} onChange={min_severity => update({ min_severity })} />
            </Space>
            {!alerts.data.delivery_ready && <Typography.Text type="tertiary">{t('vulnerabilityPage.alertNoBinding')}</Typography.Text>}
        </>}
        {(bindings.data?.bindings || []).map(binding => <Space key={binding.id} wrap>
            <Typography.Text>{binding.platform} · {binding.external_user_hint}</Typography.Text>
            <Tag size="small" color={binding.alerts_only ? 'amber' : 'blue'}>
                {binding.alerts_only ? t('robotAlerts.alertsOnly') : t('robotAlerts.full')}
            </Tag>
            <Button size="small" onClick={() => unbind(binding)}>{t('robotAlerts.unbind')}</Button>
        </Space>)}
        <Space wrap>
            <Button disabled={busy} onClick={() => issueCode(true)}>
                {t('vulnerabilityPage.alertBindAction', null, "Bind recipient account")}
            </Button>
            <Button type="primary" disabled={busy} onClick={() => issueCode(false)}>
                {t('robotAlerts.bind')}
            </Button>
        </Space>
        {code && <div>
            <p>{t('robotAlerts.instructions', { code: code.code })}</p>
            <Space wrap>
                <CopyButton text={code.code} />
                <Tag size="small" color={code.alertsOnly ? 'amber' : 'blue'}>
                    {code.alertsOnly ? t('robotAlerts.alertsScope') : t('robotAlerts.inherited')}
                </Tag>
            </Space>
            <div>
                <Typography.Text type="tertiary">{t('robotAlerts.expires', { time: formatDateTime(code.expires_at, lang) })}</Typography.Text>
            </div>
        </div>}
    </Space>;
}
