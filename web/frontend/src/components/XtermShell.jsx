/**
 * 共享 xterm.js 终端组件与底层装配工具：
 * 1. createManagedXterm：统一主题、FitAddon、ResizeObserver 与滚动条显隐，供真 PTY WebSocket 终端与行缓冲终端复用。
 * 2. XtermLineShell：内联提示符（$ ）交互式行缓冲终端，带类 Readline 行编辑、多行粘贴逐条入队执行、跨会话回显/历史内存缓存，供 C2 会话终端与 WebShell 虚拟终端共用。
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { translate } from '../lib/messages.js';
import { toastError, toastSuccess, toastWarning } from './ui';
import './xterm-shell.css';

export const XTERM_DARK_THEME = {
    background: '#0d1117',
    foreground: '#e6edf3',
    cursor: '#58a6ff',
    cursorAccent: '#0d1117',
    selectionBackground: 'rgba(88, 166, 255, 0.3)',
    black: '#484f58',
    red: '#ff7b72',
    green: '#3fb950',
    yellow: '#d29922',
    blue: '#58a6ff',
    magenta: '#bc8cff',
    cyan: '#39c5cf',
    white: '#e6edf3',
    brightBlack: '#6e7681',
    brightRed: '#ffa198',
    brightGreen: '#56d364',
    brightYellow: '#e3b341',
    brightBlue: '#79c0ff',
    brightMagenta: '#d2a8ff',
    brightCyan: '#56d4dd',
    brightWhite: '#f0f6fc'
};

const MAX_CACHE_LINES = 300;
const MAX_HISTORY_ITEMS = 200;
const lineShellCache = new Map();

function ensureSessionCache(key) {
    if (!lineShellCache.has(key)) {
        lineShellCache.set(key, {
            initialized: false,
            lines: [],
            history: []
        });
    }
    return lineShellCache.get(key);
}

function appendCachedLines(key, rawText) {
    if (!key || !rawText) return;
    const entry = ensureSessionCache(key);
    entry.initialized = true;
    const normalized = String(rawText).replace(/\r\n/g, '\n').replace(/\r/g, '\n');
    const parts = normalized.split('\n');
    if (parts[parts.length - 1] === '') parts.pop();
    for (const part of parts) {
        entry.lines.push(part);
    }
    if (entry.lines.length > MAX_CACHE_LINES) {
        entry.lines.splice(0, entry.lines.length - MAX_CACHE_LINES);
    }
}

function resetCachedLines(key) {
    if (!key) return;
    const entry = ensureSessionCache(key);
    entry.initialized = true;
    entry.lines = [];
}

function pushCachedHistory(key, command) {
    if (!key || !command) return;
    const entry = ensureSessionCache(key);
    if (!entry.history.length || entry.history[entry.history.length - 1] !== command) {
        entry.history.push(command);
        if (entry.history.length > MAX_HISTORY_ITEMS) entry.history.shift();
    }
}

/** 估算终端列宽（CJK 全角字符计 2 列），保障行内编辑光标回退列数准确。 */
function charColumns(ch) {
    const code = ch.codePointAt(0) || 0;
    if (
        code >= 0x1100 && (
            code <= 0x115f ||
            code === 0x2329 ||
            code === 0x232a ||
            (code >= 0x2e80 && code <= 0xa4cf && code !== 0x303f) ||
            (code >= 0xac00 && code <= 0xd7a3) ||
            (code >= 0xf900 && code <= 0xfaff) ||
            (code >= 0xfe10 && code <= 0xfe19) ||
            (code >= 0xfe30 && code <= 0xfe6f) ||
            (code >= 0xff00 && code <= 0xff60) ||
            (code >= 0xffe0 && code <= 0xffe6) ||
            (code >= 0x20000 && code <= 0x3fffd)
        )
    ) {
        return 2;
    }
    return 1;
}

function stringColumns(text) {
    let cols = 0;
    for (const ch of String(text || '')) cols += charColumns(ch);
    return cols;
}

