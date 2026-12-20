/**
 * C2 session terminal: dispatches shell tasks and polls task results, echoing output to the local terminal view.
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { Banner, Button, Input, Space, Tag } from '@douyinfe/semi-ui';
import { IconSend } from '@douyinfe/semi-icons';
import { useT } from '../../lib/i18n';
import { toastError, toastSuccess, toastWarning } from '../../components/ui';
import * as c2 from './components/c2-api';

let seq = 0;
const nextId = () => { seq += 1; return seq; };

const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));

export default function SessionTerminal({ session, canWrite, onTaskCreated }) {
    const t = useT();
    const [entries, setEntries] = useState([]);
    const [command, setCommand] = useState('');
    const [running, setRunning] = useState(false);
    const [currentTaskId, setCurrentTaskId] = useState('');
    const alive = useRef(true);
    const logRef = useRef(null);
    const historyRef = useRef([]);
    const historyIndexRef = useRef(-1);
    const draftRef = useRef('');

    useEffect(() => {
        alive.current = true;
        return () => { alive.current = false; };
    }, []);

    useEffect(() => {
        const node = logRef.current;
        if (node) node.scrollTop = node.scrollHeight;
    }, [entries]);

    const append = useCallback(entry => {
        setEntries(current => [...current, { id: nextId(), ...entry }]);
    }, []);

    const waitResult = async taskId => {
        let delay = 600;
        for (let attempt = 0; attempt < 40; attempt += 1) {
            if (!alive.current) return null;
            const payload = await c2.getTask(taskId);
            const task = payload?.task;
            if (!task) return null;
            if (['success', 'failed', 'cancelled'].includes(task.status)) return task;
            await sleep(delay);
            delay = Math.min(Math.round(delay * 1.4), 4000);
        }
        return null;
    };

    const pushHistory = cmd => {
        const list = historyRef.current;
        if (!list.length || list[list.length - 1] !== cmd) {
            list.push(cmd);
            if (list.length > 200) list.shift();
        }
        historyIndexRef.current = -1;
        draftRef.current = '';
    };

    const run = async raw => {
        const cmd = String(raw ?? command).trim();
        if (!cmd) return;
        if (!canWrite) {
            toastWarning(t('c2.sessions.writeRequired', null, "This account cannot issue tasks"));
            return;
        }
        pushHistory(cmd);
        setCommand('');
        append({ kind: 'cmd', text: cmd });
        setRunning(true);
        try {
            const created = await c2.createSessionTask(session.id, {
                task_type: 'shell',
                payload: { command: cmd, timeout_seconds: 60 }
            });
            const taskId = created?.task?.id;
            if (!taskId) {
                append({ kind: 'err', text: t('c2.sessions.termNoSession', null, "Error: no session selected") });
                return;
            }
            setCurrentTaskId(taskId);
            onTaskCreated?.();
            const task = await waitResult(taskId);
            if (!alive.current) return;
            if (!task) {
                append({ kind: 'warn', text: t('c2.sessions.termWaitTimeout', null, "[Timed out waiting for result]") });
                return;
            }
            if (task.resultText) append({ kind: task.status === 'success' ? 'out' : 'warn', text: task.resultText });
            if (task.error) append({ kind: 'err', text: task.error });
            if (task.status === 'failed' && !task.resultText && !task.error) {
                append({ kind: 'err', text: t('c2.sessions.termStatusErr', null, "Error") });
            }
            if (task.status === 'cancelled') append({ kind: 'warn', text: t('c2.tasks.cancelled', null, "Cancelled") });
        } catch (error) {
            append({ kind: 'err', text: error?.message || t('c2.sessions.termStatusErr', null, "Error") });
            toastError(error);
        } finally {
            if (alive.current) {
                setRunning(false);
                setCurrentTaskId('');
            }
        }
    };

    const cancel = async () => {
        if (!currentTaskId) return;
        try {
            await c2.cancelTask(currentTaskId);
            append({ kind: 'warn', text: t('c2.tasks.toastCancelled', null, "Task cancelled") });
        } catch (err) {
            toastError(err);
        }
    };

    const copyLog = async () => {
        const text = entries.map(entry => (entry.kind === 'cmd' ? `$ ${entry.text}` : entry.text)).join('\n');
        if (!text) {
            toastWarning(t('c2.sessions.termNoSelection', null, "No text selected"));
            return;
        }
        try {
            await navigator.clipboard.writeText(text);
            toastSuccess(t('common.copied', null, "Copied"));
        } catch (err) {
            toastError(err);
        }
    };

    const handleKeyDown = event => {
        if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'l') {
            event.preventDefault();
            setEntries([]);
            return;
        }
        if (event.ctrlKey && !event.metaKey && !event.shiftKey && event.key.toLowerCase() === 'c') {
            const target = event.target;
            if (target && typeof target.selectionStart === 'number' && target.selectionStart !== target.selectionEnd) {
                return;
            }
            event.preventDefault();
            setCommand('');
            historyIndexRef.current = -1;
            draftRef.current = '';
            return;
        }
        if (event.key === 'ArrowUp') {
            const list = historyRef.current;
            if (!list.length) return;
            event.preventDefault();
            if (historyIndexRef.current === -1) {
                draftRef.current = command;
                historyIndexRef.current = list.length - 1;
            } else {
                historyIndexRef.current = Math.max(0, historyIndexRef.current - 1);
            }
            setCommand(list[historyIndexRef.current]);
            return;
        }
        if (event.key === 'ArrowDown') {
            const list = historyRef.current;
            if (historyIndexRef.current === -1) return;
            event.preventDefault();
            if (historyIndexRef.current < list.length - 1) {
                historyIndexRef.current += 1;
                setCommand(list[historyIndexRef.current]);
            } else {
                historyIndexRef.current = -1;
                setCommand(draftRef.current);
            }
        }
    };

    const isCurlBeacon = Boolean(session?.implantUuid && String(session.implantUuid).startsWith('curl_'));

    return (
        <div className="c2-terminal">
            {isCurlBeacon && (
                <Banner
                    fullMode={false}
                    type="warning"
                    bordered
                    closeIcon={null}
                    title={t('c2.sessions.curlBeaconTitle', null, "Lightweight Curl beacon")}
                    description={<span className="c2-terminal-banner-desc">{t('c2.sessions.curlBeaconBody', null, "This session was created with a Curl oneliner: heartbeat and tasks only.\nInteractive terminal and file management require a compiled Beacon binary or a TCP reverse listener.")}</span>}
                />
            )}
            <div className="c2-terminal-bar">
                <Space spacing={8}>
                    <Tag size="small" color={running ? 'amber' : 'green'}>
                        {running ? t('c2.sessions.termStatusExec', null, "Executing…") : t('c2.sessions.termStatusReady', null, "Ready")}
                    </Tag>
                    <Button size="small" theme="borderless" onClick={() => setEntries([])}>{t('c2.sessions.clearTerminal', null, "Clear")}</Button>
                    <Button size="small" theme="borderless" disabled={!entries.length} onClick={copyLog}>{t('common.copy', null, "Copy")}</Button>
                    {running && currentTaskId && <Button size="small" theme="borderless" type="danger" onClick={cancel}>{t('c2.tasks.cancelBtn', null, "Cancel")}</Button>}
                </Space>
            </div>
            <div className="c2-terminal-log" ref={logRef}>
                <div className="c2-terminal-welcome">
                    {t('c2.sessions.terminalWelcome', null, "CyberStrikeAI C2 Terminal — Enter to run; ↑↓ history; Ctrl+L clear; Ctrl+C cancel input")}
                </div>
                {entries.map(entry => (
                    <pre key={entry.id} className={`c2-terminal-line kind-${entry.kind}`}>
                        {entry.kind === 'cmd' ? `$ ${entry.text}` : entry.text}
                    </pre>
                ))}
            </div>
            <div className="c2-terminal-input">
                <Input
                    value={command}
                    onChange={value => {
                        setCommand(value);
                        if (historyIndexRef.current === -1) draftRef.current = value;
                    }}
                    onKeyDown={handleKeyDown}
                    onEnterPress={() => (running ? toastWarning(t('c2.sessions.termWaitFinish', null, "Please wait for the current command to finish")) : run())}
                    placeholder={t('c2.sessions.commandPlaceholder', null, "Enter a command and press Enter to send")}
                    disabled={running || !canWrite}
                    prefix="$"
                />
                <Button theme="solid" type="primary" icon={<IconSend />} loading={running} disabled={!canWrite} onClick={() => run()}>
                    {t('c2.sessions.execute', null, "Execute Command")}
                </Button>
            </div>
        </div>
    );
}
