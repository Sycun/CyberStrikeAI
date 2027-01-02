/** 对话工作台：会话列表、消息区、流式发送、审批和执行计划。 */
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { Button, Collapse, Progress, SideSheet, Tag, Typography } from '@douyinfe/semi-ui';

import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { consumeRetestAutosend, peekRetestAutosend } from '../../lib/retest';
import { consumeAgentHandoff, peekAgentHandoff } from '../../lib/agent-handoff';
import { useDebounced, useInterval, useLocalStorage, useResource } from '../../components/hooks';
import { toastError, toastSuccess, toastWarning } from '../../components/ui';
import ProjectFormModal from '../projects/project-form';
import ArchiveLedgerDrawer from '../../features/conversation-archive/ArchiveLedgerDrawer';
import AgentTerminalDrawer, { useAgentTerminalSessions } from '../../components/AgentTerminalDrawer';
import { PaneResizer, useResizableWidth } from '../../components/PaneResizer';
import SideQuestionDrawer, { stripBtwPrefix } from '../../components/SideQuestionDrawer';
import ActiveTasksBar, { FINAL_TASK_STATUSES } from './ActiveTasksBar';
import ChatHeader from './ChatHeader';
import ChatSettings from './ChatSettings';
import ConversationList from './ConversationList';
import MessageList from './MessageList';
import Composer, { AGENT_MODES } from './Composer';
import HitlDock from './HitlDock';
import PlanTasksSheet from './PlanTasksSheet';
import TaskDispatchCard, { TASK_KIND_META, TASK_STATUS_COLOR, resolveTaskWorkbenchRoute } from './TaskDispatchCard';
import { useAgentRun } from './useAgentRun';
import { useConversationActions } from './useConversationActions';
import { useModelPreferences } from './useModelPreferences';
import './page.css';

const { Text } = Typography;

const PAGE_SIZE = 20;
const DEFAULT_WORKSPACE = '__none__';
const MODE_STORAGE_KEY = 'csai-chat-agent-mode';
const ROLE_STORAGE_KEY = 'csai-chat-role';
const PROFILE_STORAGE_KEY = 'csai-chat-agent-profile';

function chatRoleValue(value) {
    const name = typeof value === 'string' ? value.trim() : '';
    return !name || name === '默认' ? '' : name;
}
const EMPTY_PLAN = { tasks: [], total: 0, completed: 0, activeStep: 0, running: false };
const EMPTY_DETAIL = { conversation: null, messages: [], loading: false, error: null };

function useMediaQuery(query) {
    const [matches, setMatches] = useState(() => (
        typeof window !== 'undefined' && typeof window.matchMedia === 'function'
            ? window.matchMedia(query).matches
            : false
    ));
    useEffect(() => {
        if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return undefined;
        const mql = window.matchMedia(query);
        const handler = event => setMatches(event.matches);
        setMatches(mql.matches);
        mql.addEventListener('change', handler);
        return () => mql.removeEventListener('change', handler);
    }, [query]);
    return matches;
}

