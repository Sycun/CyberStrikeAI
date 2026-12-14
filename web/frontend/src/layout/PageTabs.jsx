/** 顶部页面标签栏：像浏览器一样切换/关闭页面；正在运行的会话也在这里以标签形式出现。 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { IconPlus, IconClose, IconStop, IconHome } from '@douyinfe/semi-icons';
import { findPage } from '../lib/nav';
import { useT } from '../lib/i18n';
import { request } from '../lib/http';

const STORAGE_KEY = 'csai-page-tabs';
const HOME_KEY = '/chat';
const MAX_TABS = 12;

// 用 localStorage：关掉浏览器/重开页面后标签页还在（sessionStorage 只活一个标签页）
function readTabs() {
    const keep = tab => tab && tab.path && (tab.pageId === 'chat' || String(tab.path).startsWith('/chat'));
    try {
        const raw = JSON.parse(localStorage.getItem(STORAGE_KEY) || 'null');
        if (Array.isArray(raw)) return raw.filter(keep);
        // 一次性迁移旧的 sessionStorage 数据
        const legacy = JSON.parse(sessionStorage.getItem(STORAGE_KEY) || '[]');
        return Array.isArray(legacy) ? legacy.filter(keep) : [];
    } catch (error) {
        return [];
    }
}

function writeTabs(tabs) {
    try { localStorage.setItem(STORAGE_KEY, JSON.stringify(tabs)); } catch (error) { /* 忽略 */ }
}

function pageIdOf(pathname) {
    const first = String(pathname || '/').split('/').filter(Boolean)[0] || 'dashboard';
    return first;
}

function conversationIdOf(key) {
    const query = String(key || '').split('?')[1] || '';
    return new URLSearchParams(query).get('conversation') || '';
}

