/**
 * 全局快捷跳转与命令面板（Cmd+K / Ctrl+K）：
 * - 严格复用 RBAC 权限过滤：仅展示当前账号有权限访问的页面、项目、对话与快捷动作
 * - 在终端组件（.xterm）聚焦时保留原生 Ctrl+K 行尾剪切语义，不劫持 Shell 快捷键
 */
import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Tag } from '@douyinfe/semi-ui';
import {
    IconBriefcase, IconComment, IconMoon, IconPlus, IconSearch, IconSetting, IconShield, IconSun
} from '@douyinfe/semi-icons';
import { useAuth } from '../lib/auth';
import { api } from '../lib/http';
import { useT } from '../lib/i18n';
import { AnimatePresence, DURATION, EASE_OUT, SPRING_SNAPPY, motion } from '../lib/motion';
import { NAV_SECTIONS, NAV_TREE } from '../lib/nav';
import { useTheme } from '../lib/theme';

const IS_APPLE = typeof navigator !== 'undefined' && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent || '');

export function CommandPaletteTrigger({ compact = false, onOpen }) {
    const t = useT();
    const label = t('commandPalette.trigger', null, '快速跳转…');
    const shortcut = IS_APPLE ? '⌘K' : 'Ctrl K';
    return (
        <div className={`cs-cmdk-bar${compact ? ' is-compact' : ''}`}>
            <button
                type="button"
                className="cs-cmdk-trigger"
                aria-label={label}
                title={`${label} (${shortcut})`}
                onClick={onOpen}
            >
                <IconSearch size="small" className="cs-cmdk-trigger-icon" aria-hidden="true" />
                {!compact && (
                    <>
                        <span className="cs-cmdk-trigger-text">{label}</span>
                        <kbd className="cs-cmdk-kbd" aria-hidden="true">{shortcut}</kbd>
                    </>
                )}
            </button>
        </div>
    );
}

function buildPermittedPages(t, hasPermission, hasAnyPermission) {
    const sectionMap = new Map();
    for (const section of NAV_SECTIONS) {
        const groupLabel = t(section.i18n, null, section.fallback);
        for (const pid of section.pages) {
            sectionMap.set(pid, groupLabel);
        }
    }
    const pages = [];
    for (const item of NAV_TREE) {
        if (item.anyPermission && !hasAnyPermission(item.anyPermission)) continue;
        if (item.permission && !hasPermission(item.permission)) continue;
        const groupLabel = sectionMap.get(item.id) || '';
        const Icon = item.icon;
        if (item.children?.length) {
            const parentTitle = t(item.i18n, null, item.fallback);
            for (const child of item.children) {
                if (child.permission && !hasPermission(child.permission)) continue;
                const title = t(child.i18n, null, child.fallback);
                pages.push({
                    key: `page:${child.id}`,
                    pageId: child.id,
                    path: `/${child.id}`,
                    title,
                    subtitle: [groupLabel, parentTitle].filter(Boolean).join(' / '),
                    keywords: `${title} ${parentTitle} ${groupLabel} ${child.id}`.toLowerCase(),
                    icon: Icon ? <Icon size="small" aria-hidden="true" /> : null
                });
            }
        } else {
            const title = t(item.i18n, null, item.fallback);
            pages.push({
                key: `page:${item.id}`,
                pageId: item.id,
                path: `/${item.id}`,
                title,
                subtitle: groupLabel,
                keywords: `${title} ${groupLabel} ${item.id}`.toLowerCase(),
                icon: Icon ? <Icon size="small" aria-hidden="true" /> : null
            });
        }
    }
    return pages;
}