export default function Page() {
    const t = useT();
    const routerNavigate = useNavigate();
    const { hasPermission } = useAuth();
    const canWrite = hasPermission('chat:write');
    const canCreateProject = hasPermission('project:write');
    const canExecute = hasPermission('agent:execute');
    const canDelete = hasPermission('chat:delete');
    const canReadTasks = hasPermission('tasks:read');
    const canStop = hasPermission('tasks:write');
    const canReadHitl = hasPermission('hitl:read');
    const canDecideHitl = hasPermission('hitl:write');
    const canReadConfig = hasPermission('config:read');
    const canReadRoles = hasPermission('roles:read');

    const [searchParams, setSearchParams] = useSearchParams();
    const conversationId = searchParams.get('conversation') || '';
    const conversationRef = useRef(conversationId);
    const boundByRun = useRef(null);
    useLayoutEffect(() => { conversationRef.current = conversationId; }, [conversationId]);

    const [search, setSearch] = useState('');
    const debouncedSearch = useDebounced(search, 350);
    const [projectFilter, setProjectFilter] = useState('');
    const [archiveFilter, setArchiveFilter] = useState('active');
    const [ledgerTarget, setLedgerTarget] = useState(null);
    const [projectGroup, setProjectGroup] = useState(DEFAULT_WORKSPACE);
    const [groupOpen, setGroupOpen] = useState(true);
    const [page, setPage] = useState(1);
    const [newProjectId, setNewProjectId] = useState('');
    const [projectSaving, setProjectSaving] = useState(false);
    const [projectFormOpen, setProjectFormOpen] = useState(false);
    const [storedMode, setStoredMode] = useLocalStorage(MODE_STORAGE_KEY, 'dispatch');
    const mode = AGENT_MODES.includes(storedMode) ? storedMode : 'dispatch';
    const [lastDirectMode, setLastDirectMode] = useLocalStorage('csai-chat-last-direct-mode', 'deep');
    const [promotingTask, setPromotingTask] = useState(false);
    const [storedRole, setStoredRole] = useLocalStorage(ROLE_STORAGE_KEY, '');
    const [roleDrafts, setRoleDrafts] = useState(() => new Map());
    const [storedProfile, setStoredProfile] = useLocalStorage(PROFILE_STORAGE_KEY, '');
    const [profileDrafts, setProfileDrafts] = useState(() => new Map());
    const pendingRoleRef = useRef('');
    const model = useModelPreferences(canReadConfig);
    const [hitlOpen, setHitlOpen] = useState(false);
    const [draftHitl, setDraftHitl] = useState(null);

    const [detail, setDetail] = useState(EMPTY_DETAIL);
    const [composers, setComposers] = useState(() => new Map());
    const { draft = '', attachments = [] } = composers.get(conversationId) || {};
    const updateComposer = useCallback((id, change) => {
        setComposers(previous => {
            const next = new Map(previous);
            next.set(id, change(previous.get(id) || {}));
            return next;
        });
    }, []);
    const setDraft = value => updateComposer(conversationId, current => ({ ...current, draft: value }));
    const [approvalSnapshot, setApprovalSnapshot] = useState(null);
    const hitlPending = canReadHitl && approvalSnapshot?.id === conversationId ? approvalSnapshot.items : [];
    const [hitlBusy, setHitlBusy] = useState('');
    const [plan, setPlan] = useState(EMPTY_PLAN);
    const [planLoading, setPlanLoading] = useState(false);
    const [planOpen, setPlanOpen] = useState(false);
    const [sideQuestion, setSideQuestion] = useState({ open: false, initialQuestion: '' });
    const [sidebarOpen, setSidebarOpen] = useState(false);
    const narrow = useMediaQuery('(max-width: 900px)');

    const detailSeq = useRef(0);
    const detailAbortRef = useRef(null);
    const detailInFlightRef = useRef({ id: '', active: false });
    const hitlSeq = useRef(0);
    const planSeq = useRef(0);
    const [stoppingIds, setStoppingIds] = useState(() => new Set());
    const activeTask = useResource(async ({ signal } = {}) => {
        const payload = await api.get('/agent-loop/tasks', null, { signal });
        const tasks = Array.isArray(payload?.tasks) ? payload.tasks.filter(Boolean) : [];
        return { checkedId: conversationId, tasks };
    }, [conversationId, canReadTasks], { skip: !canReadTasks });
    const reloadActiveTasks = useRef(activeTask.reload);
    useEffect(() => { reloadActiveTasks.current = activeTask.reload; }, [activeTask.reload]);
    const activeTasks = useMemo(
        () => (canReadTasks && Array.isArray(activeTask.data?.tasks) ? activeTask.data.tasks : []),
        [activeTask.data, canReadTasks]
    );
    const taskLinksRes = useResource(
        async ({ signal } = {}) => {
            if (!conversationId) return { items: [] };
            return api.get(`/conversations/${encodeURIComponent(conversationId)}/task-links`, null, { signal });
        },
        [conversationId],
        { skip: !conversationId }
    );
    const linkedTasks = useMemo(
        () => (Array.isArray(taskLinksRes.data?.items) ? taskLinksRes.data.items : []),
        [taskLinksRes.data]
    );
    const linkedTasksByKey = useMemo(() => {
        const map = new Map();
        for (const item of linkedTasks) {
            if (item?.task_id) map.set(`${item.task_kind || 'deep_assessment'}:${item.task_id}`, item);
        }
        return map;
    }, [linkedTasks]);
    const [taskStripExpanded, setTaskStripExpanded] = useState(false);
    useEffect(() => { setTaskStripExpanded(false); }, [conversationId]);
    const reloadTaskLinks = useRef(taskLinksRes.reload);
    useEffect(() => { reloadTaskLinks.current = taskLinksRes.reload; }, [taskLinksRes.reload]);
    const handleLinkedTaskUpdated = useCallback(() => {
        reloadTaskLinks.current?.({ silent: true, force: true });
    }, []);

    const handleQuickToggleMode = useCallback(() => {
        if (mode === 'dispatch') {
            const target = AGENT_MODES.includes(lastDirectMode) && lastDirectMode !== 'dispatch' ? lastDirectMode : 'deep';
            setStoredMode(target);
        } else {
            setLastDirectMode(mode);
            setStoredMode('dispatch');
        }
    }, [lastDirectMode, mode, setLastDirectMode, setStoredMode]);

    const handlePromoteToTask = useCallback(async () => {
        if (!conversationId || promotingTask) return;
        setPromotingTask(true);
        try {
            await api.post(`/conversations/${encodeURIComponent(conversationId)}/promote-to-task`, { auto_start: false });
            toastSuccess(t('chat.promotedToTaskToast', null, '已提炼当前会话上下文并生成深度测评草稿'));
            reloadTaskLinks.current?.({ silent: true, force: true });
        } catch (err) {
            toastError(err, t('chat.promoteToTaskFailed', null, '转为后台任务失败'));
        } finally {
            setPromotingTask(false);
        }
    }, [conversationId, promotingTask, t]);
    const backgroundRunning = Boolean(
        canReadTasks
        && conversationId
        && activeTasks.some(task => (
            task.conversationId === conversationId
            && !FINAL_TASK_STATUSES.has(String(task.status || '').toLowerCase())
        ))
    );
    const checkingRun = Boolean(canReadTasks && conversationId && activeTask.data?.checkedId !== conversationId && !activeTask.error);
    const lastActive = useRef(null);

    const conversations = useResource(
        async ({ signal } = {}) => ({
            ...(await api.get('/conversations', {
                limit: PAGE_SIZE,
                offset: (page - 1) * PAGE_SIZE,
                search: debouncedSearch || undefined,
                project_id: projectGroup,
                group_by_project: 1,
                ...(archiveFilter === 'archived' ? { archived: 'true' } : {})
            }, { signal })),
            projectGroup, page, search: debouncedSearch, archiveFilter
        }),
        [page, debouncedSearch, projectGroup, archiveFilter]
    );

    const reloadConversations = useRef(conversations.reload);
    useEffect(() => { reloadConversations.current = conversations.reload; }, [conversations.reload]);

    const projectsResource = useResource(({ signal } = {}) => api.get('/projects', { limit: 200 }, { signal }), []);
    const rolesResource = useResource(({ signal } = {}) => api.get('/roles', null, { signal }), [canReadRoles], { skip: !canReadRoles });
    const profilesResource = useResource(({ signal } = {}) => api.get('/multi-agent/profiles', null, { signal }), [canExecute], { skip: !canExecute });
    const agentProfiles = useMemo(
        () => (Array.isArray(profilesResource.data?.profiles) ? profilesResource.data.profiles : []),
        [profilesResource.data]
    );
    const projects = useMemo(() => (
        Array.isArray(projectsResource.data?.projects) ? projectsResource.data.projects : []
    ), [projectsResource.data]);
    const roles = useMemo(() => (
        (Array.isArray(rolesResource.data?.roles) ? rolesResource.data.roles : [])
            .filter(item => item && String(item.name || '').trim())
            .map(item => ({
                name: String(item.name).trim(),
                description: String(item.description || ''),
                icon: String(item.icon || ''),
                enabled: item.enabled !== false
            }))
    ), [rolesResource.data]);
    const handleProjectCreated = project => {
        setProjectFormOpen(false);
        if (!project?.id) return;
        projectsResource.setData(previous => ({
            ...previous,
            projects: [project, ...(previous?.projects || [])]
        }));
        void changeProject(project.id);
    };

    const groups = Array.isArray(conversations.data?.projectGroups) ? conversations.data.projectGroups : [];
    const currentGroup = conversations.data?.projectGroup === projectGroup
        && conversations.data?.search === debouncedSearch
        && conversations.data?.archiveFilter === archiveFilter;
    const currentPage = currentGroup && conversations.data?.page === page;
    const listItems = currentPage && Array.isArray(conversations.data.conversations) ? conversations.data.conversations : [];
    const groupTotal = currentGroup ? conversations.data.total || 0 : 0;

    useEffect(() => {
        if (!currentPage) return;
        const lastPage = Math.max(1, Math.ceil(groupTotal / PAGE_SIZE));
        if (page > lastPage) setPage(lastPage);
    }, [currentPage, groupTotal, page]);

    const openGroup = useCallback(id => {
        setProjectGroup(id);
        setGroupOpen(true);
        setPage(1);
    }, []);

    const loadDetail = useCallback(async (id, { silent = false, force = false } = {}) => {
        if (!id) {
            detailAbortRef.current?.abort();
            detailAbortRef.current = null;
            detailInFlightRef.current = { id: '', active: false };
            setDetail(EMPTY_DETAIL);
            return null;
        }
        // 后台任务轮询期间，若同会话已有请求在途则跳过，避免慢网/大历史场景下 detailSeq 互相作废导致无限转圈。
        if (silent && !force && detailInFlightRef.current.active && detailInFlightRef.current.id === id) {
            return null;
        }
        detailAbortRef.current?.abort();
        const controller = new AbortController();
        detailAbortRef.current = controller;
        detailInFlightRef.current = { id, active: true };
        const seq = ++detailSeq.current;
        if (!silent) setDetail(prev => ({ ...prev, loading: true, error: null }));
        try {
            const payload = await api.get(
                `/conversations/${encodeURIComponent(id)}`,
                { include_process_details: 'summary' },
                { signal: controller.signal }
            );
            if (controller.signal.aborted || seq !== detailSeq.current || conversationRef.current !== id) return null;
            setDetail({
                conversation: payload || null,
                messages: Array.isArray(payload?.messages) ? payload.messages : [],
                loading: false,
                error: null
            });
            return payload;
        } catch (error) {
            if (controller.signal.aborted) return null;
            if (seq === detailSeq.current && conversationRef.current === id) {
                setDetail(prev => ({ ...prev, loading: false, error }));
            }
            return null;
        } finally {
            if (detailAbortRef.current === controller) {
                detailAbortRef.current = null;
                detailInFlightRef.current = { id: '', active: false };
            }
        }
    }, []);

    useEffect(() => () => {
        detailAbortRef.current?.abort();
        detailAbortRef.current = null;
        detailInFlightRef.current = { id: '', active: false };
    }, []);

    const refreshHitl = useCallback(async () => {
        const id = conversationRef.current;
        const seq = ++hitlSeq.current;
        if (!id || !canReadHitl) return;
        try {
            const payload = await api.get('/hitl/pending', { conversationId: id, pageSize: 50 });
            if (seq !== hitlSeq.current || conversationRef.current !== id) return;
            const items = (Array.isArray(payload?.items) ? payload.items : []).filter(item =>
                !item.conversationId || item.conversationId === id
            );
            setApprovalSnapshot({ id, items });
        } catch (error) {
            /* 审批轮询失败不打断对话 */
        }
    }, [canReadHitl]);

    const refreshPlan = useCallback(async () => {
        const id = conversationRef.current;
        if (!id) {
            setPlan(EMPTY_PLAN);
            return;
        }
        const seq = ++planSeq.current;
        setPlanLoading(true);
        try {
            const payload = await api.get(`/conversations/${encodeURIComponent(id)}/plan-tasks`);
            if (seq === planSeq.current && conversationRef.current === id) setPlan(payload && typeof payload === 'object' ? payload : EMPTY_PLAN);
        } catch (error) {
            /* 计划看板按需刷新，失败静默 */
        } finally {
            if (seq === planSeq.current && conversationRef.current === id) setPlanLoading(false);
        }
    }, []);

    const bindConversation = useCallback(id => {
        setDraftHitl(null);
        boundByRun.current = id;
        conversationRef.current = id;
        setRoleDrafts(previous => {
            if (previous.has(id)) return previous;
            const next = new Map(previous);
            next.set(id, pendingRoleRef.current);
            return next;
        });
        setSearchParams({ conversation: id }, { replace: true });
        reloadConversations.current?.({ silent: true });
    }, [setSearchParams]);

    const syncActiveTasks = useCallback(() => {
        reloadActiveTasks.current?.({ silent: true, force: true });
    }, []);

    const settleRun = useCallback(() => {
        reloadActiveTasks.current?.({ silent: true, force: true });
        reloadConversations.current?.({ silent: true });
        reloadTaskLinks.current?.({ silent: true, force: true });
        refreshHitl();
        refreshPlan();
    }, [refreshHitl, refreshPlan]);

    const run = useAgentRun({
        conversationRef,
        bindConversation,
        requestDetailReload: loadDetail,
        onTaskStarted: syncActiveTasks,
        onSettled: settleRun,
        onHitlEvent: refreshHitl,
        onPlanTool: refreshPlan,
        t
    });
    const { live, sending, lastEvents, reset: resetRun, isStreaming } = run;

    // 会话切换：清空流式状态并按需加载历史
    useEffect(() => {
        // 极速回复可能先于路由提交完成，绑定会话时仍须保留最终事件。
        const newlyBound = conversationId && boundByRun.current === conversationId;
        boundByRun.current = null;
        if (newlyBound || isStreaming(conversationId)) return;
        resetRun();
        detailAbortRef.current?.abort();
        detailAbortRef.current = null;
        detailInFlightRef.current = { id: '', active: false };
        detailSeq.current++;
        hitlSeq.current++;
        planSeq.current++;
        setDetail(EMPTY_DETAIL);
        setApprovalSnapshot(null);
        setHitlBusy('');
        setPlan(EMPTY_PLAN);
        setPlanLoading(false);
        setPlanOpen(false);
        if (!conversationId) return;
        loadDetail(conversationId);
        refreshHitl();
        refreshPlan();
    }, [conversationId, isStreaming, resetRun, loadDetail, refreshHitl, refreshPlan]);

    useInterval(() => {
        if (typeof document !== 'undefined' && document.hidden) return;
        if (sending || backgroundRunning) {
            refreshHitl();
            refreshPlan();
        }
        if (canReadTasks) {
            reloadActiveTasks.current?.({ silent: true });
        }
        if (backgroundRunning && !sending && conversationRef.current) {
            loadDetail(conversationRef.current, { silent: true });
        }
    }, sending || backgroundRunning || activeTasks.length > 0 ? 4000 : (canReadTasks ? 6000 : 0));

    useEffect(() => {
        if (!canReadTasks || typeof document === 'undefined') return undefined;
        const handleVisibility = () => {
            if (!document.hidden) reloadActiveTasks.current?.({ silent: true });
        };
        document.addEventListener('visibilitychange', handleVisibility);
        return () => document.removeEventListener('visibilitychange', handleVisibility);
    }, [canReadTasks]);

    useEffect(() => {
        if (lastActive.current === conversationId && !backgroundRunning) {
            loadDetail(conversationId, { silent: true, force: true });
            reloadConversations.current?.({ silent: true });
            refreshHitl();
            refreshPlan();
        }
        lastActive.current = backgroundRunning ? conversationId : null;
    }, [backgroundRunning, conversationId, loadDetail, refreshHitl, refreshPlan]);

    const stopTask = useCallback(async (targetId = '') => {
        if (!canStop) return;
        const requested = typeof targetId === 'string' ? targetId.trim() : '';
        const effectiveId = requested || conversationRef.current || live?.conversationId || '';
        if (effectiveId) {
            setStoppingIds(previous => {
                const next = new Set(previous);
                next.add(effectiveId);
                return next;
            });
        }
        try {
            await run.stop(requested);
            await reloadActiveTasks.current?.({ silent: true, force: true });
            reloadConversations.current?.({ silent: true });
            refreshHitl();
            refreshPlan();
            setTimeout(() => {
                reloadActiveTasks.current?.({ silent: true, force: true });
                reloadConversations.current?.({ silent: true });
                refreshHitl();
                refreshPlan();
            }, 950);
        } finally {
            if (effectiveId) {
                setStoppingIds(previous => {
                    if (!previous.has(effectiveId)) return previous;
                    const next = new Set(previous);
                    next.delete(effectiveId);
                    return next;
                });
            }
        }
    }, [canStop, live?.conversationId, refreshHitl, refreshPlan, run]);

    const selectConversation = useCallback(id => {
        if (!id) return;
        if (id !== conversationRef.current) setSearchParams({ conversation: id });
        setSidebarOpen(false);
    }, [setSearchParams]);

    const reloadList = useCallback(({ force = false } = {}) => {
        reloadConversations.current?.({ silent: true, force });
    }, []);

    const changeProject = async value => {
        if (!canWrite || sending || backgroundRunning || checkingRun || projectSaving) return;
        const projectId = value || '';
        const id = conversationRef.current;
        if (!id) {
            setNewProjectId(projectId);
            return;
        }
        if (detail.conversation?.id !== id || detail.loading || detail.error) return;
        setProjectSaving(true);
        try {
            await api.put(`/conversations/${encodeURIComponent(id)}/project`, { projectId });
            setDetail(previous => previous.conversation?.id === id
                ? { ...previous, conversation: { ...previous.conversation, projectId } }
                : previous);
            if (!projectFilter || projectFilter === projectId) openGroup(projectId || DEFAULT_WORKSPACE);
            reloadList();
        } catch (error) {
            toastError(error, t('chat.projectChangeFailed', null, '更新对话所属项目失败'));
        } finally {
            setProjectSaving(false);
        }
    };

    const clearSelection = useCallback(() => setDetail(EMPTY_DETAIL), []);

    // 新建对话默认先进入本地草稿态，发出第一条消息时再由后端创建会话，避免残留空会话。
    const startNewChat = useCallback(() => {
        clearSelection();
        setSearchParams({}, { replace: true });
        setSidebarOpen(false);
    }, [clearSelection, setSearchParams]);

    const [knownConversations, setKnownConversations] = useState(() => new Map());
    useEffect(() => {
        const incoming = [];
        if (Array.isArray(conversations.data?.conversations)) incoming.push(...conversations.data.conversations);
        if (detail.conversation?.id) incoming.push(detail.conversation);
        if (!incoming.length) return;
        setKnownConversations(previous => {
            let next = null;
            for (const item of incoming) {
                if (!item?.id) continue;
                const entry = {
                    title: item.title || '',
                    projectId: item.projectId || '',
                    updatedAt: item.updatedAt || item.createdAt || ''
                };
                const existing = (next || previous).get(item.id);
                if (!existing
                    || existing.title !== entry.title
                    || existing.projectId !== entry.projectId
                    || (entry.updatedAt && existing.updatedAt !== entry.updatedAt)) {
                    if (!next) next = new Map(previous);
                    next.set(item.id, {
                        ...entry,
                        updatedAt: entry.updatedAt || existing?.updatedAt || ''
                    });
                }
            }
            return next || previous;
        });
    }, [conversations.data, detail.conversation]);

    const {
        createConversation, renameConversation, togglePin, toggleArchive, archivePending,
        deleteConversation, batchDelete, batchArchive, deleteTurn
    } = useConversationActions({
        t,
        conversationRef,
        newProjectId,
        canWrite,
        reloadList,
        requestDetailReload: loadDetail,
        navigate: setSearchParams,
        onSelectionCleared: clearSelection
    });

    const decideHitl = useCallback(async (item, decision, comment) => {
        const id = conversationRef.current;
        if (!canDecideHitl || !item?.interruptId || approvalSnapshot?.id !== id ||
            !approvalSnapshot.items.some(row => String(row.id || row.interruptId) === item.interruptId)) return;
        setHitlBusy(item.interruptId);
        try {
            await api.post('/hitl/decision', {
                interruptId: item.interruptId,
                decision,
                comment: comment || ''
            });
            toastSuccess(decision === 'approve'
                ? t('chat.hitlApproved', null, '已批准本次调用')
                : t('chat.hitlRejected', null, '已拒绝本次调用'));
            setApprovalSnapshot(previous => previous?.id === id
                ? { id, items: previous.items.filter(row => String(row.id || row.interruptId) !== item.interruptId) }
                : previous);
        } catch (error) {
            toastError(error, t('chat.hitlDecisionFailed', null, '提交审批失败'));
        } finally {
            if (conversationRef.current === id) {
                setHitlBusy('');
                refreshHitl();
            }
        }
    }, [approvalSnapshot, canDecideHitl, refreshHitl, t]);

    const dismissHitl = useCallback(async item => {
        const id = conversationRef.current;
        if (!canDecideHitl || !item?.interruptId || approvalSnapshot?.id !== id ||
            !approvalSnapshot.items.some(row => String(row.id || row.interruptId) === item.interruptId)) return;
        setHitlBusy(item.interruptId);
        try {
            await api.post('/hitl/dismiss', { interruptId: item.interruptId });
            toastSuccess(t('chat.hitlDismissed', null, '已忽略该审批'));
            setApprovalSnapshot(previous => previous?.id === id
                ? { id, items: previous.items.filter(row => String(row.id || row.interruptId) !== item.interruptId) }
                : previous);
        } catch (error) {
            toastError(error, t('chat.hitlDismissFailed', null, '忽略审批失败'));
        } finally {
            if (conversationRef.current === id) {
                setHitlBusy('');
                refreshHitl();
            }
        }
    }, [approvalSnapshot, canDecideHitl, refreshHitl, t]);

    const uploadFiles = useCallback(async files => {
        const id = conversationRef.current;
        const updateAttachments = change => updateComposer(id, current => ({
            ...current, attachments: change(current.attachments || [])
        }));
        const entries = files.map((file, index) => ({
            id: `att-${Date.now()}-${index}`,
            fileName: file.name,
            mimeType: file.type || '',
            serverPath: '',
            uploading: true,
            error: false
        }));
        updateAttachments(prev => [...prev, ...entries]);
        await Promise.all(entries.map(async (entry, index) => {
            const form = new FormData();
            form.append('file', files[index]);
            if (id) form.append('conversationId', id);
            try {
                const payload = await api.post('/chat-uploads', form);
                const absolutePath = String(payload?.absolutePath || '').trim();
                if (!absolutePath) throw new Error(t('chat.missingPath'));
                updateAttachments(prev => prev.map(item => (
                    item.id === entry.id ? { ...item, serverPath: absolutePath, uploading: false, error: false } : item
                )));
            } catch (error) {
                updateAttachments(prev => prev.map(item => (
                    item.id === entry.id ? { ...item, uploading: false, error: true } : item
                )));
                toastError(error, t('chat.attachmentUploadFailed', { name: entry.fileName }, `附件 ${entry.fileName} 上传失败`));
            }
        }));
    }, [updateComposer, t]);

    const removeAttachment = useCallback(id => {
        updateComposer(conversationId, current => ({
            ...current, attachments: (current.attachments || []).filter(item => item.id !== id)
        }));
    }, [conversationId, updateComposer]);

    const hasRoleDraft = roleDrafts.has(conversationId);
    const savedConversation = detail.conversation?.id === conversationId ? detail.conversation : null;
    const roleResolved = !conversationId || hasRoleDraft || Boolean(savedConversation);
    const role = hasRoleDraft
        ? chatRoleValue(roleDrafts.get(conversationId))
        : (savedConversation
            ? chatRoleValue(savedConversation.roleName)
            : (conversationId ? '' : chatRoleValue(storedRole)));
    const changeRole = useCallback(value => {
        const next = chatRoleValue(value);
        setStoredRole(next);
        setRoleDrafts(previous => {
            const drafts = new Map(previous);
            drafts.set(conversationId, next);
            return drafts;
        });
    }, [conversationId, setStoredRole]);

    // 编排配置（主代理）：按对话保存；只在与当前编排模式一致时生效，切换模式即回到该模式的默认编排器。
    const hasProfileDraft = profileDrafts.has(conversationId);
    const rawProfile = hasProfileDraft
        ? profileDrafts.get(conversationId)
        : (savedConversation ? savedConversation.agentProfile || '' : (conversationId ? '' : storedProfile || ''));
    const agentProfile = mode !== 'single' && rawProfile
        && agentProfiles.some(item => item.id === rawProfile && item.mode === mode) ? rawProfile : '';
    // 编排配置列表未加载时不发送该字段，避免误清除对话已保存的选择。
    const agentProfileRequest = profilesResource.data ? agentProfile : undefined;
    const changeProfile = useCallback(value => {
        const next = typeof value === 'string' ? value : '';
        setStoredProfile(next);
        setProfileDrafts(previous => {
            const drafts = new Map(previous);
            drafts.set(conversationId, next);
            return drafts;
        });
    }, [conversationId, setStoredProfile]);

    const sendSideQuestionFromComposer = useCallback(rawText => {
        if (!conversationId) return;
        const cleaned = stripBtwPrefix(rawText);
        updateComposer(conversationId, current => ({ ...current, draft: '' }));
        setSideQuestion({ open: true, initialQuestion: cleaned });
    }, [conversationId, updateComposer]);

    const submit = useCallback(() => {
        if (conversationId && /^\s*\/btw(?:\s|$)/i.test(draft || '')) {
            sendSideQuestionFromComposer(draft);
            return;
        }
        if (!canWrite || !canExecute || sending || backgroundRunning || checkingRun || projectSaving || model.waitingForChannel || !roleResolved) return;
        const text = draft.trim();
        if (!text && !attachments.length) {
            toastWarning(t('chat.emptyMessage', null, '请输入内容或添加附件'));
            return;
        }
        if (attachments.some(item => item.uploading)) {
            toastWarning(t('chat.waitingAttachmentsUpload', null, '附件仍在上传，请稍候'));
            return;
        }
        const ready = attachments.filter(item => item.serverPath && !item.error);
        if (attachments.length && ready.length !== attachments.length) {
            toastWarning(t('chat.attachmentsUploadIncomplete', null, '存在上传失败的附件，请移除后再发送'));
            return;
        }

        const message = text || t('chat.filePrompt', null, '请解析我上传的附件。');
        const displayContent = ready.length
            ? `${message}\n${ready.map(item => `📎 ${item.fileName}`).join('\n')}`
            : message;
        setDetail(prev => ({
            ...prev,
            messages: [
                ...(prev.messages || []),
                { id: `local-${Date.now()}`, role: 'user', content: displayContent, createdAt: new Date().toISOString() }
            ]
        }));
        resetRun();
        updateComposer(conversationId, () => ({ draft: '', attachments: [] }));
        pendingRoleRef.current = role;
        run.send({
            message,
            attachments: ready,
            mode,
            agentProfile: agentProfileRequest,
            projectId: newProjectId,
            role,
            ...model.request,
            hitl: !conversationId && canDecideHitl ? draftHitl || undefined : undefined
        });
    }, [agentProfileRequest, attachments, backgroundRunning, canWrite, canExecute, canDecideHitl, checkingRun, conversationId, draft, draftHitl, mode, model, newProjectId, projectSaving, resetRun, role, roleResolved, run, sendSideQuestionFromComposer, sending, t, updateComposer]);

    // 漏洞页创建复测分支后跳转过来：自动发出服务端已解析的复测提示词（一键执行）。
    const retestAutoSentRef = useRef(new Set());
    const retestNotifiedRef = useRef('');
    const retestDraftRestoredRef = useRef('');
    useEffect(() => {
        if (!conversationId) return;
        const entry = peekRetestAutosend(conversationId);
        if (!entry) return;
        const message = String(entry.prompt || '').trim();
        if (!message) {
            consumeRetestAutosend(conversationId);
            return;
        }
        if (detail.error || !canWrite || !canExecute) {
            // 无法发送时提示并放弃自动执行；服务端仍保存 pending_prompt，回填输入框供手动续发。
            if (retestNotifiedRef.current !== conversationId) {
                retestNotifiedRef.current = conversationId;
                consumeRetestAutosend(conversationId);
                toastWarning(t('vulnerabilityRetest.startFailed', null, '复测尚未成功发送，提示词已保存在分支中，请返回该分支继续。'));
            }
            return;
        }
        if (sending || backgroundRunning || checkingRun || !roleResolved) return;
        // 等分支详情加载完成再发送：角色/审批配置继承自原始对话。
        if (detail.conversation?.id !== conversationId) return;
        consumeRetestAutosend(conversationId);
        const id = conversationRef.current;
        retestAutoSentRef.current.add(id);
        updateComposer(id, current => ({ ...current, draft: '', attachments: [] }));
        setDetail(prev => prev.conversation?.id === id ? {
            ...prev,
            messages: [
                ...(prev.messages || []),
                { id: `local-${Date.now()}`, role: 'user', content: message, createdAt: new Date().toISOString() }
            ]
        } : prev);
        resetRun();
        run.send({ message, mode, agentProfile: agentProfileRequest, role, ...model.request });
    }, [agentProfileRequest, conversationId, detail.conversation, detail.error, sending, backgroundRunning, checkingRun,
        roleResolved, canWrite, canExecute, mode, model, resetRun, role, run, t, updateComposer]);

    // 插件平台等功能页一键交接给 CSAI Agent：打开新对话时自动发出或回填任务提示词。
    useEffect(() => {
        if (conversationId) return;
        const entry = peekAgentHandoff();
        if (!entry) return;
        const message = String(entry.prompt || '').trim();
        if (!message) {
            consumeAgentHandoff();
            return;
        }
        if (sending || backgroundRunning || checkingRun || model.waitingForChannel || !roleResolved) return;
        consumeAgentHandoff();
        if (canWrite && canExecute && entry.autoSend !== false) {
            setDetail(prev => ({
                ...prev,
                messages: [
                    ...(prev.messages || []),
                    { id: `local-${Date.now()}`, role: 'user', content: message, createdAt: new Date().toISOString() }
                ]
            }));
            resetRun();
            updateComposer('', () => ({ draft: '', attachments: [] }));
            pendingRoleRef.current = role;
            run.send({
                message,
                mode,
                agentProfile: agentProfileRequest,
                projectId: newProjectId,
                role,
                ...model.request,
                hitl: canDecideHitl ? draftHitl || undefined : undefined
            });
            return;
        }
        updateComposer('', current => ({ ...current, draft: message }));
    }, [agentProfileRequest, conversationId, sending, backgroundRunning, checkingRun, model, roleResolved,
        canWrite, canExecute, canDecideHitl, draftHitl, mode, newProjectId, resetRun, role, run, updateComposer]);

    // 手动打开复测分支或自动发送被中断时：把服务端保存的 pending_prompt 回填输入框。
    useEffect(() => {
        const conversation = detail.conversation;
        const pendingPrompt = String(conversation?.retest?.pending_prompt || '').trim();
        if (!conversationId || conversation?.id !== conversationId || !pendingPrompt) return;
        if (retestAutoSentRef.current.has(conversationId)) return;
        // 一键执行还在等前置条件时不回填，避免发送时输入框残留提示词。
        if (peekRetestAutosend(conversationId)) return;
        if (sending || backgroundRunning) return;
        if (String(draft || '').trim()) return;
        // 只回填一次：用户清空后不再覆盖。
        if (retestDraftRestoredRef.current !== conversationId) {
            retestDraftRestoredRef.current = conversationId;
            updateComposer(conversationId, current => ({ ...current, draft: pendingPrompt }));
        }
    }, [conversationId, detail.conversation, draft, sending, backgroundRunning, updateComposer]);

    const conversation = detail.conversation;
    const revealedConversation = useRef('');
    useEffect(() => {
        if (!conversationId) {
            revealedConversation.current = '';
            return;
        }
        if (conversation?.id !== conversationId || revealedConversation.current === conversationId) return;
        revealedConversation.current = conversationId;
        const id = conversation.projectId || DEFAULT_WORKSPACE;
        if ((!projectFilter || projectFilter === id) && (projectGroup !== id || !groupOpen)) openGroup(id);
    }, [conversation, conversationId, groupOpen, openGroup, projectFilter, projectGroup]);

    const defaultTotal = groups.find(group => !group.projectId)?.total || 0;
    // 分组顺序沿用后端按组内最新活跃时间 MAX(updated_at) 倒序返回的结果；默认工作区为空时隐藏。
    const workspaceGroups = groups.map(group => (group.projectId ? {
        id: group.projectId,
        title: projects.find(project => project.id === group.projectId)?.name || t('chat.boundProject', null, '已绑定项目'),
        total: group.total,
        projectId: group.projectId
    } : {
        id: DEFAULT_WORKSPACE,
        title: t('chat.defaultWorkspace', null, '默认工作区'),
        total: group.total
    }));
    if (!groups.some(group => !group.projectId)) {
        workspaceGroups.unshift({ id: DEFAULT_WORKSPACE, title: t('chat.defaultWorkspace', null, '默认工作区'), total: defaultTotal });
    }
    const visibleGroups = workspaceGroups.filter(group => group.id !== DEFAULT_WORKSPACE || group.total > 0);

    useEffect(() => {
        if (conversations.loading || conversationId || projectFilter) return;
        if (projectGroup === DEFAULT_WORKSPACE && defaultTotal === 0 && visibleGroups.length > 0) {
            openGroup(visibleGroups[0].id);
        }
    }, [conversationId, conversations.loading, defaultTotal, openGroup, projectFilter, projectGroup, visibleGroups]);

    const sidebar = (
        <ConversationList
            items={groupOpen ? listItems : []}
            groups={visibleGroups.filter(group => !projectFilter || group.id === projectFilter)}
            expandedGroup={groupOpen ? projectGroup : ''}
            groupTotal={groupTotal}
            onToggleGroup={id => {
                if (id === projectGroup && groupOpen) setGroupOpen(false);
                else if (id === projectGroup) setGroupOpen(true);
                else openGroup(id);
            }}
            loading={conversations.loading || (!currentPage && !conversations.error)}
            error={conversations.error}
            onRetry={() => conversations.reload()}
            search={search}
            onSearch={value => { setSearch(value); setPage(1); }}
            projectId={projectFilter}
            onProjectChange={value => { setProjectFilter(value || ''); openGroup(value || DEFAULT_WORKSPACE); }}
            projects={projects}
            archiveFilter={archiveFilter}
            onArchiveFilterChange={next => { setArchiveFilter(next); setPage(1); }}
            page={page}
            pageSize={PAGE_SIZE}
            onPageChange={setPage}
            selectedId={conversationId}
            onSelect={selectConversation}
            onCreate={startNewChat}
            onRename={renameConversation}
            onPin={togglePin}
            archivePending={archivePending}
            onToggleArchive={toggleArchive}
            onOpenLedger={item => setLedgerTarget(item)}
            onDelete={deleteConversation}
            onBatchDelete={batchDelete}
            onBatchArchive={(ids, opts) => batchArchive(ids, {
                ...opts,
                projectId: projectGroup !== DEFAULT_WORKSPACE ? projectGroup : newProjectId,
                aiChannelId: model.channel || undefined
            })}
            canWrite={canWrite}
            canWriteProject={canCreateProject}
            canDelete={canDelete}
            activeTasks={activeTasks}
            knownConversations={knownConversations}
        />
    );

    const activeProjectId = conversationId ? (conversation?.projectId || '') : newProjectId;
    const conversationProjectName = activeProjectId
        ? (projects.find(project => project.id === activeProjectId)?.name || '')
        : '';

    const retryDetail = useCallback(() => (
        conversationId ? loadDetail(conversationId, { force: true }) : null
    ), [conversationId, loadDetail]);
    const [terminalDrawer, setTerminalDrawer] = useState({ open: false, sessionId: '' });
    const sidebarPane = useResizableWidth('csai-chat-sidebar-width', {
        defaultWidth: 272,
        minWidth: 220,
        maxWidth: 460
    });
    const termSessions = useAgentTerminalSessions({
        conversationId,
        enabled: Boolean(conversationId),
        pollMs: 6000
    });

    const inlineTaskKeys = useMemo(() => {
        const set = new Set();
        const msgs = Array.isArray(detail.messages) ? detail.messages : [];
        for (const msg of msgs) {
            const details = Array.isArray(msg?.processDetails) ? msg.processDetails : [];
            for (const d of details) {
                if (d?.eventType === 'task_card') {
                    const obj = d?.data?.task || d?.data;
                    if (obj?.task_id) set.add(`${obj.task_kind || 'deep_assessment'}:${obj.task_id}`);
                }
            }
        }
        const liveBlocks = Array.isArray(live?.blocks) ? live.blocks : [];
        for (const b of liveBlocks) {
            if (b?.kind === 'task_card' && b?.task?.task_id) {
                set.add(`${b.task.task_kind || 'deep_assessment'}:${b.task.task_id}`);
            }
        }
        return set;
    }, [detail.messages, live?.blocks]);
    const unpinnedInlineTasks = useMemo(
        () => linkedTasks.filter(item => inlineTaskKeys.has(`${item.task_kind || 'deep_assessment'}:${item.task_id}`)),
        [inlineTaskKeys, linkedTasks]
    );
    const standaloneLinkedTasks = useMemo(
        () => linkedTasks.filter(item => !inlineTaskKeys.has(`${item.task_kind || 'deep_assessment'}:${item.task_id}`)),
        [inlineTaskKeys, linkedTasks]
    );

    return (
        <div className="chat-page">
            {!narrow && (
                <aside className="chat-sidebar" style={{ '--chat-sidebar-width': `${sidebarPane.width}px` }}>
                    {sidebar}
                    <PaneResizer
                        width={sidebarPane.width}
                        minWidth={sidebarPane.minWidth}
                        maxWidth={sidebarPane.maxWidth}
                        onResize={sidebarPane.setWidth}
                        onReset={sidebarPane.resetWidth}
                    />
                </aside>
            )}
            <section className="chat-main">
                <ChatHeader
                    projectName={conversationProjectName}
                    conversation={conversation}
                    mode={mode}
                    hitlCount={hitlPending.length}
                    conversationId={conversationId}
                    narrow={narrow}
                    onToggleSidebar={() => setSidebarOpen(true)}
                    canWrite={canWrite}
                    canWriteProject={canCreateProject}
                    archivePending={archivePending}
                    onToggleArchive={toggleArchive}
                    onOpenLedger={item => setLedgerTarget(item)}
                    terminalCount={termSessions.activeCount}
                    totalTerminalCount={termSessions.totalCount}
                    takeoverCount={termSessions.takeoverCount}
                    onOpenTerminals={() => setTerminalDrawer({ open: true, sessionId: '' })}
                    onOpenSideQuestion={conversationId ? () => setSideQuestion({ open: true, initialQuestion: '' }) : undefined}
                    onQuickToggleMode={canExecute ? handleQuickToggleMode : undefined}
                    onPromoteToTask={canWrite && hasPermission('assessments:write') ? handlePromoteToTask : undefined}
                    promotingTask={promotingTask}
                    onRefresh={() => {
                        reloadActiveTasks.current?.({ silent: true, force: true });
                        reloadConversations.current?.();
                        reloadTaskLinks.current?.({ silent: true, force: true });
                        if (conversationId) loadDetail(conversationId);
                        refreshHitl();
                        refreshPlan();
                        void termSessions.reload({ silent: true });
                    }}
                />
                <div className="chat-panel">
                    <ActiveTasksBar
                        tasks={activeTasks}
                        currentConversationId={conversationId}
                        currentConversationTitle={conversation?.id === conversationId ? conversation?.title : ''}
                        canStop={canStop}
                        stoppingIds={stoppingIds}
                        onSelect={selectConversation}
                        onStop={stopTask}
                    />
                    {conversationId && linkedTasks.length > 0 && (
                        <div className="chat-linked-tasks-strip">
                            <div className="chat-linked-tasks-inner">
                                {unpinnedInlineTasks.length > 0 && (
                                    <div className="chat-linked-tasks-summary">
                                        <span className="chat-linked-tasks-summary-label">
                                            {t('taskCenter.linkedTasksCount', { count: linkedTasks.length }, `关联后台任务 (${linkedTasks.length})`)}
                                        </span>
                                        <div className="chat-linked-tasks-pills">
                                            {unpinnedInlineTasks.map(item => {
                                                const kind = item.task_kind || 'deep_assessment';
                                                const status = String(item.status || 'draft').toLowerCase();
                                                const kindMeta = TASK_KIND_META[kind] || TASK_KIND_META.deep_assessment;
                                                return (
                                                    <button
                                                        key={`pill-${kind}-${item.task_id}`}
                                                        type="button"
                                                        className="chat-linked-task-pill"
                                                        onClick={() => routerNavigate(resolveTaskWorkbenchRoute(kind, item.task_id, status))}
                                                        title={`${t(kindMeta.key, null, kindMeta.fallback)} · ${item.title || item.task_id}`}
                                                    >
                                                        <Tag size="small" color={TASK_STATUS_COLOR[status] || 'blue'} shape="circle">
                                                            {t(`taskCenter.status_${status}`, null, status)}
                                                        </Tag>
                                                        <span className="chat-linked-task-pill-title">{item.title || item.task_id}</span>
                                                    </button>
                                                );
                                            })}
                                        </div>
                                        <button
                                            type="button"
                                            className="chat-link-btn"
                                            onClick={() => setTaskStripExpanded(prev => !prev)}
                                        >
                                            {taskStripExpanded
                                                ? t('taskCenter.collapseCards', null, '收起卡片')
                                                : t('taskCenter.expandCards', null, '展开操控')}
                                        </button>
                                    </div>
                                )}
                                {(taskStripExpanded ? linkedTasks : standaloneLinkedTasks).map(item => (
                                    <TaskDispatchCard
                                        key={`${item.task_kind}-${item.task_id}`}
                                        task={item}
                                        conversationId={conversationId}
                                        onUpdated={handleLinkedTaskUpdated}
                                    />
                                ))}
                            </div>
                        </div>
                    )}
                    <MessageList
                        conversationId={conversationId}
                        messages={detail.messages}
                        live={live}
                        backgroundRunning={backgroundRunning}
                        loading={detail.loading || Boolean(conversationId && !detail.conversation && !detail.error)}
                        error={detail.error}
                        onRetry={retryDetail}
                        canDelete={canDelete}
                        onDeleteTurn={deleteTurn}
                        onOpenTerminalSession={sid => setTerminalDrawer({ open: true, sessionId: sid || '' })}
                        linkedTasksByKey={linkedTasksByKey}
                        onTaskUpdated={handleLinkedTaskUpdated}
                    />
                    {plan.running && plan.total > 0 && (
                        <div className="chat-plan-strip">
                            <div className="chat-plan-pill">
                                <span className="chat-plan-dot" aria-hidden="true" />
                                <span className="chat-plan-text">
                                    {t('chat.planTasks', null, '执行计划')} {plan.completed}/{plan.total}
                                    {plan.activeStep ? ` · ${t('chat.planStep', { step: plan.activeStep }, `第 ${plan.activeStep} 步`)}` : ''}
                                </span>
                                <Progress
                                    percent={Math.round((Number(plan.completed || 0) / Math.max(1, Number(plan.total))) * 100)}
                                    showInfo={false}
                                    size="small"
                                    className="chat-plan-strip-bar"
                                />
                                <button
                                    type="button"
                                    className="chat-plan-detail"
                                    onClick={() => {
                                        refreshPlan();
                                        setPlanOpen(true);
                                    }}
                                >
                                    {t('chat.planDetails', null, '详情')}
                                </button>
                            </div>
                        </div>
                    )}
                    {lastEvents.length > 0 && !live && (
                        <Collapse className="chat-events-strip">
                            <Collapse.Panel itemKey="1" header={`${t('chat.rawEvents', null, '本轮原始事件')} · ${lastEvents.length}`}>
                                <pre className="chat-pre">
                                    {lastEvents.map((event, index) => `${index + 1}. ${JSON.stringify(event)}`).join('\n')}
                                </pre>
                            </Collapse.Panel>
                        </Collapse>
                    )}
                    <HitlDock
                        items={hitlPending}
                        readOnly={!canDecideHitl}
                        busyId={hitlBusy}
                        onRefresh={refreshHitl}
                        onDecide={decideHitl}
                        onDismiss={dismissHitl}
                    />
                    <Composer
                        value={draft}
                        onChange={setDraft}
                        onSend={submit}
                        onStop={() => stopTask()}
                        canStop={canStop}
                        sending={sending || backgroundRunning}
                        checkingRun={checkingRun || projectSaving || model.waitingForChannel}
                        canWrite={canWrite}
                        canExecute={canExecute}
                        mode={mode}
                        onModeChange={value => {
                            const nextMode = AGENT_MODES.includes(value) ? value : 'dispatch';
                            if (nextMode !== 'dispatch') setLastDirectMode(nextMode);
                            setStoredMode(nextMode);
                        }}
                        agentProfile={agentProfile}
                        agentProfiles={agentProfiles}
                        onAgentProfileChange={changeProfile}
                        projectId={conversationId ? conversation?.projectId || '' : newProjectId}
                        onProjectChange={changeProject}
                        onCreateProject={canCreateProject && canWrite && !projectsResource.loading
                            ? () => setProjectFormOpen(true) : undefined}
                        projects={projects}
                        projectDisabled={projectsResource.loading || Boolean(conversationId && (detail.loading || !conversation || detail.error))}
                        role={role}
                        onRoleChange={changeRole}
                        roles={roles}
                        roleDisabled={!roleResolved}
                        model={model}
                        canReadConfig={canReadConfig}
                        onOpenHitl={canReadHitl ? () => setHitlOpen(true) : undefined}
                        attachments={attachments}
                        onPickFiles={uploadFiles}
                        onRemoveAttachment={removeAttachment}
                        uploading={attachments.filter(item => item.uploading).length}
                        archived={Boolean(conversationId && conversation?.archived)}
                        onRestore={conversation ? () => toggleArchive(conversation) : undefined}
                        canAskSideQuestion={Boolean(conversationId && canExecute)}
                        onSendSideQuestion={sendSideQuestionFromComposer}
                    />
                </div>
            </section>
            <ArchiveLedgerDrawer
                visible={Boolean(ledgerTarget)}
                conversation={ledgerTarget}
                defaultProjectId={ledgerTarget?.projectId || newProjectId || ''}
                projects={projects}
                aiChannelId={model.channel || ''}
                onClose={() => setLedgerTarget(null)}
                onCompleted={() => {
                    conversations.reload();
                    if (ledgerTarget?.id && ledgerTarget.id === conversationId) {
                        void loadDetail(conversationId, { silent: true, force: true });
                    }
                }}
            />
            {projectFormOpen && (
                <ProjectFormModal
                    visible
                    onCancel={() => setProjectFormOpen(false)}
                    onSaved={handleProjectCreated}
                />
            )}
            {hitlOpen && canReadHitl && (
                <ChatSettings
                    key={conversationId}
                    onClose={() => setHitlOpen(false)}
                    narrow={narrow}
                    canEnableHitl={canDecideHitl}
                    conversationId={conversationId}
                    draftHitl={!conversationId ? draftHitl : null}
                    onDraftHitlChange={setDraftHitl}
                />
            )}
            <SideSheet
                visible={narrow && sidebarOpen}
                placement="left"
                width={300}
                onCancel={() => setSidebarOpen(false)}
                title={t('chat.conversations', null, '会话列表')}
                bodyStyle={{ padding: 0 }}
            >
                {sidebar}
            </SideSheet>
            <PlanTasksSheet
                visible={planOpen}
                onClose={() => setPlanOpen(false)}
                plan={plan}
                loading={planLoading}
                onRefresh={refreshPlan}
            />
            <AgentTerminalDrawer
                visible={terminalDrawer.open && Boolean(conversationId)}
                conversationId={conversationId}
                initialSessionId={terminalDrawer.sessionId}
                onClose={() => setTerminalDrawer({ open: false, sessionId: '' })}
                onSessionsChanged={() => termSessions.reload({ silent: true })}
            />
            <SideQuestionDrawer
                visible={sideQuestion.open && Boolean(conversationId)}
                scopeType="conversation"
                conversationId={conversationId}
                canAsk={canExecute}
                initialQuestion={sideQuestion.initialQuestion}
                onConsumedInitialQuestion={() => setSideQuestion(prev => ({ ...prev, initialQuestion: '' }))}
                onClose={() => setSideQuestion({ open: false, initialQuestion: '' })}
            />
        </div>
    );
}
