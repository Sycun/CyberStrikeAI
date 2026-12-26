/**
 * 系统设置 - 终端：基于 WebSocket (/api/terminal/ws) + 后端 PTY 的多标签真实交互式 Shell。
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { getAuthToken, readStoredAuth } from '../../../lib/http';
import { translate } from '../../../lib/messages.js';
import { useAuth } from '../../../lib/auth';
import { useT } from '../../../lib/i18n';
import { SectionCard, toastError, toastSuccess, toastWarning } from '../../../components/ui';
import { createManagedXterm, serializePlainBuffer } from '../../../components/XtermShell';
import { PermissionBanner } from './common';

function buildTerminalWsUrl() {
    const proto = window.location.protocol === 'https:' ? 'wss://' : 'ws://';
    const token = getAuthToken() || readStoredAuth()?.token || '';
    const base = `${proto}${window.location.host}/api/terminal/ws`;
    return token ? `${base}?token=${encodeURIComponent(token)}` : base;
}

function PtyTerminalPane({ tabId, visible, parentActive }) {
    const t = useT();
    const containerRef = useRef(null);
    const managedRef = useRef(null);
    const wsRef = useRef(null);
    const closingRef = useRef(false);
    const [connState, setConnState] = useState('connecting'); // connecting | open | closed

    const sendResize = useCallback(term => {
        const ws = wsRef.current;
        if (ws && ws.readyState === WebSocket.OPEN && term?.cols && term?.rows) {
            try {
                ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
            } catch {
                // 连接瞬态关闭时忽略
            }
        }
    }, []);

    useEffect(() => {
        const container = containerRef.current;
        if (!container) return undefined;
        closingRef.current = false;
        let teardown = null;

        // 延后一个宏任务建立 xterm 与 WebSocket，避免 React StrictMode 首次探测挂载在后端多拉起一个瞬态 PTY 进程
        const mountTimer = setTimeout(() => {
            if (closingRef.current || !container.isConnected) return;

            const managed = createManagedXterm(container, {
                cursorStyle: 'bar',
                fontSize: 13,
                lineHeight: 1.25,
                scrollback: 2000,
                onFit: sendResize
            });
            managedRef.current = managed;
            const { term, fit } = managed;

            const welcome = translate('settingsTerminal.welcomeLine', null, 'CyberStrikeAI 终端 - 真实 Shell 会话，直接输入命令；Ctrl+L 清屏');
            term.writeln(`\x1b[36m${welcome}\x1b[0m`);

            const writeChunk = chunk => {
                if (!chunk || closingRef.current) return;
                term.write(chunk, () => {
                    try { term.scrollToBottom(); } catch { /* ignore */ }
                });
            };

            const ensureSocket = () => {
                const existing = wsRef.current;
                if (existing && (existing.readyState === WebSocket.OPEN || existing.readyState === WebSocket.CONNECTING)) {
                    return existing;
                }
                let ws;
                try {
                    setConnState('connecting');
                    ws = new WebSocket(buildTerminalWsUrl());
                    ws.binaryType = 'arraybuffer';
                } catch (err) {
                    const msg = translate('settingsTerminal.connectFailed', { msg: String(err?.message || err) }, '[无法连接终端服务: {{msg}}]');
                    term.writeln(`\r\n\x1b[31m${msg}\x1b[0m`);
                    setConnState('closed');
                    return null;
                }
                wsRef.current = ws;
                const decoder = new TextDecoder('utf-8');

                ws.onopen = () => {
                    if (closingRef.current) return;
                    setConnState('open');
                    fit();
                    sendResize(term);
                    term.focus();
                };

                ws.onmessage = event => {
                    if (closingRef.current) return;
                    setConnState('open');
                    if (event.data instanceof ArrayBuffer) {
                        writeChunk(decoder.decode(event.data, { stream: true }));
                    } else if (event.data instanceof Blob) {
                        event.data.arrayBuffer().then(buf => {
                            if (!closingRef.current) writeChunk(decoder.decode(buf, { stream: true }));
                        }).catch(() => {});
                    } else if (typeof event.data === 'string') {
                        writeChunk(event.data);
                    }
                };

                ws.onerror = () => {
                    if (closingRef.current) return;
                    setConnState('closed');
                    const msg = translate('settingsTerminal.connectionError', null, '[终端连接出错]');
                    term.writeln(`\r\n\x1b[31m${msg}\x1b[0m`);
                };

                ws.onclose = () => {
                    if (closingRef.current) return;
                    setConnState('closed');
                    const tail = decoder.decode();
                    if (tail) writeChunk(tail);
                    const msg = translate('settingsTerminal.sessionClosed', null, '[会话已关闭]');
                    term.writeln(`\r\n\x1b[2m${msg}\x1b[0m`);
                };

                return ws;
            };

            const sendToPty = payload => {
                const ws = ensureSocket();
                if (ws && ws.readyState === WebSocket.OPEN) {
                    try { ws.send(payload); } catch { /* ignore */ }
                }
            };

            const dataSub = term.onData(data => {
                if (data === '\x0c') {
                    term.clear();
                    sendToPty(data);
                    return;
                }
                sendToPty(data);
            });

            const resizeSub = term.onResize(() => sendResize(term));

            term.attachCustomKeyEventHandler(ev => {
                if (ev.type !== 'keydown') return true;
                if ((ev.ctrlKey || ev.metaKey) && !ev.shiftKey && ev.key.toLowerCase() === 'c' && term.hasSelection()) {
                    return true;
                }
                const isPaste = ((ev.ctrlKey || ev.metaKey) && !ev.shiftKey && !ev.altKey && ev.key.toLowerCase() === 'v')
                    || (ev.shiftKey && ev.key === 'Insert');
                if (isPaste && navigator.clipboard?.readText) {
                    ev.preventDefault();
                    navigator.clipboard.readText().then(text => {
                        if (text) sendToPty(text);
                    }).catch(() => {});
                    return false;
                }
                return true;
            });

            const focusTerm = () => term.focus();
            container.addEventListener('click', focusTerm);
            ensureSocket();

            teardown = () => {
                dataSub.dispose();
                resizeSub.dispose();
                container.removeEventListener('click', focusTerm);
                if (wsRef.current) {
                    try { wsRef.current.close(); } catch { /* ignore */ }
                    wsRef.current = null;
                }
                managed.dispose();
                managedRef.current = null;
            };
        }, 0);

        return () => {
            closingRef.current = true;
            clearTimeout(mountTimer);
            teardown?.();
        };
    }, [tabId, sendResize]);

    useEffect(() => {
        if (!visible || !parentActive) return undefined;
        const frame = requestAnimationFrame(() => {
            managedRef.current?.fit();
            managedRef.current?.term?.focus();
        });
        return () => cancelAnimationFrame(frame);
    }, [visible, parentActive]);

    const clearPane = () => {
        const term = managedRef.current?.term;
        if (!term) return;
        term.clear();
        const ws = wsRef.current;
        if (ws && ws.readyState === WebSocket.OPEN) {
            try { ws.send('\x0c'); } catch { /* ignore */ }
        }
        term.focus();
    };

    const copyPane = async () => {
        const term = managedRef.current?.term;
        if (!term) return;
        const text = term.getSelection() || serializePlainBuffer(term);
        if (!text || !text.trim()) {
            toastWarning(t('c2.sessions.termNoSelection', null, '未选中文本'));
            return;
        }
        try {
            await navigator.clipboard.writeText(text);
            toastSuccess(t('common.copied', null, '已复制'));
        } catch (err) {
            toastError(err);
        }
    };

    return (
        <div
            className="settings-terminal-pane"
            data-tab-id={tabId}
            style={{ display: visible ? 'flex' : 'none' }}
        >
            <div
                ref={containerRef}
                className="cs-xterm-viewport-wrap settings-terminal-viewport"
                title={t('settingsTerminal.containerClickTitle', null, '点击此处后输入命令')}
                tabIndex={-1}
            />
            <div className="cs-xterm-toolbar">
                <div className="cs-xterm-toolbar-actions">
                    <button type="button" className="cs-xterm-btn" onClick={clearPane}>
                        {t('c2.sessions.clearTerminal', null, '清屏')}
                    </button>
                    <button type="button" className="cs-xterm-btn" onClick={copyPane}>
                        {t('common.copy', null, '复制')}
                    </button>
                </div>
                <span className={`cs-xterm-status ${connState === 'closed' ? 'is-timeout' : ''}`.trim()}>
                    {connState === 'closed'
                        ? t('settingsTerminal.sessionClosed', null, '[会话已关闭]')
                        : t('c2.sessions.termStatusReady', null, '就绪')}
                </span>
            </div>
        </div>
    );
}

