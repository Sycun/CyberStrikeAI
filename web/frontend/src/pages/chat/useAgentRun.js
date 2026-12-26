/**
 * 单轮对话运行：SSE 事件归约、完成/错误/取消收尾、停止请求。
 * 页面只负责选择会话与展示，运行状态全部由这里的 ref + 受控节流刷出。
 */
import { useCallback, useRef, useState } from 'react';
import { ApiError, api, errorMessage, getStream, postStream } from '../../lib/http';
import { toastSuccess, toastWarning } from '../../components/ui';
import { FINAL_TASK_STATUSES } from './ActiveTasksBar';
import { PLAN_TOOL_NAMES, applyStreamEvent, createLiveState } from './stream';

const MAX_STREAM_RECONNECTS = 4;
const RECONNECT_BASE_DELAY_MS = 250;

function hasActiveConversationTask(payload, conversationId) {
    if (!conversationId || !Array.isArray(payload?.tasks)) return false;
    return payload.tasks.some(task =>
        task
        && task.conversationId === conversationId
        && !FINAL_TASK_STATUSES.has(String(task.status || '').toLowerCase())
    );
}

function isCompletedReplyPersisted(live, payload) {
    const messages = Array.isArray(payload?.messages) ? payload.messages : [];
    if (!messages.length) return false;
    if (live.messageId) {
        const match = messages.find(item => item && item.id === live.messageId);
        return Boolean(match && String(match.content || '').trim() && match.content !== '处理中...');
    }
    if (live.userMessageId) {
        const idx = messages.findIndex(item => item && item.id === live.userMessageId);
        if (idx >= 0) {
            return messages.slice(idx + 1).some(item =>
                item && item.role === 'assistant' && String(item.content || '').trim() && item.content !== '处理中...'
            );
        }
    }
    return false;
}

function isRunPersistedInPayload(live, payload) {
    if (!payload) return false;
    if (!live.error && !live.notice) return true;
    if (!live.messageId) return false;
    const messages = Array.isArray(payload.messages) ? payload.messages : [];
    const match = messages.find(item => item && item.id === live.messageId);
    if (!match) return false;
    if (String(match.content || '').trim()) return true;
    return Array.isArray(match.processDetails) && match.processDetails.some(detail =>
        detail && (detail.eventType === 'error' || detail.eventType === 'cancelled' || detail.eventType === 'timeout')
    );
}