export function serializePlainBuffer(term) {
    if (!term?.buffer?.active) return '';
    const buf = term.buffer.active;
    const lines = [];
    const end = buf.baseY + term.rows;
    for (let i = 0; i < end; i += 1) {
        const line = buf.getLine(i);
        if (line) lines.push(line.translateToString(true));
    }
    while (lines.length && !lines[lines.length - 1].trim()) lines.pop();
    return lines.join('\n');
}

/**
 * 在指定 DOM 容器中挂载带 FitAddon、滚动条自动淡出和 ResizeObserver 的 xterm 实例。
 */
export function createManagedXterm(container, options = {}) {
    const {
        cursorStyle = 'block',
        fontSize = 13.5,
        lineHeight = 1.28,
        scrollback = 5000,
        onFit
    } = options;

    const term = new Terminal({
        cursorBlink: true,
        cursorStyle,
        fontSize,
        fontFamily: 'Menlo, Monaco, "Courier New", "PingFang SC", "Microsoft YaHei", monospace',
        lineHeight,
        scrollback,
        convertEol: false,
        theme: XTERM_DARK_THEME
    });

    const fitAddon = new FitAddon();
    term.loadAddon(fitAddon);
    container.innerHTML = '';
    term.open(container);

    const fit = () => {
        if (!container.isConnected) return;
        const rect = container.getBoundingClientRect();
        if (rect.width < 20 || rect.height < 20) return;
        try {
            fitAddon.fit();
            onFit?.(term);
        } catch {
            // 容器隐藏或尺寸瞬态抖动时忽略单次 fit 异常
        }
    };

    let hideTimer = null;
    const showScrollbar = () => {
        container.classList.add('is-scrollbar-visible');
        if (hideTimer) clearTimeout(hideTimer);
        hideTimer = setTimeout(() => {
            container.classList.remove('is-scrollbar-visible');
            hideTimer = null;
        }, 900);
    };

    const viewport = container.querySelector('.xterm-viewport');
    if (viewport) viewport.addEventListener('scroll', showScrollbar, { passive: true });
    container.addEventListener('wheel', showScrollbar, { passive: true });
    container.addEventListener('touchmove', showScrollbar, { passive: true });

    let resizeTimer = null;
    const resizeObserver = typeof ResizeObserver !== 'undefined'
        ? new ResizeObserver(() => {
            if (resizeTimer) clearTimeout(resizeTimer);
            resizeTimer = setTimeout(fit, 40);
        })
        : null;
    resizeObserver?.observe(container);

    let fitFrame1 = 0;
    let fitFrame2 = 0;
    fit();
    fitFrame1 = requestAnimationFrame(() => {
        fitFrame2 = requestAnimationFrame(fit);
    });

    const dispose = () => {
        if (hideTimer) clearTimeout(hideTimer);
        if (resizeTimer) clearTimeout(resizeTimer);
        if (fitFrame1) cancelAnimationFrame(fitFrame1);
        if (fitFrame2) cancelAnimationFrame(fitFrame2);
        resizeObserver?.disconnect();
        if (viewport) viewport.removeEventListener('scroll', showScrollbar);
        container.removeEventListener('wheel', showScrollbar);
        container.removeEventListener('touchmove', showScrollbar);
        try { term.element?.remove(); } catch { /* ignore */ }
        // 延后一个宏任务销毁 xterm 实例，确保 term.open 内部排队的 Viewport.syncScrollArea 先安全执行完
        setTimeout(() => {
            try { term.dispose(); } catch { /* ignore */ }
        }, 0);
    };

    return { term, fitAddon, fit, dispose };
}

