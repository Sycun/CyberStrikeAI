/**
 * C2 会话工作区：对齐 v1.8.1 的会话头部元信息卡片（OS 徽章、一键复制会话 ID/IP、PID、上次心跳）+ 终端/文件/任务/信息四个 Tab。
 */
import { useEffect, useMemo, useState } from 'react';
import { Button, Input, Space, Tabs, Tag, TextArea, Typography } from '@douyinfe/semi-ui';
import { IconRefresh } from '@douyinfe/semi-icons';
import { useT } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import { Drawer, ErrorBanner, confirmAction, toastError, toastSuccess, toastWarning } from '../../components/ui';
import * as c2 from './components/c2-api';
import { SESSION_STATUS_COLOR, TimeText } from './components/c2-shared';
import SessionTerminal from './SessionTerminal';
import SessionFiles from './SessionFiles';
import SessionTasks from './SessionTasks';
import SessionInfo from './SessionInfo';

const { Text } = Typography;

const SLEEP_PRESETS = [5, 10, 30, 60, 120, 300];

function isEmptyField(value) {
    if (value == null) return true;
    const s = String(value).trim();
    if (!s || s === '-') return true;
    return ['unknown', 'n/a', 'null', 'undefined'].includes(s.toLowerCase());
}

function sessionOsInfo(os) {
    const lower = String(os || '').toLowerCase();
    if (lower.includes('darwin') || lower === 'macos' || lower === 'mac') {
        return { key: 'darwin', label: 'MAC' };
    }
    if (lower.includes('win')) {
        return { key: 'windows', label: 'WIN' };
    }
    if (lower.includes('linux') || lower.includes('unix')) {
        return { key: 'linux', label: 'NIX' };
    }
    return { key: 'default', label: String(os || '?').slice(0, 3).toUpperCase() || 'OS' };
}

function sessionMetaLine(session) {
    const user = isEmptyField(session.username) ? '' : String(session.username);
    const os = isEmptyField(session.os) ? '' : String(session.os);
    const arch = isEmptyField(session.arch) ? '' : String(session.arch);
    const target = [os, arch].filter(Boolean).join('/') || '—';
    return user ? `${user}@${target}` : target;
}