export function useAgentRun({
    conversationRef,
    bindConversation,
    requestDetailReload,
    onTaskStarted,
    onSettled,
    onHitlEvent,
    onPlanTool,
    t
}) {
    const [live, setLive] = useState(null);
    const [sending, setSending] = useState(false);
    const [lastEvents, setLastEvents] = useState([]);

    const liveRef = useRef(null);
    const runRef = useRef(null);
    const flushTimer = useRef(null);
    const taskSyncTimer = useRef(null);

    const clearTaskSyncTimer = useCallback(() => {
        if (taskSyncTimer.current) {
            clearTimeout(taskSyncTimer.current);
            taskSyncTimer.current = null;
        }
    }, []);

    const flushLive = useCallback((immediate = false) => {
        const commit = () => {
            flushTimer.current = null;
            if (liveRef.current) setLive({ ...liveRef.current });
        };
        if (immediate) {
            if (flushTimer.current) {
                clearTimeout(flushTimer.current);
                flushTimer.current = null;
            }
            commit();
            return;
        }
        if (flushTimer.current) return;
        flushTimer.current = setTimeout(commit, 80);
    }, []);

    const clearReconnectTimer = useCallback(run => {
        if (run?.reconnectTimer) {
            clearTimeout(run.reconnectTimer);
            run.reconnectTimer = null;
        }
    }, []);

    const finishRun = useCallback(run => {
        if (!run || run.markedFinished || runRef.current !== run) return;
        run.markedFinished = true;
        clearReconnectTimer(run);
        clearTaskSyncTimer();
        if (run.live.status === 'streaming') {
            run.live.status = run.live.error ? 'error' : 'done';
            run.live.statusText = '';
            run.live.endedAt = Date.now();
        }
        flushLive(true);
        onSettled?.();
        setSending(false);
        setLastEvents(run.live.events.slice(-80));
        const activeId = run.live.conversationId || conversationRef.current;
        const hasUnpersistedFailure = Boolean((run.live.error || run.live.notice) && !run.live.userMessageId && !run.live.messageId);
        if (!activeId || hasUnpersistedFailure) {
            runRef.current = null;
            liveRef.current = null;
            if (!run.live.error && !run.live.notice) {
                setLive(null);
            }
            return;
        }
        Promise.resolve(requestDetailReload?.(activeId, { silent: true, force: true })).then(payload => {
            if (runRef.current !== run) return;
            runRef.current = null;
            liveRef.current = null;
            if (isRunPersistedInPayload(run.live, payload)) {
                setLive(null);
            }
        });
    }, [clearReconnectTimer, clearTaskSyncTimer, conversationRef, flushLive, onSettled, requestDetailReload]);

    const send = useCallback(({ message, attachments, mode, agentProfile, projectId, role, aiChannelId, reasoning, hitl, requireHumanApproval }) => {
        clearTaskSyncTimer();
        const run = {
            live: createLiveState({ conversationId: conversationRef.current }),
            markedFinished: false,
            stopRequested: false,
            streamOpened: false,
            reconnectAttempts: 0,
            reconnectTimer: null,
            abort: null
        };
        runRef.current = run;
        liveRef.current = run.live;
        setLive({ ...run.live });
        setSending(true);
        setLastEvents([]);
        taskSyncTimer.current = setTimeout(() => {
            taskSyncTimer.current = null;
            if (!run.markedFinished && runRef.current === run) onTaskStarted?.();
        }, 200);

        const streaming = mode !== 'single';
        const body = {
            message,
            conversationId: conversationRef.current || '',
            aiChannelId,
            reasoning,
            hitl,
            requireHumanApproval: requireHumanApproval || undefined
        };
        if (!conversationRef.current && projectId) body.projectId = projectId;
        if (role) body.role = role;
        if (streaming) {
            body.orchestration = mode;
            // 空字符串表示使用项目默认或该模式的默认编排器；未提供时沿用对话已保存的选择。
            if (typeof agentProfile === 'string') body.agentProfile = agentProfile;
        }
        if (Array.isArray(attachments) && attachments.length) {
            body.attachments = attachments.map(item => ({
                fileName: item.fileName,
                mimeType: item.mimeType || '',
                serverPath: item.serverPath
            }));
        }

        const markDisconnected = () => {
            if (run.markedFinished || runRef.current !== run) return;
            run.live.status = 'disconnected';
            run.live.statusText = '';
            run.live.endedAt = Date.now();
            if (!run.stopRequested) {
                run.live.notice = t('chat.streamEndedWithoutDone', null,
                    '连接提前结束，未收到任务完成信号。任务可能仍在后端执行。');
                toastWarning(run.live.notice);
            }
            finishRun(run);
        };

        const markStreamError = error => {
            if (run.markedFinished || runRef.current !== run) return;
            run.live.status = 'error';
            run.live.statusText = '';
            run.live.error = errorMessage(error, t('chat.streamFailed', null, '流式连接失败'));
            run.live.endedAt = Date.now();
            finishRun(run);
        };

        const createHandlers = ({ reconnected = false } = {}) => ({
            onOpen() {
                if (run.markedFinished || runRef.current !== run) return;
                run.streamOpened = true;
            },
            onEvent(event) {
                if (run.markedFinished || runRef.current !== run) return;
                run.streamOpened = true;
                const type = event?.type;
                if (type && type !== 'heartbeat') {
                    run.reconnectAttempts = 0;
                }
                applyStreamEvent(run.live, event);
                if (type === 'conversation' && event?.data?.conversationId) {
                    const bound = String(event.data.conversationId);
                    run.live.conversationId = bound;
                    if (conversationRef.current !== bound) bindConversation?.(bound);
                }
                if (type === 'hitl_interrupt' || type === 'hitl_resumed' || type === 'hitl_rejected') onHitlEvent?.();
                if ((type === 'tool_call' || type === 'tool_result')
                    && PLAN_TOOL_NAMES.has(String(event?.data?.toolName || '').toLowerCase())) {
                    onPlanTool?.();
                }
                if (type === 'done' || type === 'error' || type === 'cancelled') {
                    finishRun(run);
                    return;
                }
                flushLive();
            },
            onError(error) {
                if (run.markedFinished || runRef.current !== run) return;
                if (reconnected && error instanceof ApiError && error.status === 404) {
                    const activeId = String(run.live.conversationId || conversationRef.current || '').trim();
                    Promise.resolve(activeId ? requestDetailReload?.(activeId, { silent: true, force: true }) : null)
                        .then(payload => {
                            if (run.markedFinished || runRef.current !== run) return;
                            if (isCompletedReplyPersisted(run.live, payload)) {
                                finishRun(run);
                            } else {
                                markDisconnected();
                            }
                        });
                    return;
                }
                if (!run.streamOpened || (error instanceof ApiError && error.status >= 400 && error.status < 500)) {
                    markStreamError(error);
                    return;
                }
                tryReconnect(() => markStreamError(error));
            },
            onClose() {
                if (run.markedFinished || runRef.current !== run) return;
                if (run.stopRequested) {
                    markDisconnected();
                    return;
                }
                tryReconnect(markDisconnected);
            }
        });

        function tryReconnect(fallback) {
            if (run.markedFinished || runRef.current !== run || run.stopRequested) return;
            const activeId = String(run.live.conversationId || conversationRef.current || '').trim();
            if (!run.streamOpened || !activeId || run.reconnectAttempts >= MAX_STREAM_RECONNECTS) {
                fallback();
                return;
            }
            api.get('/agent-loop/tasks').then(payload => {
                if (run.markedFinished || runRef.current !== run || run.stopRequested) return;
                if (!hasActiveConversationTask(payload, activeId)) {
                    fallback();
                    return;
                }
                run.reconnectAttempts += 1;
                const delay = RECONNECT_BASE_DELAY_MS * Math.pow(2, run.reconnectAttempts - 1);
                clearReconnectTimer(run);
                run.reconnectTimer = setTimeout(() => {
                    run.reconnectTimer = null;
                    if (run.markedFinished || runRef.current !== run || run.stopRequested) return;
                    onHitlEvent?.();
                    onPlanTool?.();
                    run.abort = getStream('/agent-loop/task-events', { conversationId: activeId }, createHandlers({ reconnected: true }));
                }, delay);
            }).catch(() => {
                if (run.markedFinished || runRef.current !== run) return;
                fallback();
            });
        }

        run.abort = postStream(streaming ? '/multi-agent/stream' : '/agent/stream', body, createHandlers());
    }, [
        bindConversation, clearReconnectTimer, clearTaskSyncTimer, conversationRef,
        finishRun, flushLive, onHitlEvent, onPlanTool, onTaskStarted, requestDetailReload, t
    ]);

    const stop = useCallback(async (explicitId = '') => {
        const run = runRef.current;
        const requestedId = typeof explicitId === 'string' ? explicitId.trim() : '';
        const activeRunId = run && !run.markedFinished ? (run.live?.conversationId || conversationRef.current || '') : '';
        const target = requestedId || conversationRef.current || activeRunId || '';
        const isCurrentStream = Boolean(run && !run.markedFinished && (!requestedId || target === activeRunId));
        if (target) {
            try {
                await api.post('/agent-loop/cancel', { conversationId: target });
                if (isCurrentStream && run) run.stopRequested = true;
                toastSuccess(t('chat.stopRequested', null, '已请求停止任务'));
            } catch (error) {
                toastWarning(errorMessage(error, t('chat.stopFailed', null, '停止请求失败')));
            }
        }
        if (isCurrentStream) run?.abort?.();
        // 服务端取消后仍会补写取消说明，稍后再拉一次历史拿到最终落库内容。
        setTimeout(() => {
            if (target && conversationRef.current === target) requestDetailReload?.(target, { silent: true, force: true });
        }, 900);
    }, [conversationRef, requestDetailReload, t]);

    const reset = useCallback(() => {
        clearTaskSyncTimer();
        const run = runRef.current;
        clearReconnectTimer(run);
        if (run && !run.markedFinished) run.abort?.();
        runRef.current = null;
        liveRef.current = null;
        if (flushTimer.current) {
            clearTimeout(flushTimer.current);
            flushTimer.current = null;
        }
        setLive(null);
        setSending(false);
        setLastEvents([]);
    }, [clearReconnectTimer, clearTaskSyncTimer]);

    const isStreaming = useCallback(id => {
        const run = runRef.current;
        return Boolean(run && !run.markedFinished && id && run.live.conversationId === id);
    }, []);

    return { live, sending, lastEvents, send, stop, reset, isStreaming };
}
