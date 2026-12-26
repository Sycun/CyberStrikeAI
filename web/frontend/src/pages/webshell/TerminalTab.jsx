/**
 * WebShell 虚拟终端：基于 xterm.js 的内联交互式控制台，按连接缓存终端缓冲区与历史命令。
 */
import { useCallback, useMemo } from 'react';
import { useT } from '../../lib/i18n';
import { toastError } from '../../components/ui';
import XtermLineShell from '../../components/XtermShell';
import { execCommand } from './api';

export default function TerminalTab({ connection, active = true, canWrite, history = [], onRecordCommand, externalRun }) {
    const t = useT();

    const execute = useCallback(async (cmd, { writeLine, writeError }) => {
        onRecordCommand?.(cmd);
        try {
            const result = await execCommand({ connection, command: cmd });
            if (result?.output) writeLine(result.output);
            if (result?.error) writeError(result.error);
            if (!result?.ok && !result?.error) {
                writeError(t('webshell.execError', null, '执行失败'));
                return { status: 'err' };
            }
            return { status: result?.ok === false ? 'err' : 'ready' };
        } catch (error) {
            writeError(error?.message || t('webshell.execError', null, '执行失败'));
            toastError(error);
            return { status: 'err' };
        }
    }, [connection, onRecordCommand, t]);

    const labels = useMemo(() => ({
        ready: t('webshell.terminalIdle', null, '空闲'),
        running: t('webshell.terminalRunning', null, '执行中'),
        error: t('webshell.execError', null, '执行失败'),
        clear: t('webshell.clearScreen', null, '清屏'),
        copy: t('webshell.copyTerminalLog', null, '复制日志'),
        waitFinish: t('webshell.waitFinish', null, '请等待当前命令执行完成'),
        queued: t('c2.sessions.termQueued', null, '[上一条命令仍在执行，已加入队列]'),
        ctrlC: t('c2.sessions.termCtrlC', null, '远程任务不可用 Ctrl+C 中断'),
        noSelection: t('c2.sessions.termNoSelection', null, '未选中文本'),
        copied: t('webshell.terminalCopyOk', null, '日志已复制'),
        copyFailed: t('webshell.terminalCopyFail', null, '复制失败'),
        writeRequired: t('webshell.webshellWriteRequired', null, '当前账号没有执行权限')
    }), [t]);

    return (
        <XtermLineShell
            cacheKey={`webshell:${connection.id}`}
            active={active}
            canWrite={canWrite}
            prompt="$ "
            cursorStyle="underline"
            welcomeText={t('webshell.terminalWelcome', null, 'WebShell 虚拟终端 — 输入命令后按回车执行（Ctrl+L 清屏）')}
            seedHistory={history}
            labels={labels}
            onExecute={execute}
            externalRun={externalRun}
            className="webshell-terminal"
            containerClassName="webshell-terminal-container webshell-terminal-log"
        />
    );
}