export default function CommandPalette({ open, onClose, navigate, currentPageId }) {
    const t = useT();
    const { hasPermission, hasAnyPermission } = useAuth();
    const { theme, toggle: toggleTheme } = useTheme();
    const listboxId = useId();
    const inputRef = useRef(null);
    const listRef = useRef(null);
    const triggerFocusRef = useRef(null);

    const [query, setQuery] = useState('');
    const [activeIndex, setActiveIndex] = useState(0);
    const [recentChats, setRecentChats] = useState([]);
    const [recentProjects, setRecentProjects] = useState([]);

    useEffect(() => {
        if (!open) return undefined;
        triggerFocusRef.current = document.activeElement;
        setQuery('');
        setActiveIndex(0);
        const focusTimer = requestAnimationFrame(() => {
            inputRef.current?.focus();
        });

        const controller = new AbortController();
        if (hasPermission('chat:read')) {
            api.get('/conversations', { limit: 6, offset: 0 }, { signal: controller.signal })
                .then(res => {
                    if (!controller.signal.aborted) {
                        setRecentChats(Array.isArray(res?.conversations) ? res.conversations.slice(0, 6) : []);
                    }
                })
                .catch(() => {});
        }
        if (hasPermission('project:read')) {
            api.get('/projects', { limit: 6 }, { signal: controller.signal })
                .then(res => {
                    if (!controller.signal.aborted) {
                        setRecentProjects(Array.isArray(res?.projects) ? res.projects.slice(0, 6) : []);
                    }
                })
                .catch(() => {});
        }

        return () => {
            cancelAnimationFrame(focusTimer);
            controller.abort();
            const prev = triggerFocusRef.current;
            if (prev && typeof prev.focus === 'function' && prev.isConnected) {
                queueMicrotask(() => prev.focus({ preventScroll: true }));
            }
        };
    }, [open, hasPermission]);

    const pages = useMemo(
        () => buildPermittedPages(t, hasPermission, hasAnyPermission),
        [t, hasPermission, hasAnyPermission]
    );

    const actions = useMemo(() => {
        const list = [];
        if (hasPermission('chat:write') && hasPermission('chat:read')) {
            const title = t('chat.newChat', null, '新建对话');
            list.push({
                key: 'action:new-chat',
                title,
                subtitle: '#/chat',
                keywords: `${title} new chat conversation`.toLowerCase(),
                icon: <IconPlus size="small" aria-hidden="true" />,
                run: () => navigate('/chat')
            });
        }
        const themeTitle = t('commandPalette.toggleTheme', null, '切换明暗主题');
        list.push({
            key: 'action:toggle-theme',
            title: themeTitle,
            subtitle: theme === 'dark' ? t('theme.light', null, '浅色') : t('theme.dark', null, '暗色'),
            keywords: `${themeTitle} theme dark light`.toLowerCase(),
            icon: theme === 'dark' ? <IconSun size="small" aria-hidden="true" /> : <IconMoon size="small" aria-hidden="true" />,
            run: () => toggleTheme()
        });
        if (hasPermission('hitl:read')) {
            const hitlTitle = t('hitl.pendingTitle', null, '待审批请求');
            list.push({
                key: 'action:hitl',
                title: hitlTitle,
                subtitle: '#/hitl',
                keywords: `${hitlTitle} hitl approval`.toLowerCase(),
                icon: <IconShield size="small" aria-hidden="true" />,
                run: () => navigate('/hitl')
            });
        }
        if (hasAnyPermission(['dashboard:read', 'chat:read'])) {
            const usageTitle = t('settings.nav.tokenUsage', null, 'Token 用量');
            list.push({
                key: 'action:token-usage',
                title: `${t('nav.settings', null, '系统设置')} · ${usageTitle}`,
                subtitle: '#/settings?section=token-usage',
                keywords: `${usageTitle} token usage`.toLowerCase(),
                icon: <IconSetting size="small" aria-hidden="true" />,
                run: () => navigate('/settings?section=token-usage')
            });
        }
        return list;
    }, [hasAnyPermission, hasPermission, navigate, t, theme, toggleTheme]);

    const groupedResults = useMemo(() => {
        const needle = query.trim().toLowerCase();
        const matches = text => !needle || text.includes(needle);

        const actionItems = actions
            .filter(item => matches(item.keywords))
            .map(item => ({ ...item, group: t('commandPalette.groupActions', null, '快捷操作') }));

        const pageItems = pages
            .filter(item => matches(item.keywords))
            .map(item => ({
                ...item,
                current: item.pageId === currentPageId,
                group: t('commandPalette.groupPages', null, '页面导航'),
                run: () => navigate(item.path)
            }));

        const projectItems = recentProjects
            .filter(item => item?.id && matches(`${item.name || ''} ${item.id}`.toLowerCase()))
            .map(item => ({
                key: `project:${item.id}`,
                title: item.name || item.id,
                subtitle: `#/projects?id=${item.id}`,
                icon: <IconBriefcase size="small" aria-hidden="true" />,
                group: t('commandPalette.groupProjects', null, '近期项目'),
                run: () => navigate(`/projects?id=${encodeURIComponent(item.id)}`)
            }));

        const chatItems = recentChats
            .filter(item => item?.id && matches(`${item.title || ''} ${item.id}`.toLowerCase()))
            .map(item => ({
                key: `chat:${item.id}`,
                title: item.title || t('chat.untitled', null, '未命名对话'),
                subtitle: `#/chat?conversation=${String(item.id).slice(0, 8)}`,
                icon: <IconComment size="small" aria-hidden="true" />,
                group: t('commandPalette.groupConversations', null, '近期对话'),
                run: () => navigate(`/chat?conversation=${encodeURIComponent(item.id)}`)
            }));

        return [...actionItems, ...pageItems, ...projectItems, ...chatItems];
    }, [actions, currentPageId, navigate, pages, query, recentChats, recentProjects, t]);

    useEffect(() => {
        setActiveIndex(0);
    }, [query]);

    const execute = useCallback(item => {
        if (!item) return;
        onClose();
        item.run?.();
    }, [onClose]);

    const handleKeyDown = event => {
        if (event.key === 'Escape') {
            event.preventDefault();
            event.stopPropagation();
            onClose();
            return;
        }
        if (!groupedResults.length) return;
        if (event.key === 'ArrowDown') {
            event.preventDefault();
            const next = (activeIndex + 1) % groupedResults.length;
            setActiveIndex(next);
            listRef.current?.querySelector(`[data-cmdk-index="${next}"]`)?.scrollIntoView({ block: 'nearest' });
        } else if (event.key === 'ArrowUp') {
            event.preventDefault();
            const next = (activeIndex - 1 + groupedResults.length) % groupedResults.length;
            setActiveIndex(next);
            listRef.current?.querySelector(`[data-cmdk-index="${next}"]`)?.scrollIntoView({ block: 'nearest' });
        } else if (event.key === 'Enter' && !event.nativeEvent?.isComposing) {
            event.preventDefault();
            execute(groupedResults[activeIndex] || groupedResults[0]);
        }
    };

    if (typeof document === 'undefined') return null;

    let lastGroup = '';

    return createPortal(
        <AnimatePresence>
            {open && (
                <motion.div
                    key="cmdk-overlay"
                    className="cs-cmdk-overlay"
                    initial={{ opacity: 0 }}
                    animate={{ opacity: 1 }}
                    exit={{ opacity: 0 }}
                    transition={{ duration: DURATION.fast, ease: EASE_OUT }}
                    onMouseDown={event => {
                        if (event.target === event.currentTarget) onClose();
                    }}
                >
                    <motion.div
                        role="dialog"
                        aria-modal="true"
                        aria-label={t('commandPalette.trigger', null, '快速跳转…')}
                        className="cs-cmdk-dialog"
                        initial={{ opacity: 0, scale: 0.96, y: -10 }}
                        animate={{ opacity: 1, scale: 1, y: 0 }}
                        exit={{ opacity: 0, scale: 0.97, y: -6, transition: { duration: DURATION.fast } }}
                        transition={SPRING_SNAPPY}
                        onKeyDown={handleKeyDown}
                    >
                        <div className="cs-cmdk-search">
                            <IconSearch className="cs-cmdk-search-icon" aria-hidden="true" />
                            <input
                                ref={inputRef}
                                type="text"
                                role="combobox"
                                aria-expanded="true"
                                aria-controls={listboxId}
                                aria-activedescendant={groupedResults[activeIndex] ? `${listboxId}-${activeIndex}` : undefined}
                                className="cs-cmdk-input"
                                placeholder={t('commandPalette.placeholder', null, '搜索页面、项目、近期对话或快捷操作…')}
                                value={query}
                                onChange={event => setQuery(event.target.value)}
                            />
                            <kbd className="cs-cmdk-kbd">ESC</kbd>
                        </div>

                        <div id={listboxId} ref={listRef} role="listbox" className="cs-cmdk-list">
                            {groupedResults.length === 0 && (
                                <div className="cs-cmdk-empty">{t('commandPalette.empty', null, '未找到匹配项')}</div>
                            )}
                            {groupedResults.map((item, index) => {
                                const showGroup = item.group !== lastGroup;
                                lastGroup = item.group;
                                const selected = index === activeIndex;
                                return (
                                    <div key={item.key}>
                                        {showGroup && <div className="cs-cmdk-group" aria-hidden="true">{item.group}</div>}
                                        <button
                                            type="button"
                                            id={`${listboxId}-${index}`}
                                            role="option"
                                            aria-selected={selected}
                                            data-cmdk-index={index}
                                            className={`cs-cmdk-item${selected ? ' is-selected' : ''}`}
                                            onMouseEnter={() => setActiveIndex(index)}
                                            onClick={() => execute(item)}
                                        >
                                            <span className="cs-cmdk-item-icon">{item.icon || <IconSearch size="small" aria-hidden="true" />}</span>
                                            <span className="cs-cmdk-item-title">{item.title}</span>
                                            {item.current && (
                                                <Tag size="small" color="blue" type="light">
                                                    {t('commandPalette.current', null, '当前')}
                                                </Tag>
                                            )}
                                            {item.subtitle && <span className="cs-cmdk-item-sub">{item.subtitle}</span>}
                                        </button>
                                    </div>
                                );
                            })}
                        </div>

                        <div className="cs-cmdk-footer" aria-hidden="true">
                            <span>{t('commandPalette.hintNavigate', null, '↑↓ 选择')}</span>
                            <span>{t('commandPalette.hintOpen', null, '↵ 打开')}</span>
                        </div>
                    </motion.div>
                </motion.div>
            )}
        </AnimatePresence>,
        document.body
    );
}
