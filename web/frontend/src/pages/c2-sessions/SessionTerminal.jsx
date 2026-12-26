/**
 * C2 会话终端：基于 xterm.js 的内联交互式控制台，下发 shell 任务并轮询结果回显。
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useT } from '../../lib/i18n';
import { toastError, toastSuccess } from '../../components/ui';
import XtermLineShell from '../../components/XtermShell';
import * as c2 from './components/c2-api';

const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));

export default function SessionTerminal({ session, active = true, canWrite, onTaskCreated }) {
    const t = useT();
    const [currentTaskId, setCurrentTaskId] = useState('');
    const aliveRef = useRef(true);

    useEffect(() => {
        aliveRef.current = true;
        return () => { aliveRef.current = false; };
    }, []);

    const waitResult = useCallback(async taskId => {
        let delay = 500;
        for (let attempt = 0; attempt < 60; attempt += 1) {
            if (!aliveRef.current) return null;
            const payload = await c2.getTask(taskId);
            const task = payload?.task;
            if (!task) return null;
            if (['success', 'failed', 'cancelled'].includes(task.status)) return task;
            await sleep(delay);
            delay = Math.min(Math.round(delay * 1.45), 5000);
        }
        return null;
    }, []);

    const execute = useCallback(async (cmd, { writeLine, writeWarn, writeError }) => {
        if (!session?.id) {
            writeError(t('c2.sessions.termNoSession', null, '未选择会话'));
            return { status: 'err' };
        }
        try {
            const created = await c2.createSessionTask(session.id, {
                task_type: 'shell',
                payload: { command: cmd, timeout_seconds: 60 }
            });
            const taskId = created?.task?.id;
            if (!taskId) {
                writeError(t('c2.sessions.termNoSession', null, '下发失败：未返回任务 ID'));
                return { status: 'err' };
            }
            if (aliveRef.current) setCurrentTaskId(taskId);
            onTaskCreated?.();
            const task = await waitResult(taskId);
            if (!task) {
                writeWarn(t('c2.sessions.termWaitTimeout', null, '[等待结果超时]'));
                return { status: 'timeout' };
            }
            if (task.resultText) {
                if (task.status === 'success') writeLine(task.resultText);
                else writeWarn(task.resultText);
            }
            if (task.error) writeError(task.error);
            if (task.status === 'failed' && !task.resultText && !task.error) {
                writeError(t('c2.sessions.termStatusErr', null, '执行失败'));
            }
            if (task.status === 'cancelled') {
                writeWarn(t('c2.tasks.cancelled', null, '已取消'));
            }
            return { status: task.status === 'failed' ? 'err' : 'ready' };
        } catch (error) {
            writeError(error?.message || t('c2.sessions.termStatusErr', null, '执行失败'));
            toastError(error);
            return { status: 'err' };
        } finally {
            if (aliveRef.current) setCurrentTaskId('');
        }
    }, [session?.id, onTaskCreated, waitResult, t]);

    const cancel = useCallback(async () => {
        if (!currentTaskId) return;
        try {
            await c2.cancelTask(currentTaskId);
            toastSuccess(t('c2.tasks.toastCancelled', null, '任务已取消'));
        } catch (err) {
            toastError(err);
        }
    }, [currentTaskId, t]);

    const labels = useMemo(() => ({
        ready: t('c2.sessions.termStatusReady', null, '就绪'),
        running: t('c2.sessions.termStatusExec', null, '执行中…'),
        error: t('c2.sessions.termStatusErr', null, '执行失败'),
        timeout: t('c2.sessions.termStatusTimeout', null, '等待超时'),
        clear: t('c2.sessions.clearTerminal', null, '清屏'),
        copy: t('common.copy', null, '复制'),
        cancel: t('c2.tasks.cancelBtn', null, '取消'),
        waitFinish: t('c2.sessions.termWaitFinish', null, '请等待当前命令执行完成'),
        queued: t('c2.sessions.termQueued', null, '[上一条命令仍在执行，已加入队列]'),
        ctrlC: t('c2.sessions.termCtrlC', null, '远程任务不可用 Ctrl+C 中断'),
        noSelection: t('c2.sessions.termNoSelection', null, '未选中文本'),
        copied: t('common.copied', null, '已复制'),
        writeRequired: t('c2.sessions.writeRequired', null, '当前账号没有下发任务的权限')
    }), [t]);

    const isCurlBeacon = Boolean(session?.implantUuid && String(session.implantUuid).startsWith('curl_'));
    if (isCurlBeacon) {
        return (
            <div className="c2-terminal c2-terminal-curl-empty">
                <div className="c2-terminal-curl-icon" aria-hidden="true">📡</div>
                <div className="c2-terminal-curl-title">{t('c2.sessions.curlBeaconTitle', null, '轻量级 Curl 信标')}</div>
                <div className="c2-terminal-curl-body">{t('c2.sessions.curlBeaconBody', null, '此会话由 Curl Oneliner 建立，仅支持心跳保活和任务下发。')}</div>
            </div>
        );
    }

    return (
        <XtermLineShell
            cacheKey={`c2:${session.id}`}
            active={active}
            canWrite={canWrite}
            prompt="$ "
            cursorStyle="block"
            welcomeText={t('c2.sessions.terminalWelcome', null, 'CyberStrikeAI C2 终端 — 回车执行；↑↓ 历史；Ctrl+L 清屏；Ctrl+C 取消输入')}
            clearedText={t('c2.sessions.termCleared', null, '终端已清屏')}
            labels={labels}
            onExecute={execute}
            canCancel={Boolean(currentTaskId)}
            onCancel={cancel}
            className="c2-terminal"
            containerClassName="c2-terminal-container c2-terminal-log"
        />
    );
}