export default function PageTabs() {
    const location = useLocation();
    const navigate = useNavigate();
    const t = useT();
    const [tabs, setTabs] = useState(readTabs);
    const [tasks, setTasks] = useState([]);
    const [meta, setMeta] = useState(() => new Map());
    const [projectNames, setProjectNames] = useState(() => new Map());
    const stripRef = useRef(null);
    const prevKey = useRef('');

    const labelFor = useCallback((pathname, search) => {
        const page = findPage(pageIdOf(pathname));
        const base = page ? t(page.i18n, null, page.fallback) : pageIdOf(pathname);
        const params = new URLSearchParams(search || '');
        const conversation = params.get('conversation');
        if (!conversation) return base;
        const info = meta.get(conversation);
        const title = info?.title || tasks.find(task => task.conversationId === conversation)?.title || '';
        const name = String(title || t('chat.untitled', null, '未命名对话')).trim();
        const project = info?.projectId ? projectNames.get(info.projectId) : '';
        const suffix = project || conversation.slice(0, 4);
        return `${name.slice(0, 12)} · ${suffix}`;
    }, [t, meta, projectNames, tasks]);

    useEffect(() => {
        const rawPath = location.pathname || '/';
        const pathname = rawPath === '/' ? '/dashboard' : rawPath;
        const search = location.search || '';
        const key = pathname + search;
        const pageId = pageIdOf(pathname);
        if (pageId !== 'chat') { prevKey.current = key; return; }   // 只有对话页有标签栏
        if (key === HOME_KEY) {
            // 主页由固定标签表示，不进可关闭列表
            prevKey.current = key;
            return;
        }
        setTabs(previous => {
            const deduped = previous.filter((tab, index) => previous.findIndex(item => item.key === tab.key) === index);
            const exists = deduped.find(tab => tab.key === key);
            let next;
            if (exists) {
                const label = labelFor(pathname, search);
                if (exists.label === label) return previous;   // 标题没变就不重建，避免轮询引起的重渲染
                next = deduped.map(tab => (tab.key === key ? { ...tab, label } : tab));
            } else {
                // 空白的「对话」标签就地接管打开的会话；已经有内容的会话标签一律不动，另开新标签
                const fromKey = prevKey.current;
                const reusable = pageId === 'chat'
                    ? deduped.find(tab => tab.key === fromKey && tab.pageId === 'chat' && !tab.key.includes('conversation='))
                    : null;
                const entry = { key, path: key, pageId, label: labelFor(pathname, search) };
                if (reusable) {
                    next = deduped.map(tab => (tab.key === reusable.key ? entry : tab));
                } else {
                    next = [...deduped, entry];
                    if (next.length > MAX_TABS) next = next.slice(next.length - MAX_TABS);
                }
            }
            writeTabs(next);
            return next;
        });
        prevKey.current = key;
    }, [location.pathname, location.search, labelFor]);

    // 运行中的会话：轮询任务表，作为标签显示在标签栏（替代原来的“执行中”横条）
    useEffect(() => {
        let alive = true;
        const poll = async () => {
            try {
                const data = await request('/agent-loop/tasks');
                if (!alive) return;
                setTasks((data?.tasks || []).filter(task => task && task.conversationId && task.status !== 'completed'));
            } catch (error) {
                /* 静默 */
            }
        };
        poll();
        const timer = setInterval(poll, 5000);
        return () => { alive = false; clearInterval(timer); };
    }, []);

    // 会话标题映射：标签统一显示标题，而不是「对话 · id」
    useEffect(() => {
        let alive = true;
        const poll = async () => {
            try {
                const data = await request('/conversations', { query: { limit: 1000, offset: 0 } });
                if (!alive) return;
                const map = new Map();
                (data?.conversations || []).forEach(item => {
                    if (item?.id) map.set(item.id, { title: item.title || '', projectId: item.projectId || '' });
                });
                setMeta(map);
            } catch (error) {
                /* 静默 */
            }
        };
        poll();
        const timer = setInterval(poll, 60000);
        return () => { alive = false; clearInterval(timer); };
    }, []);

    useEffect(() => {
        let alive = true;
        const poll = async () => {
            try {
                const data = await request('/projects', { query: { limit: 200 } });
                if (!alive) return;
                const map = new Map();
                (data?.projects || []).forEach(item => { if (item?.id) map.set(item.id, item.name || ''); });
                setProjectNames(map);
            } catch (error) { /* 静默 */ }
        };
        poll();
        const timer = setInterval(poll, 60000);
        return () => { alive = false; clearInterval(timer); };
    }, []);

    useEffect(() => {
        const strip = stripRef.current;
        const active = strip?.querySelector('.cs-tab.is-active');
        active?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    }, [location.pathname, location.search, tabs.length, tasks.length]);

    const closeTab = (event, tab) => {
        event.stopPropagation();
        setTabs(previous => {
            const index = previous.findIndex(item => item.key === tab.key);
            const next = previous.filter(item => item.key !== tab.key);
            writeTabs(next);
            if (tab.key === location.pathname + location.search) {
                const fallback = next[index] || next[index - 1] || next[0];
                navigate(fallback ? fallback.path : '/dashboard');
            }
            return next;
        });
    };

    const stopTask = async (event, task) => {
        event.stopPropagation();
        try {
            await request('/agent-loop/cancel', {
                method: 'POST',
                body: { conversationId: task.conversationId, reason: '从标签栏停止' }
            });
            setTasks(previous => previous.filter(item => item.conversationId !== task.conversationId));
        } catch (error) { /* 静默，下一轮轮询会刷新 */ }
    };

    const runningIds = new Set(tasks.map(task => task.conversationId));
    const openConversations = new Set(tabs.map(tab => conversationIdOf(tab.key)).filter(Boolean));
    const runningTabs = tasks.filter(task => !openConversations.has(task.conversationId));


    return (
        <div className="cs-tabs" role="tablist" aria-label={t('nav.pageTabs', null, '打开的页面')}>
            <div className="cs-tabs-pinned">
                <div
                    role="tab"
                    aria-selected={location.pathname === HOME_KEY && !location.search}
                    tabIndex={0}
                    className={`cs-tab cs-tab--home ${location.pathname === HOME_KEY && !location.search ? 'is-active' : ''}`}
                    title={t('chat.newChat', null, '新建对话')}
                    onClick={() => navigate(HOME_KEY)}
                    onKeyDown={event => { if (event.key === 'Enter') navigate(HOME_KEY); }}
                >
                    <IconHome size="small" aria-hidden="true" />
                    <span className="cs-tab-label">{t('chat.conversations', null, '会话')}</span>
                </div>
            </div>
            <div className="cs-tabs-strip" ref={stripRef}>
                {tabs.map(tab => {
                    const active = tab.key === location.pathname + location.search;
                    const running = runningIds.has(conversationIdOf(tab.key));
                    return (
                        <div
                            key={tab.key}
                            role="tab"
                            aria-selected={active}
                            tabIndex={active ? 0 : -1}
                            className={`cs-tab ${active ? 'is-active' : ''} ${running ? 'is-running' : ''}`}
                            title={tab.label}
                            onClick={() => { if (!active) navigate(tab.path); }}
                            onAuxClick={event => { if (event.button === 1) closeTab(event, tab); }}
                            onKeyDown={event => { if (event.key === 'Enter') navigate(tab.path); }}
                        >
                            {running && <span className="cs-tab-dot" aria-hidden="true" />}
                            <span className="cs-tab-label">{tab.label}</span>
                            <button
                                type="button"
                                className="cs-tab-close"
                                aria-label={t('common.close', null, '关闭')}
                                onClick={event => closeTab(event, tab)}
                            >
                                <IconClose size="extra-small" />
                            </button>
                        </div>
                    );
                })}
                {runningTabs.map(task => {
                    const key = `/chat?conversation=${task.conversationId}`;
                    const title = (task.title || t('chat.untitled', null, '未命名对话'));
                    return (
                        <div
                            key={task.runId || task.conversationId}
                            role="tab"
                            aria-selected={false}
                            tabIndex={-1}
                            className="cs-tab cs-tab--task"
                            title={`${title} · ${t('chat.runningBadge', null, '正在运行')}`}
                            onClick={() => navigate(key)}
                            onKeyDown={event => { if (event.key === 'Enter') navigate(key); }}
                        >
                            <span className="cs-tab-dot" aria-hidden="true" />
                            <span className="cs-tab-label">{`${title.slice(0, 12)} · ${projectNames.get(meta.get(task.conversationId)?.projectId) || task.conversationId.slice(0, 4)}`}</span>
                            <button
                                type="button"
                                className="cs-tab-close cs-tab-stop"
                                aria-label={t('chat.stopTask', null, '停止任务')}
                                title={t('chat.stopTask', null, '停止任务')}
                                onClick={event => stopTask(event, task)}
                            >
                                <IconStop size="extra-small" />
                            </button>
                        </div>
                    );
                })}
                <button
                    type="button"
                    className="cs-tab-add"
                    title={t('chat.newChat', null, '新建对话')}
                    aria-label={t('chat.newChat', null, '新建对话')}
                    onClick={() => navigate('/chat')}
                >
                    <IconPlus size="small" />
                </button>
            </div>
        </div>
    );
}