export default function SessionDetail({ session, canWrite, canDelete, externalTaskTick = 0, onChanged, onDeleted }) {
    const t = useT();
    const [tab, setTab] = useState('terminal');
    const [sleepModal, setSleepModal] = useState(null);
    const [noteModal, setNoteModal] = useState(null);
    const [saving, setSaving] = useState(false);
    const [taskTick, setTaskTick] = useState(0);
    const { data, loading, error, reload } = useResource(() => c2.getSession(session.id), [session.id]);
    const detail = data?.session || session;

    useEffect(() => {
        if (externalTaskTick > 0) {
            setTaskTick(current => current + 1);
            reload({ silent: true });
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [externalTaskTick]);

    const openSleep = () => setSleepModal({
        sleepSeconds: String(detail.sleepSeconds ?? 5),
        jitterPercent: String(detail.jitterPercent ?? 0)
    });
    const openNote = () => setNoteModal({ note: detail.note || '' });

    const copyText = async (value, labelText) => {
        if (!value || value === '—') return;
        try {
            await navigator.clipboard.writeText(String(value));
            toastSuccess(labelText ? `${labelText} · ${t('common.copied', null, '已复制')}` : t('common.copied', null, '已复制'));
        } catch (err) {
            toastError(err);
        }
    };

    const sleepPreview = useMemo(() => {
        if (!sleepModal) return null;
        const sec = Number(sleepModal.sleepSeconds);
        const jit = Math.max(0, Math.min(100, Number(sleepModal.jitterPercent) || 0));
        if (!Number.isFinite(sec) || sec < 1) return null;
        const delta = sec * (jit / 100);
        const min = Math.max(0.1, Number((sec - delta).toFixed(1)));
        const max = Number((sec + delta).toFixed(1));
        return { min, max };
    }, [sleepModal]);

    const saveSleep = async () => {
        const sleepSeconds = Number(sleepModal.sleepSeconds);
        const jitterPercent = Number(sleepModal.jitterPercent);
        if (!Number.isFinite(sleepSeconds) || sleepSeconds < 1) {
            toastWarning(t('c2.sessions.toastSleepInvalid', null, 'Sleep 间隔至少为 1 秒'));
            return;
        }
        if (!Number.isFinite(jitterPercent) || jitterPercent < 0 || jitterPercent > 100) {
            toastWarning(t('c2.sessions.toastSleepInvalid', null, '抖动百分比需在 0–100 之间'));
            return;
        }
        setSaving(true);
        try {
            await c2.setSessionSleep(detail.id, { sleepSeconds, jitterPercent });
            toastSuccess(t('c2.sessions.toastSleepUpdated', null, 'Sleep 设置已更新'));
            setSleepModal(null);
            setTaskTick(current => current + 1);
            reload({ silent: true });
            onChanged?.();
        } catch (err) {
            toastError(err);
        } finally {
            setSaving(false);
        }
    };

    const saveNote = async () => {
        const note = String(noteModal.note || '').trim();
        if (note.length > 2000) {
            toastWarning(t('c2.sessions.toastNoteTooLong', null, '备注最多 2000 字'));
            return;
        }
        setSaving(true);
        try {
            await c2.setSessionNote(detail.id, note);
            toastSuccess(t('c2.sessions.toastNoteSaved', null, '备注已保存'));
            setNoteModal(null);
            reload({ silent: true });
            onChanged?.();
        } catch (err) {
            toastError(err);
        } finally {
            setSaving(false);
        }
    };

    const kill = () => {
        confirmAction({
            title: t('c2.sessions.kill', null, '终止会话'),
            content: t('c2.sessions.confirmExitSession', null, '向该会话发送退出指令？'),
            onOk: async () => {
                try {
                    await c2.createSessionTask(detail.id, { task_type: 'exit', payload: {} });
                    toastSuccess(t('c2.sessions.toastExitSent', null, '退出指令已发送'));
                    setTaskTick(current => current + 1);
                    reload({ silent: true });
                    onChanged?.();
                } catch (err) {
                    toastError(err);
                }
            }
        });
    };

    const remove = () => {
        confirmAction({
            title: t('c2.sessions.cardDeleteSession', null, '删除会话'),
            content: t('c2.sessions.confirmDeleteSession', null, '从服务器删除此会话及其关联任务与文件记录？'),
            onOk: async () => {
                try {
                    await c2.deleteSession(detail.id);
                    toastSuccess(t('c2.sessions.toastSessionDeleted', null, '会话记录已删除'));
                    onDeleted?.();
                } catch (err) {
                    toastError(err);
                }
            }
        });
    };

    const handleTaskCreated = () => {
        setTaskTick(current => current + 1);
        reload({ silent: true });
    };

    const osInfo = sessionOsInfo(detail.os);
    const ipAddress = detail.internalIp || detail.externalIp || '—';

    return (
        <div className="c2-session-detail">
            <div className="c2-session-hero">
                <div className="c2-session-hero-main">
                    <div className={`c2-session-avatar is-${osInfo.key}`} aria-hidden="true">
                        {osInfo.label}
                    </div>
                    <div className="c2-session-hero-text">
                        <div className="c2-session-hero-title-row">
                            <Text strong className="c2-session-hostname">
                                {detail.hostname || t('c2.sessions.unknownHost', null, '未知主机')}
                            </Text>
                            <Tag size="small" color={SESSION_STATUS_COLOR[detail.status] || 'grey'}>
                                {t(`c2.sessions.${detail.status || 'active'}`, null, detail.status || '—')}
                            </Tag>
                            {detail.isAdmin && (
                                <Tag size="small" color="amber" className="c2-root-tag">
                                    {t('c2.sessions.rootBadge', null, 'ROOT')}
                                </Tag>
                            )}
                        </div>
                        <div className="c2-session-hero-sub">{sessionMetaLine(detail)}</div>
                        <div className="c2-session-hero-chips">
                            <button
                                type="button"
                                className="c2-hero-chip is-id c2-mono"
                                title={`${t('c2.sessions.infoSessionId', null, '会话 ID')}: ${detail.id} (${t('c2.sessions.infoCopy', null, '点击复制')})`}
                                onClick={() => copyText(detail.id, detail.id)}
                            >
                                {detail.id}
                            </button>
                            <button
                                type="button"
                                className="c2-hero-chip c2-mono"
                                title={`${t('c2.sessions.infoInternalIp', null, '内网 IP')}: ${ipAddress}`}
                                onClick={() => copyText(ipAddress, ipAddress)}
                            >
                                {ipAddress}
                            </button>
                            <span className="c2-hero-chip c2-mono">
                                PID {detail.pid != null ? detail.pid : '—'}
                            </span>
                            <span className="c2-hero-chip">
                                {t('c2.sessions.infoSleepLine', { sec: detail.sleepSeconds || 0, jitter: detail.jitterPercent || 0 }, '{{sec}}s ± {{jitter}}%')}
                            </span>
                        </div>
                    </div>
                </div>

                <div className="c2-session-hero-side">
                    <div className="c2-session-heartbeat">
                        <span className={`c2-live-dot is-${detail.status || 'active'}`} aria-hidden="true" />
                        <span className="c2-session-heartbeat-label">{t('c2.sessions.infoLastCheckin', null, '上次心跳')}</span>
                        <span className="c2-session-heartbeat-value"><TimeText value={detail.lastCheckIn} /></span>
                    </div>
                    <Space spacing={6} wrap>
                        <Button size="small" icon={<IconRefresh />} loading={loading} onClick={() => reload()}>{t('common.refresh', null, '刷新')}</Button>
                        <Button size="small" disabled={!canWrite} onClick={openSleep}>{t('c2.sessions.btnSleep', null, 'Sleep')}</Button>
                        <Button size="small" disabled={!canWrite} onClick={openNote}>{t('c2.sessions.infoNote', null, '备注')}</Button>
                        <Button size="small" type="danger" theme="outline" disabled={!canWrite || detail.status === 'killed'} onClick={kill}>
                            {t('c2.sessions.kill', null, '终止会话')}
                        </Button>
                        <Button size="small" type="danger" theme="borderless" disabled={!canDelete} onClick={remove}>
                            {t('c2.sessions.cardDeleteSession', null, '删除会话')}
                        </Button>
                    </Space>
                </div>
            </div>

            <ErrorBanner error={error} onRetry={reload} />

            <Tabs type="button" activeKey={tab} onChange={setTab} lazyRender tabPaneMotion={false} className="c2-session-tabs">
                <Tabs.TabPane tab={t('c2.sessions.terminal', null, '终端')} itemKey="terminal">
                    <SessionTerminal
                        session={detail}
                        active={tab === 'terminal'}
                        canWrite={canWrite}
                        onTaskCreated={handleTaskCreated}
                    />
                </Tabs.TabPane>
                <Tabs.TabPane tab={t('c2.sessions.files', null, '文件')} itemKey="files">
                    <SessionFiles
                        session={detail}
                        canWrite={canWrite}
                        onTaskCreated={handleTaskCreated}
                    />
                </Tabs.TabPane>
                <Tabs.TabPane tab={t('c2.sessions.tasks', null, '任务')} itemKey="tasks">
                    <SessionTasks
                        session={detail}
                        canDelete={canDelete}
                        refreshTick={taskTick}
                        onChanged={() => reload({ silent: true })}
                    />
                </Tabs.TabPane>
                <Tabs.TabPane tab={t('c2.sessions.info', null, '信息')} itemKey="info">
                    <SessionInfo session={detail} canWrite={canWrite} onEditNote={openNote} />
                </Tabs.TabPane>
            </Tabs>

            <Drawer
                visible={Boolean(sleepModal)}
                title={t('c2.sessions.sleepModalTitle', null, '心跳配置')}
                width={460}
                onCancel={() => setSleepModal(null)}
                onOk={saveSleep}
                confirmLoading={saving}
            >
                <div className="c2-sleep-current">
                    {t('c2.sessions.sleepModalCurrent', {
                        sec: detail.sleepSeconds ?? 5,
                        jitter: detail.jitterPercent ?? 0
                    }, '当前 {{sec}} 秒 · 抖动 {{jitter}}%')}
                </div>
                <Text type="tertiary" size="small">{t('c2.sessions.sleepModalHint', null, '保存后将写入服务端并下发 sleep 任务。')}</Text>
                <div className="c2-session-modal-field">
                    <Text size="small">{t('c2.sessions.promptSleepSeconds', null, 'Sleep 间隔（秒）')}</Text>
                    <Input
                        value={sleepModal?.sleepSeconds || ''}
                        onChange={value => setSleepModal(current => ({ ...current, sleepSeconds: value }))}
                    />
                    <div className="c2-sleep-presets">
                        <Text type="tertiary" size="small">{t('c2.sessions.sleepModalPresets', null, '快捷')}</Text>
                        {SLEEP_PRESETS.map(preset => (
                            <Button
                                key={preset}
                                size="small"
                                theme={Number(sleepModal?.sleepSeconds) === preset ? 'solid' : 'light'}
                                type={Number(sleepModal?.sleepSeconds) === preset ? 'primary' : 'tertiary'}
                                onClick={() => setSleepModal(current => ({ ...current, sleepSeconds: String(preset) }))}
                            >
                                {preset}s
                            </Button>
                        ))}
                    </div>
                </div>
                <div className="c2-session-modal-field">
                    <Text size="small">{t('c2.sessions.promptJitterPercent', null, '抖动百分比（0–100）')}</Text>
                    <Input
                        value={sleepModal?.jitterPercent || ''}
                        onChange={value => setSleepModal(current => ({ ...current, jitterPercent: value }))}
                    />
                </div>
                {sleepPreview && (
                    <div className="c2-sleep-preview">
                        {t('c2.sessions.sleepModalPreview', sleepPreview, '预计间隔 {{min}} – {{max}} 秒')}
                    </div>
                )}
            </Drawer>

            <Drawer
                visible={Boolean(noteModal)}
                title={t('c2.sessions.infoNote', null, '备注')}
                width={480}
                onCancel={() => setNoteModal(null)}
                onOk={saveNote}
                confirmLoading={saving}
            >
                <TextArea
                    value={noteModal?.note || ''}
                    onChange={value => setNoteModal(current => ({ ...current, note: value }))}
                    placeholder={t('c2.sessions.notePlaceholder', null, '添加备注，便于识别该会话…')}
                    autosize={{ minRows: 4, maxRows: 10 }}
                />
            </Drawer>
        </div>
    );
}
