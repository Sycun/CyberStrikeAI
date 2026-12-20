import { useState } from 'react';
import { Banner, Button, Input, Space, Typography } from '@douyinfe/semi-ui';
import { api, downloadFile } from '../../../lib/http';
import { useAuth } from '../../../lib/auth';
import { useT } from '../../../lib/i18n';
import { ErrorBanner, SectionCard } from '../../../components/ui';

export default function BackupSection() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canWrite = hasPermission('config:write');
    const [busy, setBusy] = useState(''), [error, setError] = useState(null), [result, setResult] = useState(null), [file, setFile] = useState(null);
    const [exportPass, setExportPass] = useState(''), [exportConfirm, setExportConfirm] = useState('');
    const [inspectPass, setInspectPass] = useState('');
    const run = async action => {
        setError(null);
        if (action === 'export') {
            if (exportPass.trim().length < 8) {
                setError(new Error(t('backup.passphraseShort', null, "Use at least 8 non-blank characters for the backup passphrase.")));
                return;
            }
            if (exportPass !== exportConfirm) {
                setError(new Error(t('backup.passphraseMismatch', null, "Backup passphrases do not match.")));
                return;
            }
        } else if (!inspectPass.trim()) {
            setError(new Error(t('backup.inspectPassRequired', null, "Enter the backup passphrase.")));
            return;
        }
        setBusy(action);
        try {
            if (action === 'export') {
                await downloadFile('/config/backup/export', { method: 'POST', body: { passphrase: exportPass } });
                setExportPass('');
                setExportConfirm('');
            } else {
                const data = new FormData();
                data.append('file', file);
                data.append('passphrase', inspectPass);
                setResult(await api.post('/config/backup/inspect', data, { timeout: 300000 }));
                setInspectPass('');
            }
        } catch (e) { setError(e); } finally { setBusy(''); }
    };
    return (
        <SectionCard
            title={t('backup.title', null, "Backup & Migration")}
            description={t('backup.desc', null, "Back up SQLite snapshots, Pi sessions, config, secrets metadata, workspaces, knowledge bases, roles, and skills.")}
        >
            <Banner
                type="warning"
                closeIcon={null}
                description={t('backup.warning', null, "Backups include sensitive operational data. Pause running tasks and cron schedules before exporting. Restore runs offline while CSAI is stopped; this page validates archives without overwriting live data.")}
            />
            <div style={{ marginTop: 20, maxWidth: 420 }}>
                <Space vertical align="start" style={{ width: '100%' }}>
                    <Input
                        mode="password"
                        value={exportPass}
                        disabled={!canWrite || !!busy}
                        onChange={setExportPass}
                        placeholder={t('backup.exportPassPlaceholder', null, "Backup passphrase (at least 8 characters)")}
                    />
                    <Input
                        mode="password"
                        value={exportConfirm}
                        disabled={!canWrite || !!busy}
                        onChange={setExportConfirm}
                        placeholder={t('backup.exportConfirmPlaceholder', null, "Confirm the backup passphrase")}
                    />
                    <Button theme="solid" disabled={!canWrite || !!busy} loading={busy === 'export'} onClick={() => run('export')}>
                        {t('backup.exportBtn', null, "Download instance backup")}
                    </Button>
                </Space>
            </div>
            <Typography.Title heading={5} style={{ marginTop: 24 }}>{t('backup.inspectHeading', null, "Validate backup archive")}</Typography.Title>
            <Space vertical align="start" style={{ width: '100%', maxWidth: 420 }}>
                <input
                    aria-label={t('backup.chooseFile', null, "Select backup archive")}
                    type="file"
                    accept=".csai-backup,.enc,.gz,.tgz"
                    disabled={!canWrite || !!busy}
                    onChange={e => { setFile(e.target.files?.[0]); setResult(null); }}
                />
                <Input
                    mode="password"
                    value={inspectPass}
                    disabled={!canWrite || !!busy}
                    onChange={setInspectPass}
                    placeholder={t('backup.inspectPassPlaceholder', null, "Enter the decryption passphrase")}
                />
                <Button disabled={!file || !canWrite || !!busy} loading={busy === 'inspect'} onClick={() => run('inspect')}>
                    {t('backup.inspectBtn', null, "Upload & validate backup")}
                </Button>
            </Space>
            <ErrorBanner error={error} />
            {result && (
                <div style={{ marginTop: 16 }}>
                    <Typography.Text strong>
                        {t('backup.inspectPassed', { count: result.manifest?.entries?.length || 0 }, "Validation passed: {{count}} files")}
                    </Typography.Text>
                    <Typography.Paragraph>{result.instructions}</Typography.Paragraph>
                    {(result.manifest?.external_secret_key || result.manifest?.secret_key_excluded) && (
                        <Banner
                            type="warning"
                            closeIcon={null}
                            description={t('backup.externalKeyWarning', null, "This backup uses an external CSAI_SECRET_KEY; supply the original key when restoring.")}
                        />
                    )}
                </div>
            )}
        </SectionCard>
    );
}