export default function XtermLineShell({
    cacheKey,
    active = true,
    canWrite = true,
    prompt = '$ ',
    cursorStyle = 'block',
    welcomeText = '',
    clearedText = '',
    seedHistory = null,
    labels = {},
    onExecute,
    canCancel = false,
    onCancel = null,
    externalRun = null,
    className = '',
    containerClassName = '',
    containerTitle = ''
}) {
    const containerRef = useRef(null);
    const managedRef = useRef(null);
    const busyRef = useRef(false);
    const queueRef = useRef([]);
    const lineRef = useRef({ chars: [], cursor: 0, historyIndex: -1, draft: '' });
    const aliveRef = useRef(true);
    const latestRef = useRef({ canWrite, labels, onExecute, prompt, clearedText, welcomeText });
    const runCommandRef = useRef(null);
    const lastExternalIdRef = useRef('');
    const lastDenyToastAtRef = useRef(0);

    const [statusKind, setStatusKind] = useState('ready'); // ready | running | error | timeout

    useEffect(() => {
        latestRef.current = { canWrite, labels, onExecute, prompt, clearedText, welcomeText };
    }, [canWrite, labels, onExecute, prompt, clearedText, welcomeText]);

    useEffect(() => {
        if (!cacheKey || !Array.isArray(seedHistory) || !seedHistory.length) return;
        const entry = ensureSessionCache(cacheKey);
        if (!entry.history.length) {
            for (const item of seedHistory) {
                const cmd = typeof item === 'string' ? item.trim() : String(item?.command || '').trim();
                if (cmd) pushCachedHistory(cacheKey, cmd);
            }
        }
    }, [cacheKey, seedHistory]);

    const clearScreen = useCallback((fromButton = false) => {
        const managed = managedRef.current;
        if (!managed?.term) return;
        const { term } = managed;
        const { prompt: curPrompt, clearedText: curCleared } = latestRef.current;
        queueRef.current = [];
        lineRef.current = { chars: [], cursor: 0, historyIndex: -1, draft: '' };
        resetCachedLines(cacheKey);
        term.reset();
        if (fromButton && curCleared) {
            const msg = `\x1b[36m${curCleared}\x1b[0m`;
            term.writeln(msg);
            appendCachedLines(cacheKey, `${msg}\n`);
        }
        if (!busyRef.current) {
            term.write(curPrompt);
        }
        term.scrollToBottom();
        term.focus();
    }, [cacheKey]);

    const copyOutput = useCallback(async () => {
        const managed = managedRef.current;
        if (!managed?.term) return;
        const { term } = managed;
        const { labels: curLabels } = latestRef.current;
        const selected = term.getSelection();
        const text = selected || serializePlainBuffer(term);
        if (!text || !text.trim()) {
            toastWarning(curLabels.noSelection || translate('c2.sessions.termNoSelection', null, '未选中文本'));
            return;
        }
        try {
            await navigator.clipboard.writeText(text);
            toastSuccess(curLabels.copied || translate('common.copied', null, '已复制'));
        } catch (err) {
            toastError(err, curLabels.copyFailed);
        }
    }, []);

    useEffect(() => {
        aliveRef.current = true;
        const container = containerRef.current;
        if (!container) return undefined;

        let teardown = null;
        // 延后至宏任务挂载 xterm，避免 React StrictMode 同步卸载-重挂载触发冗余实例初始化
        const mountTimer = setTimeout(() => {
            if (!aliveRef.current || !container.isConnected) return;

            const managed = createManagedXterm(container, { cursorStyle });
            managedRef.current = managed;
            const { term, fit } = managed;

        busyRef.current = false;
        queueRef.current = [];
        lineRef.current = { chars: [], cursor: 0, historyIndex: -1, draft: '' };
        setStatusKind('ready');

        const sessionEntry = ensureSessionCache(cacheKey);
        if (sessionEntry.initialized) {
            if (sessionEntry.lines.length > 0) {
                term.write(`${sessionEntry.lines.join('\r\n')}\r\n`);
            }
        } else {
            sessionEntry.initialized = true;
            if (latestRef.current.welcomeText) {
                const welcome = `\x1b[36m${latestRef.current.welcomeText}\x1b[0m`;
                term.writeln(welcome);
                appendCachedLines(cacheKey, `${welcome}\n`);
            }
        }
        term.write(latestRef.current.prompt);
        term.scrollToBottom();

        const redrawInputLine = () => {
            const curPrompt = latestRef.current.prompt;
            const joined = lineRef.current.chars.join('');
            term.write(`\x1b[2K\r${curPrompt}${joined}`);
            const tailChars = lineRef.current.chars.slice(lineRef.current.cursor).join('');
            const tailCols = stringColumns(tailChars);
            if (tailCols > 0) term.write(`\x1b[${tailCols}D`);
        };

        const resetInputLine = () => {
            lineRef.current = { chars: [], cursor: 0, historyIndex: -1, draft: '' };
            term.write(`\x1b[2K\r${latestRef.current.prompt}`);
        };

        const warnReadOnly = () => {
            const now = Date.now();
            if (now - lastDenyToastAtRef.current > 1500) {
                lastDenyToastAtRef.current = now;
                toastWarning(latestRef.current.labels.writeRequired || translate('c2.sessions.writeRequired', null, '当前账号没有下发任务的权限'));
            }
        };

        const writeFormattedBlock = (targetKey, rawText, ansiPrefix = '') => {
            if (rawText === undefined || rawText === null || rawText === '') return;
            const normalized = String(rawText).replace(/\r\n/g, '\n').replace(/\r/g, '\n');
            const lines = normalized.split('\n');
            if (lines.length > 1 && lines[lines.length - 1] === '') lines.pop();
            const suffix = ansiPrefix ? '\x1b[0m' : '';
            for (const line of lines) {
                const formatted = `${ansiPrefix}${line}${suffix}`;
                appendCachedLines(targetKey, `${formatted}\n`);
                if (aliveRef.current && cacheKey === targetKey) {
                    term.writeln(formatted);
                }
            }
            if (aliveRef.current && cacheKey === targetKey) {
                term.scrollToBottom();
            }
        };

        const finishCommand = (targetKey, nextStatus = 'ready') => {
            if (aliveRef.current && cacheKey === targetKey && queueRef.current.length > 0) {
                const nextCmd = queueRef.current.shift();
                executeCommand(nextCmd, { echoCommand: true });
                return;
            }
            busyRef.current = false;
            if (aliveRef.current && cacheKey === targetKey) {
                setStatusKind(nextStatus);
                const joined = lineRef.current.chars.join('');
                term.write(`${latestRef.current.prompt}${joined}`);
                const tailCols = stringColumns(lineRef.current.chars.slice(lineRef.current.cursor).join(''));
                if (tailCols > 0) term.write(`\x1b[${tailCols}D`);
                term.scrollToBottom();
            }
        };

        const executeCommand = async (rawCmd, { echoCommand = false } = {}) => {
            const cmd = String(rawCmd || '').trim();
            const curPrompt = latestRef.current.prompt;
            if (!cmd) {
                if (aliveRef.current) term.write(curPrompt);
                return;
            }
            if (!latestRef.current.canWrite) {
                warnReadOnly();
                if (aliveRef.current) term.write(curPrompt);
                return;
            }
            if (busyRef.current) {
                queueRef.current.push(cmd);
                const queuedMsg = latestRef.current.labels.queued || translate('c2.sessions.termQueued', null, '[上一条命令仍在执行，已加入队列]');
                writeFormattedBlock(cacheKey, queuedMsg, '\x1b[33m');
                return;
            }

            if (echoCommand && aliveRef.current) {
                term.writeln(`${curPrompt}${cmd}`);
            }
            appendCachedLines(cacheKey, `${curPrompt}${cmd}\n`);
            pushCachedHistory(cacheKey, cmd);

            busyRef.current = true;
            setStatusKind('running');
            const targetKey = cacheKey;

            try {
                const result = await latestRef.current.onExecute?.(cmd, {
                    writeLine: text => writeFormattedBlock(targetKey, text, ''),
                    writeWarn: text => writeFormattedBlock(targetKey, text, '\x1b[33m'),
                    writeError: text => writeFormattedBlock(targetKey, text, '\x1b[31m')
                });
                const status = result?.status === 'err'
                    ? 'error'
                    : result?.status === 'timeout'
                        ? 'timeout'
                        : 'ready';
                finishCommand(targetKey, status);
            } catch (error) {
                writeFormattedBlock(targetKey, error?.message || latestRef.current.labels.error || translate('c2.sessions.termStatusErr', null, '执行失败'), '\x1b[31m');
                finishCommand(targetKey, 'error');
            }
        };

        runCommandRef.current = cmd => {
            if (!cmd) return;
            if (busyRef.current) {
                queueRef.current.push(cmd);
                writeFormattedBlock(cacheKey, latestRef.current.labels.queued || translate('c2.sessions.termQueued', null, '[上一条命令仍在执行，已加入队列]'), '\x1b[33m');
                return;
            }
            // 先清除当前未提交的提示符行，再打印外部触发的命令并执行
            lineRef.current = { chars: [], cursor: 0, historyIndex: -1, draft: '' };
            term.write('\x1b[2K\r');
            executeCommand(cmd, { echoCommand: true });
        };

        const insertPlainText = text => {
            const safe = String(text).replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]/g, '');
            if (!safe) return;
            const spread = Array.from(safe);
            const state = lineRef.current;
            const atEnd = state.cursor === state.chars.length;
            state.chars.splice(state.cursor, 0, ...spread);
            state.cursor += spread.length;
            state.historyIndex = -1;
            if (atEnd) term.write(safe);
            else redrawInputLine();
        };

        const deleteWordBeforeCursor = () => {
            const state = lineRef.current;
            if (state.cursor === 0) return;
            let start = state.cursor;
            while (start > 0 && /\s/.test(state.chars[start - 1])) start -= 1;
            while (start > 0 && !/\s/.test(state.chars[start - 1])) start -= 1;
            state.chars.splice(start, state.cursor - start);
            state.cursor = start;
            redrawInputLine();
        };

        const moveWordLeft = () => {
            const state = lineRef.current;
            if (state.cursor === 0) return;
            let pos = state.cursor;
            while (pos > 0 && /\s/.test(state.chars[pos - 1])) pos -= 1;
            while (pos > 0 && !/\s/.test(state.chars[pos - 1])) pos -= 1;
            if (pos !== state.cursor) {
                state.cursor = pos;
                redrawInputLine();
            }
        };

        const moveWordRight = () => {
            const state = lineRef.current;
            if (state.cursor >= state.chars.length) return;
            let pos = state.cursor;
            while (pos < state.chars.length && /\s/.test(state.chars[pos])) pos += 1;
            while (pos < state.chars.length && !/\s/.test(state.chars[pos])) pos += 1;
            if (pos !== state.cursor) {
                state.cursor = pos;
                redrawInputLine();
            }
        };

        const showHistoryEntry = value => {
            const chars = Array.from(value || '');
            lineRef.current.chars = chars;
            lineRef.current.cursor = chars.length;
            redrawInputLine();
        };

        const submitCurrentLine = () => {
            const rawLine = lineRef.current.chars.join('');
            const cmd = rawLine.trim();
            if (busyRef.current && !cmd) {
                term.writeln('');
                term.writeln(`\x1b[33m${latestRef.current.labels.waitFinish || translate('c2.sessions.termWaitFinish', null, '请等待当前命令执行完成')}\x1b[0m`);
                redrawInputLine();
                return;
            }
            term.writeln('');
            lineRef.current = { chars: [], cursor: 0, historyIndex: -1, draft: '' };
            if (!cmd) {
                term.write(latestRef.current.prompt);
                term.scrollToBottom();
                return;
            }
            executeCommand(cmd, { echoCommand: false });
        };

        let lastPasteAt = 0;
        let lastPasteText = '';
        const handlePasteText = text => {
            if (!latestRef.current.canWrite) {
                warnReadOnly();
                return;
            }
            const now = Date.now();
            if (text === lastPasteText && now - lastPasteAt < 80) return;
            lastPasteAt = now;
            lastPasteText = text;

            const normalized = String(text).replace(/\r\n/g, '\n').replace(/\r/g, '\n');
            if (!normalized.includes('\n')) {
                insertPlainText(normalized);
                return;
            }
            const endsWithNewline = normalized.endsWith('\n');
            const parts = normalized.split('\n');
            const tail = parts.pop() || '';
            for (const part of parts) {
                insertPlainText(part);
                submitCurrentLine();
            }
            if (tail) insertPlainText(tail);
            else if (endsWithNewline && parts.length === 0) submitCurrentLine();
        };

        const dataSub = term.onData(data => {
            // Ctrl+L 清屏
            if (data === '\x0c') {
                clearScreen(false);
                return;
            }
            // Ctrl+C：有命令运行时提示中断信息，空闲时清空当前草稿行
            if (data === '\x03') {
                if (busyRef.current) {
                    const msg = `^C (${latestRef.current.labels.ctrlC || translate('c2.sessions.termCtrlC', null, '远程任务不可用 Ctrl+C 中断')})`;
                    term.writeln('');
                    writeFormattedBlock(cacheKey, msg, '\x1b[33m');
                    lineRef.current = { chars: [], cursor: 0, historyIndex: -1, draft: '' };
                } else {
                    resetInputLine();
                }
                return;
            }
            if (!latestRef.current.canWrite) {
                warnReadOnly();
                return;
            }
            // Ctrl+V 粘贴兜底
            if (data === '\x16') {
                navigator.clipboard?.readText?.().then(handlePasteText).catch(() => {});
                return;
            }
            // 多字符非转义序列输入（如输入法整词上屏或粘贴）
            if (data.length > 1 && !data.startsWith('\x1b')) {
                if (data.includes('\n') || data.includes('\r')) {
                    handlePasteText(data);
                } else {
                    insertPlainText(data);
                }
                return;
            }

            const state = lineRef.current;
            const history = ensureSessionCache(cacheKey).history;

            if (data === '\x1b[D' || data === '\x1bOD') {
                if (state.cursor > 0) {
                    state.cursor -= 1;
                    redrawInputLine();
                }
                return;
            }
            if (data === '\x1b[C' || data === '\x1bOC') {
                if (state.cursor < state.chars.length) {
                    state.cursor += 1;
                    redrawInputLine();
                }
                return;
            }
            if (data === '\x1b[1;3D' || data === '\x1bb') {
                moveWordLeft();
                return;
            }
            if (data === '\x1b[1;3C' || data === '\x1bf') {
                moveWordRight();
                return;
            }
            if (data === '\x1b[A' || data === '\x1bOA') {
                if (!history.length) return;
                if (state.historyIndex < 0) {
                    state.draft = state.chars.join('');
                    state.historyIndex = history.length - 1;
                } else {
                    state.historyIndex = Math.max(0, state.historyIndex - 1);
                }
                showHistoryEntry(history[state.historyIndex]);
                return;
            }
            if (data === '\x1b[B' || data === '\x1bOB') {
                if (state.historyIndex < 0) return;
                if (state.historyIndex < history.length - 1) {
                    state.historyIndex += 1;
                    showHistoryEntry(history[state.historyIndex]);
                } else {
                    state.historyIndex = -1;
                    showHistoryEntry(state.draft);
                }
                return;
            }
            if (data === '\x1b[H' || data === '\x1bOH' || data === '\x01') {
                if (state.cursor > 0) {
                    state.cursor = 0;
                    redrawInputLine();
                }
                return;
            }
            if (data === '\x1b[F' || data === '\x1bOF' || data === '\x05') {
                if (state.cursor < state.chars.length) {
                    state.cursor = state.chars.length;
                    redrawInputLine();
                }
                return;
            }
            if (data === '\x1b[3~') {
                if (state.cursor < state.chars.length) {
                    state.chars.splice(state.cursor, 1);
                    redrawInputLine();
                }
                return;
            }
            if (data === '\x15') {
                resetInputLine();
                return;
            }
            if (data === '\x0b') {
                state.chars.splice(state.cursor);
                redrawInputLine();
                return;
            }
            if (data === '\x17' || data === '\x1b\x7f') {
                deleteWordBeforeCursor();
                return;
            }

            const code = data.charCodeAt(0);
            if (code === 13 || code === 10) {
                submitCurrentLine();
            } else if (code === 127 || code === 8) {
                if (state.cursor > 0) {
                    state.chars.splice(state.cursor - 1, 1);
                    state.cursor -= 1;
                    redrawInputLine();
                }
            } else if (code >= 32) {
                insertPlainText(data);
            }
        });

        const onDomPaste = event => {
            const text = event.clipboardData?.getData('text');
            if (!text) return;
            event.preventDefault();
            handlePasteText(text);
        };
        term.element?.addEventListener('paste', onDomPaste);

        term.attachCustomKeyEventHandler(ev => {
            if (ev.type !== 'keydown') return true;
            if ((ev.ctrlKey || ev.metaKey) && !ev.shiftKey && ev.key.toLowerCase() === 'c') {
                if (term.hasSelection()) return true;
            }
            const isPaste = ((ev.ctrlKey || ev.metaKey) && !ev.shiftKey && !ev.altKey && ev.key.toLowerCase() === 'v')
                || (ev.shiftKey && ev.key === 'Insert');
            if (isPaste && navigator.clipboard?.readText) {
                ev.preventDefault();
                navigator.clipboard.readText().then(handlePasteText).catch(() => {});
                return false;
            }
            return true;
        });

        const focusTerm = () => term.focus();
        container.addEventListener('click', focusTerm);
        const focusFrame = requestAnimationFrame(() => {
            fit();
            term.focus();
        });

            teardown = () => {
                cancelAnimationFrame(focusFrame);
                runCommandRef.current = null;
                dataSub.dispose();
                term.element?.removeEventListener('paste', onDomPaste);
                container.removeEventListener('click', focusTerm);
                managed.dispose();
                managedRef.current = null;
            };
        }, 0);

        return () => {
            aliveRef.current = false;
            clearTimeout(mountTimer);
            teardown?.();
        };
    }, [cacheKey, cursorStyle, clearScreen]);

    useEffect(() => {
        if (!active) return;
        const frame = requestAnimationFrame(() => {
            managedRef.current?.fit();
            managedRef.current?.term?.focus();
        });
        return () => cancelAnimationFrame(frame);
    }, [active]);

    useEffect(() => {
        if (!externalRun?.id || externalRun.id === lastExternalIdRef.current) return undefined;
        if (runCommandRef.current) {
            lastExternalIdRef.current = externalRun.id;
            if (externalRun.command) runCommandRef.current(externalRun.command);
            return undefined;
        }
        // 若宏任务挂载尚未完成（如切回终端 Tab 的同一帧触发外部命令），下一宏任务自动补发
        const timer = setTimeout(() => {
            if (!aliveRef.current || externalRun.id === lastExternalIdRef.current) return;
            if (runCommandRef.current) {
                lastExternalIdRef.current = externalRun.id;
                if (externalRun.command) runCommandRef.current(externalRun.command);
            }
        }, 10);
        return () => clearTimeout(timer);
    }, [externalRun]);

    const statusText = statusKind === 'running'
        ? (labels.running || translate('c2.sessions.termStatusExec', null, '执行中…'))
        : statusKind === 'error'
            ? (labels.error || translate('c2.sessions.termStatusErr', null, '执行失败'))
            : statusKind === 'timeout'
                ? (labels.timeout || translate('c2.sessions.termStatusTimeout', null, '等待超时'))
                : (labels.ready || translate('c2.sessions.termStatusReady', null, '就绪'));

    return (
        <div className={`cs-xterm-shell ${className}`.trim()}>
            <div
                ref={containerRef}
                className={`cs-xterm-viewport-wrap ${containerClassName}`.trim()}
                title={containerTitle || undefined}
                tabIndex={-1}
            />
            <div className="cs-xterm-toolbar">
                <div className="cs-xterm-toolbar-actions">
                    <button type="button" className="cs-xterm-btn" onClick={() => clearScreen(true)}>
                        {labels.clear || translate('c2.sessions.clearTerminal', null, '清屏')}
                    </button>
                    <button type="button" className="cs-xterm-btn" onClick={copyOutput}>
                        {labels.copy || translate('common.copy', null, '复制')}
                    </button>
                    {statusKind === 'running' && canCancel && onCancel && (
                        <button type="button" className="cs-xterm-btn is-danger" onClick={onCancel}>
                            {labels.cancel || translate('c2.tasks.cancelBtn', null, '取消')}
                        </button>
                    )}
                </div>
                <span className={`cs-xterm-status is-${statusKind}`}>
                    {statusText}
                </span>
            </div>
        </div>
    );
}
