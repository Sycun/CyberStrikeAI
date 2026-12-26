/**
 * C2 会话管理：左侧筛选与批量勾选会话列表，右侧会话工作区（终端/文件/任务/信息），支持 C2 事件流实时刷新。
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { Button, Checkbox, Empty, Input, Select, Spin, Tag, Typography } from '@douyinfe/semi-ui';
import { IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { useDebounced, useInterval, useResource } from '../../components/hooks';
import { PageHeader, ErrorBanner, confirmAction, toastError, toastSuccess } from '../../components/ui';
import * as c2 from './components/c2-api';
import { SESSION_STATUS_COLOR, TimeText, sessionStatusOptions } from './components/c2-shared';
import SessionDetail from './SessionDetail';
import './page.css';

const { Text } = Typography;

export default function C2SessionsPage() {
    const t = useT();
    const { hasPermission } = useAuth();
    const canWrite = hasPermission('c2:write');
    const canDelete = hasPermission('c2:delete') || canWrite;
    const [searchParams, setSearchParams] = useSearchParams();
    const selectedId = searchParams.get('id') || '';

    const [status, setStatus] = useState('');
    const [listenerId, setListenerId] = useState('');
    const [suspicious, setSuspicious] = useState(false);
    const [keyword, setKeyword] = useState('');
    const [autoRefresh, setAutoRefresh] = useState(true);
    const [checkedIds, setCheckedIds] = useState([]);
    const [externalTaskTick, setExternalTaskTick] = useState(0);
    const search = useDebounced(keyword, 300);

    const query = useMemo(() => ({
        status: status || undefined,
        listener_id: listenerId || undefined,
        search: search || undefined,
        suspicious: suspicious ? '1' : undefined,
        limit: 200
    }), [status, listenerId, search, suspicious]);

    const { data, loading, error, reload } = useResource(
        () => Promise.all([c2.listSessions(query), c2.listListeners().catch(() => ({ listeners: [] }))]),
        [query]
    );
    const sessions = useMemo(() => (Array.isArray(data?.[0]?.sessions) ? data[0].sessions : []), [data]);
    const listeners = useMemo(() => (Array.isArray(data?.[1]?.listeners) ? data[1].listeners : []), [data]);

    const reloadRef = useRef(reload);
    const selectedIdRef = useRef(selectedId);
    useEffect(() => { reloadRef.current = reload; }, [reload]);
    useEffect(() => { selectedIdRef.current = selectedId; }, [selectedId]);

    useInterval(() => { if (autoRefresh) reload({ silent: true }); }, autoRefresh ? 10000 : 0);

    // 接入 /api/c2/events/stream SSE，新会话上下线或当前会话任务更新时实时同步界面
    useEffect(() => {
        let disposed = false;
        let stopStream = null;
        let retryTimer = null;

        const connect = () => {
            if (disposed) return;
            stopStream = c2.subscribeEvents({
                onEvent: event => {
                    if (!event || disposed) return;
                    const sid = event.sessionId || event.data?.session_id || '';
                    if (event.category === 'session') {
                        reloadRef.current?.({ silent: true });
                    } else if (event.category === 'task' && sid && sid === selectedIdRef.current) {
                        setExternalTaskTick(current => current + 1);
                    }
                },
                onClose: () => {
                    if (!disposed) retryTimer = setTimeout(connect, 5000);
                },
                onError: () => {
                    if (!disposed) retryTimer = setTimeout(connect, 5000);
                }
            });
        };

        connect();
        return () => {
            disposed = true;
            if (retryTimer) clearTimeout(retryTimer);
            stopStream?.();
        };
    }, []);

    // 清理已不在当前列表中的勾选 ID
    useEffect(() => {
        const visibleSet = new Set(sessions.map(item => item.id));
        setCheckedIds(current => {
            const next = current.filter(id => visibleSet.has(id));
            return next.length === current.length ? current : next;
        });
    }, [sessions]);

    const select = useCallback(id => {
        setSearchParams(prev => {
            const next = new URLSearchParams(prev);
            if (id) next.set('id', id);
            else next.delete('id');
            return next;
        }, { replace: true });
    }, [setSearchParams]);

    // 与 v1.8.1 对齐：列表加载后若未指定会话或原选中会话已不存在，默认自动选中第一条会话
    useEffect(() => {
        if (!sessions.length) return;
        if (!selectedId || !sessions.some(item => item.id === selectedId)) {
            select(sessions[0].id);
        }
    }, [sessions, selectedId, select]);

    const selected = useMemo(
        () => sessions.find(item => item.id === selectedId) || null,
        [sessions, selectedId]
    );

    const checkedSet = useMemo(() => new Set(checkedIds), [checkedIds]);
    const allChecked = sessions.length > 0 && checkedIds.length === sessions.length;
    const indeterminate = checkedIds.length > 0 && checkedIds.length < sessions.length;

    const toggleOne = (id, checked) => {
        setCheckedIds(current => (
            checked
                ? (current.includes(id) ? current : [...current, id])
                : current.filter(item => item !== id)
        ));
    };

    const toggleAll = checked => {
        setCheckedIds(checked ? sessions.map(item => item.id) : []);
    };

    const resetFilters = () => {
        setStatus('');
        setListenerId('');
        setKeyword('');
        setSuspicious(false);
    };

    const toggleSuspiciousQuickFilter = () => {
        if (suspicious) {
            setSuspicious(false);
            if (status === 'dead') setStatus('');
        } else {
            setStatus('dead');
            setListenerId('');
            setKeyword('');
            setSuspicious(true);
        }
    };

    const removeByIds = (ids, titleText, contentText) => {
        if (!ids.length) {
            toastError(t('c2.sessions.toastSelectFirst', null, '没有可删除的会话'));
            return;
        }
        confirmAction({
            title: titleText,
            content: contentText,
            onOk: async () => {
                try {
                    const result = await c2.deleteSessions(ids);
                    const count = result?.deleted ?? ids.length;
                    toastSuccess(t('c2.sessions.toastBatchDeleted', { n: count }, '已删除 {{n}} 个会话'));
                    setCheckedIds(current => current.filter(id => !ids.includes(id)));
                    if (selectedId && ids.includes(selectedId)) select('');
                    reload();
                } catch (err) {
                    toastError(err);
                }
            }
        });
    };

    const removeSelected = () => removeByIds(
        checkedIds,
        t('c2.sessions.batchDelete', null, '批量删除'),
        t('c2.sessions.confirmBatchDelete', { n: checkedIds.length }, '确定删除选中的 {{n}} 个会话？关联任务与文件记录将一并清除。')
    );

    const removeFiltered = () => removeByIds(
        sessions.map(item => item.id),
        t('c2.sessions.deleteFiltered', null, '删除筛选结果'),
        t('c2.sessions.confirmDeleteFiltered', { n: sessions.length }, '确定删除当前筛选结果中的全部 {{n}} 个会话？')
    );

    const removeSingleCard = (event, session) => {
        event.stopPropagation();
        confirmAction({
            title: t('c2.sessions.cardDeleteSession', null, '删除会话'),
            content: t('c2.sessions.confirmDeleteSession', null, '从服务器删除此会话及其关联任务与文件记录？'),
            onOk: async () => {
                try {
                    await c2.deleteSession(session.id);
                    toastSuccess(t('c2.sessions.toastSessionDeleted', null, '会话记录已删除'));
                    setCheckedIds(current => current.filter(id => id !== session.id));
                    if (selectedId === session.id) select('');
                    reload();
                } catch (err) {
                    toastError(err);
                }
            }
        });
    };

    const hasActiveFilters = Boolean(status || listenerId || keyword.trim() || suspicious);

    return (
        <div className="c2-page" id="page-c2-sessions">
            <PageHeader
                title={t('c2.sessions.title', null, '会话管理')}
                description={t('c2.sessions.pageDesc', null, '查看上线会话，下发命令、浏览文件并管理任务历史')}
                extra={[
                    <Button
                        key="batch-delete"
                        type="danger"
                        disabled={!canDelete || !checkedIds.length}
                        onClick={removeSelected}
                    >
                        {t('c2.sessions.batchDelete', null, '批量删除')}
                    </Button>,
                    <Button
                        key="delete-filtered"
                        type="danger"
                        theme="outline"
                        disabled={!canDelete || !sessions.length}
                        onClick={removeFiltered}
                    >
                        {t('c2.sessions.deleteFiltered', null, '删除筛选结果')}
                    </Button>,
                    <Button key="refresh" icon={<IconRefresh />} onClick={() => reload()} loading={loading}>
                        {t('common.refresh', null, '刷新')}
                    </Button>
                ]}
            />

            <ErrorBanner error={error} onRetry={reload} />

            <div className="c2-session-layout">
                <aside className="c2-session-sidebar">
                    <div className="c2-session-filters">
                        <div className="c2-session-filter-row">
                            <Select
                                size="small"
                                value={status}
                                onChange={value => { setStatus(value || ''); setSuspicious(false); }}
                                style={{ width: '100%' }}
                                optionList={[{ value: '', label: t('c2.sessions.filterAllStatus', null, '全部状态') },
                                    ...sessionStatusOptions(t)]}
                            />
                            <Select
                                size="small"
                                value={listenerId}
                                onChange={value => { setListenerId(value || ''); setSuspicious(false); }}
                                style={{ width: '100%' }}
                                optionList={[{ value: '', label: t('c2.sessions.filterAllListeners', null, '全部监听器') },
                                    ...listeners.map(item => ({ value: item.id, label: item.name || item.id }))]}
                            />
                        </div>
                        <Input
                            size="small"
                            value={keyword}
                            onChange={value => { setKeyword(value); if (suspicious) setSuspicious(false); }}
                            prefix={<IconSearch />}
                            placeholder={t('c2.sessions.filterSearchPlaceholder', null, '搜索主机名 / 用户 / IP')}
                        />
                        <div className="c2-session-filter-foot">
                            <Checkbox
                                checked={allChecked}
                                indeterminate={indeterminate}
                                disabled={!sessions.length}
                                onChange={event => toggleAll(Boolean(event.target.checked))}
                            >
                                <Text size="small">{t('c2.sessions.selectAll', null, '全选')}</Text>
                            </Checkbox>
                            <div className="c2-session-quick-links">
                                <button
                                    type="button"
                                    className="c2-link-btn"
                                    disabled={!hasActiveFilters}
                                    onClick={resetFilters}
                                >
                                    {t('c2.sessions.filterReset', null, '重置')}
                                </button>
                                <button
                                    type="button"
                                    className={`c2-link-btn ${suspicious ? 'is-active' : ''}`}
                                    onClick={toggleSuspiciousQuickFilter}
                                >
                                    {t('c2.sessions.filterSuspicious', null, '疑似误报')}
                                </button>
                            </div>
                        </div>
                        <div className="c2-session-filter-subfoot">
                            <Text type="tertiary" size="small">
                                {t('c2.sessions.filterCount', { n: sessions.length, selected: checkedIds.length }, '共 {{n}} 条，已选 {{selected}}')}
                            </Text>
                            <Checkbox checked={autoRefresh} onChange={event => setAutoRefresh(Boolean(event.target.checked))}>
                                <Text size="small">{t('c2.sessions.autoRefresh', null, '自动刷新')}</Text>
                            </Checkbox>
                        </div>
                    </div>

                    <div className="c2-session-list">
                        {loading && !sessions.length && <div className="c2-session-loading"><Spin /></div>}
                        {!loading && sessions.length === 0 && (
                            <Empty
                                title={hasActiveFilters ? t('c2.sessions.emptyFilter', null, '没有符合筛选条件的会话') : t('c2.sessions.listEmpty', null, '暂无会话')}
                                description={null}
                                style={{ padding: 24 }}
                            />
                        )}
                        {sessions.map(session => (
                            <div
                                key={session.id}
                                role="button"
                                tabIndex={0}
                                className={`c2-session-item ${session.id === selectedId ? 'is-active' : ''}`}
                                onClick={() => select(session.id)}
                                onKeyDown={event => {
                                    if (event.key === 'Enter' || event.key === ' ') {
                                        event.preventDefault();
                                        select(session.id);
                                    }
                                }}
                            >
                                <div className="c2-session-item-check" onClick={event => event.stopPropagation()}>
                                    <Checkbox
                                        checked={checkedSet.has(session.id)}
                                        aria-label={session.hostname || session.id}
                                        onChange={event => toggleOne(session.id, Boolean(event.target.checked))}
                                    />
                                </div>
                                <div className="c2-session-item-body">
                                    <div className="c2-session-item-head">
                                        <span className="c2-session-host-wrap">
                                            <span className={`c2-live-dot is-${session.status || 'active'}`} aria-hidden="true" />
                                            <span className="c2-session-host">{session.hostname || t('c2.sessions.unknownHost', null, '未知')}</span>
                                        </span>
                                        <Tag size="small" color={SESSION_STATUS_COLOR[session.status] || 'grey'}>
                                            {t(`c2.sessions.${session.status || 'active'}`, null, session.status || '—')}
                                        </Tag>
                                    </div>
                                    <div className="c2-session-item-meta">
                                        <span className="c2-meta-pill">{session.username || '—'}</span>
                                        <span className="c2-meta-pill c2-mono">{session.os || '—'}/{session.arch || '—'}</span>
                                        {session.isAdmin && <Tag size="small" color="amber">{t('c2.sessions.rootBadge', null, 'ROOT')}</Tag>}
                                    </div>
                                    <div className="c2-session-item-meta">
                                        <span className="c2-mono">{session.internalIp || session.externalIp || '—'}</span>
                                        <span className="c2-mono">PID {session.pid != null ? session.pid : '—'}</span>
                                    </div>
                                    <div className="c2-session-item-foot">
                                        <TimeText value={session.lastCheckIn} />
                                        {canDelete && (
                                            <button
                                                type="button"
                                                className="c2-card-delete-btn"
                                                onClick={event => removeSingleCard(event, session)}
                                            >
                                                {t('c2.sessions.cardDeleteSession', null, '删除会话')}
                                            </button>
                                        )}
                                    </div>
                                </div>
                            </div>
                        ))}
                    </div>
                </aside>

                <section className="c2-session-main">
                    {selected ? (
                        <SessionDetail
                            key={selected.id}
                            session={selected}
                            canWrite={canWrite}
                            canDelete={canDelete}
                            externalTaskTick={externalTaskTick}
                            onChanged={() => reload({ silent: true })}
                            onDeleted={() => { select(''); reload(); }}
                        />
                    ) : (
                        <Empty
                            title={sessions.length ? t('c2.sessions.selectPromptTitle', null, '选择会话') : t('c2.sessions.emptyTitle', null, '暂无在线会话')}
                            description={sessions.length
                                ? t('c2.sessions.selectPromptHint', null, '在左侧列表中点击一个会话，查看终端、文件与任务详情。')
                                : t('c2.sessions.emptyHint', null, '启动监听器并投放载荷后，新上线会话将在此实时显示。')}
                            style={{ padding: 64 }}
                        />
                    )}
                </section>
            </div>
        </div>
    );
}