export default function TerminalSection({ active = true }) {
    const t = useT();
    const { hasPermission } = useAuth();
    const canExecute = hasPermission('terminal:execute');

    const nextIdRef = useRef(2);
    const [tabs, setTabs] = useState([{ id: 1 }]);
    const [activeId, setActiveId] = useState(1);

    if (!canExecute) return <PermissionBanner permission="terminal:execute" />;

    const addTab = () => {
        const id = nextIdRef.current;
        nextIdRef.current += 1;
        setTabs(current => [...current, { id }]);
        setActiveId(id);
    };

    const closeTab = (event, id) => {
        event.stopPropagation();
        setTabs(current => {
            if (current.length <= 1) return current;
            const idx = current.findIndex(item => item.id === id);
            const next = current.filter(item => item.id !== id);
            if (id === activeId && next.length > 0) {
                const fallbackIdx = Math.min(idx, next.length - 1);
                setActiveId(next[Math.max(0, fallbackIdx)].id);
            }
            return next;
        });
    };

    return (
        <SectionCard
            title={t('settingsTerminal.title', null, '终端')}
            description={t('settingsTerminal.description', null, '在服务器上执行命令，便于运维与调试。命令在服务端执行，请勿执行敏感或破坏性操作。')}
        >
            <div className="cs-xterm-shell settings-terminal-shell">
                <div className="settings-terminal-tabbar" role="tablist">
                    {tabs.map(tab => {
                        const isActive = tab.id === activeId;
                        const labelText = t('settingsTerminal.terminalTab', { n: tab.id }, '终端 {{n}}');
                        return (
                            <div
                                key={tab.id}
                                role="tab"
                                tabIndex={0}
                                aria-selected={isActive}
                                className={`settings-terminal-tab ${isActive ? 'is-active' : ''}`}
                                onClick={() => setActiveId(tab.id)}
                                onKeyDown={event => {
                                    if (event.key === 'Enter' || event.key === ' ') {
                                        event.preventDefault();
                                        setActiveId(tab.id);
                                    }
                                }}
                            >
                                <span className="settings-terminal-tab-label">{labelText}</span>
                                {tabs.length > 1 && (
                                    <button
                                        type="button"
                                        className="settings-terminal-tab-close"
                                        title={t('settingsTerminal.closeTabTitle', null, '关闭')}
                                        aria-label={`${t('settingsTerminal.closeTabTitle', null, '关闭')} ${labelText}`}
                                        onClick={event => closeTab(event, tab.id)}
                                    >
                                        {t('settingsTerminal.close', null, '×')}
                                    </button>
                                )}
                            </div>
                        );
                    })}
                    <button
                        type="button"
                        className="settings-terminal-tab-add"
                        title={t('settingsTerminal.newTerminal', null, '+')}
                        aria-label={t('settingsTerminal.newTerminal', null, '+')}
                        onClick={addTab}
                    >
                        {t('settingsTerminal.newTerminal', null, '+')}
                    </button>
                </div>

                {tabs.map(tab => (
                    <PtyTerminalPane
                        key={tab.id}
                        tabId={tab.id}
                        visible={tab.id === activeId}
                        parentActive={active}
                    />
                ))}
            </div>
        </SectionCard>
    );
}
