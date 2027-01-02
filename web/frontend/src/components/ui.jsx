/**
 * 共享展示组件：页面骨架、指标卡、表格、空状态、标签、Markdown 与 JSON 视图。
 * 业务页面统一使用这些组件，避免各页重复写样式。
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
    Banner, Button, Card, Collapsible, Descriptions, Empty, Modal, SideSheet, Skeleton, Space, Table, Tag, Toast, Typography
} from '@douyinfe/semi-ui';
import { marked } from 'marked';
import DOMPurify from 'dompurify';
import { IconChevronDown, IconChevronUp, IconCopy, IconInbox, IconRefresh, IconTick } from '@douyinfe/semi-icons';
import { translate } from '../lib/messages.js';
import { useT } from '../lib/i18n';
import { SEVERITY_LABEL, SEVERITY_ORDER, severityColor, statusColor } from '../lib/format';
import { errorMessage } from '../lib/http';
import { AnimatedNumber, DURATION, EASE_OUT, NumberFlowGroup, motion } from '../lib/motion';

const { Title, Text, Paragraph } = Typography;

export function toastSuccess(content) {
    Toast.success({ content, duration: 2 });
}

export function toastWarning(content) {
    Toast.warning({ content, duration: 3 });
}

export function toastError(error, fallback) {
    Toast.error({ content: errorMessage(error, fallback), duration: 4 });
}

export function PageHeader({ title, description, extra, children }) {
    return (
        <header className="cs-page-header">
            <div className="cs-page-header-main">
                <Title heading={3} className="cs-page-title">{title}</Title>
                {description && <Text type="tertiary" className="cs-page-desc">{description}</Text>}
                {children}
            </div>
            {extra && <Space className="cs-page-header-extra" wrap>{extra}</Space>}
        </header>
    );
}

export function SectionCard({ title, description, extra, children, className = '', bodyClassName = '' }) {
    return (
        <Card
            className={`cs-section-card ${className}`}
            title={title ? <span className="cs-section-title">{title}</span> : undefined}
            headerExtraContent={extra}
            bordered={false}
        >
            {description && <Paragraph type="tertiary" className="cs-section-desc">{description}</Paragraph>}
            <div className={bodyClassName}>{children}</div>
        </Card>
    );
}

export function StatGrid({ metrics, columns = 4 }) {
    return (
        <NumberFlowGroup>
            <div className="cs-stat-grid" style={{ '--cs-stat-columns': columns }}>
                {metrics.map(metric => (
                    <StatCard key={metric.id || metric.label} {...metric} />
                ))}
            </div>
        </NumberFlowGroup>
    );
}

export function StatCard({ label, value, valueTitle, detail, tone, severity, icon, onClick, pressed, loading = false }) {
    // 首次加载展示骨架屏；已有数据后点击“刷新”保留已挂载的 NumberFlow，确保旧值平滑滚向新值而不闪烁卸载
    const hasLoadedRef = useRef(!loading);
    if (!loading) hasLoadedRef.current = true;
    const showSkeleton = loading && !hasLoadedRef.current;
    const refreshing = loading && hasLoadedRef.current;

    const content = (
        <>
            <span className="cs-stat-head">
                <Text type="tertiary" className="cs-stat-label">{label}</Text>
                {icon && <span className={`cs-stat-icon ${tone ? `tone-${tone}` : ''}`} aria-hidden="true">{icon}</span>}
            </span>
            <Skeleton loading={showSkeleton} placeholder={<Skeleton.Title style={{ width: '60%', height: 36, margin: '8px 0' }} />}>
                <span className={`cs-stat-value ${tone ? `tone-${tone}` : ''}${refreshing ? ' is-refreshing' : ''}`} title={valueTitle}>
                    <AnimatedNumber value={value ?? '—'} />
                </span>
            </Skeleton>
            {detail && <span className="cs-stat-detail">{detail}</span>}
        </>
    );
    return onClick ? (
        <Button
            className="cs-stat-card is-clickable"
            theme="borderless"
            onClick={onClick}
            aria-label={String(label)}
            aria-pressed={pressed}
            data-severity={severity}
        >
            {content}
        </Button>
    ) : (
        <Card className="cs-stat-card" data-severity={severity} bordered={false}>{content}</Card>
    );
}

export function DataTable({
    columns, dataSource, rowKey = 'id', activeRowKey, loading, pagination, emptyText, onRefresh,
    toolbar, size = 'default', className = '', onRow, ...rest
}) {
    const t = useT();
    const hasActive = activeRowKey !== undefined && activeRowKey !== null && activeRowKey !== '';
    const resolveKey = typeof rowKey === 'function' ? rowKey : item => item?.[rowKey];
    const mergedOnRow = hasActive || onRow
        ? (record, index) => {
            const base = onRow?.(record, index) || {};
            const isActive = hasActive && String(resolveKey(record, index)) === String(activeRowKey);
            if (!isActive) return base;
            return {
                ...base,
                'data-active-row': 'true',
                className: [base.className, 'cs-table-row-active'].filter(Boolean).join(' ')
            };
        }
        : undefined;
    const mergedPagination = pagination === false ? false : {
        pageSize: 10,
        showSizeChanger: true,
        pageSizeOpts: [10, 20, 50, 100],
        showTotal: true,
        ...(pagination || {})
    };
    return (
        <div className={`cs-table-wrap ${className}`}>
            {(toolbar || onRefresh) && (
                <div className="cs-table-toolbar">
                    <div className="cs-table-toolbar-main">{toolbar}</div>
                    {onRefresh && (
                        <Button icon={<IconRefresh />} theme="borderless" onClick={onRefresh} loading={loading}>
                            {t('common.refresh', null, '刷新')}
                        </Button>
                    )}
                </div>
            )}
            <div className="cs-table-scroll">
                <Table
                    columns={columns}
                    dataSource={dataSource || []}
                    rowKey={rowKey}
                    loading={loading}
                    pagination={mergedPagination}
                    size={size}
                    onRow={mergedOnRow}
                    empty={<Empty image={<IconInbox size="extra-large" />} title={emptyText || t('common.noData', null, '暂无数据')} description={null} className="cs-table-empty" />}
                    {...rest}
                />
            </div>
        </div>
    );
}

export function ErrorBanner({ error, onRetry }) {
    const t = useT();
    if (!error) return null;
    return (
        <motion.div
            initial={{ opacity: 0, y: -4 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: DURATION.fast, ease: EASE_OUT }}
        >
            <Banner
                type="danger"
                bordered
                closeIcon={null}
                className="cs-error-banner"
                description={<Space wrap>
                    <span>{errorMessage(error, t('common.loadFailed', null, '加载失败'))}</span>
                    {onRetry && <Button size="small" onClick={onRetry}>{t('common.refresh', null, '刷新')}</Button>}
                </Space>}
            />
        </motion.div>
    );
}

const SEVERITY_I18N_KEYS = {
    critical: 'dashboard.severityCritical',
    high: 'dashboard.severityHigh',
    medium: 'dashboard.severityMedium',
    low: 'dashboard.severityLow',
    info: 'dashboard.severityInfo'
};

export function SeverityTag({ severity, size = 'small' }) {
    const t = useT();
    const key = String(severity || '').trim().toLowerCase();
    const i18nKey = SEVERITY_I18N_KEYS[key];
    const text = i18nKey ? t(i18nKey, null, SEVERITY_LABEL[key] || severity) : (SEVERITY_LABEL[key] || severity || '—');
    return (
        <Tag size={size} color={severityColor(key)} shape="circle" className="cs-severity-tag"
            data-severity={SEVERITY_ORDER.includes(key) ? key : undefined}>
            {text}
        </Tag>
    );
}

export function StatusTag({ status, label, size = 'small' }) {
    const key = String(status || '').toLowerCase();
    return <Tag size={size} color={statusColor(key)} shape="square">{label || status || '—'}</Tag>;
}

export function CopyButton({ text, label, size = 'default', theme = 'borderless' }) {
    const t = useT();
    const [copied, setCopied] = useState(false);
    const timerRef = useRef(null);
    useEffect(() => () => clearTimeout(timerRef.current), []);
    return (
        <Button
            size={size}
            theme={theme}
            icon={copied ? <IconTick style={{ color: 'var(--semi-color-success)' }} /> : <IconCopy />}
            aria-label={label || t('common.copy', null, '复制')}
            onClick={async () => {
                try {
                    await navigator.clipboard.writeText(String(text ?? ''));
                    setCopied(true);
                    clearTimeout(timerRef.current);
                    timerRef.current = setTimeout(() => setCopied(false), 1400);
                    toastSuccess(t('common.copied', null, '已复制'));
                } catch (error) {
                    toastError(error, t('common.copyFailed', null, '复制失败'));
                }
            }}
        >
            {label}
        </Button>
    );
}

function blockExternalTrackingImages(sanitizedHtml) {
    if (!sanitizedHtml || typeof DOMParser === 'undefined' || !sanitizedHtml.includes('<img')) {
        return sanitizedHtml;
    }
    try {
        const doc = new DOMParser().parseFromString(sanitizedHtml, 'text/html');
        const currentOrigin = typeof window !== 'undefined' && window.location ? window.location.origin : '';
        let mutated = false;
        doc.querySelectorAll('img').forEach(img => {
            const rawSrc = (img.getAttribute('src') || '').trim();
            if (!rawSrc) return;
            const lower = rawSrc.toLowerCase();
            if (lower.startsWith('data:') || lower.startsWith('blob:') || rawSrc.startsWith('/')) {
                return;
            }
            let isExternal = lower.startsWith('http://') || lower.startsWith('https://') || rawSrc.startsWith('//');
            if (isExternal && currentOrigin) {
                try {
                    const parsed = new URL(rawSrc, currentOrigin);
                    if (parsed.origin === currentOrigin) isExternal = false;
                } catch {
                    isExternal = true;
                }
            }
            if (isExternal) {
                const anchor = doc.createElement('a');
                anchor.setAttribute('href', rawSrc);
                anchor.setAttribute('target', '_blank');
                anchor.setAttribute('rel', 'noopener noreferrer');
                const alt = (img.getAttribute('alt') || '').trim();
                anchor.textContent = alt ? `[External Image: ${alt}]` : `[External Image: ${rawSrc}]`;
                img.replaceWith(anchor);
                mutated = true;
            }
        });
        return mutated ? doc.body.innerHTML : sanitizedHtml;
    } catch {
        return sanitizedHtml;
    }
}

export function MarkdownView({ content, className = '' }) {
    const html = useMemo(() => {
        const raw = marked.parse(String(content ?? ''), { breaks: true, gfm: true });
        const clean = DOMPurify.sanitize(raw, { ADD_ATTR: ['target', 'rel'] });
        return blockExternalTrackingImages(clean);
    }, [content]);
    return <div className={`cs-markdown ${className}`} dangerouslySetInnerHTML={{ __html: html }} />;
}

export function JsonViewer({ value, collapsed = false, title }) {
    const [open, setOpen] = useState(!collapsed);
    const t = useT();
    const text = useMemo(() => {
        try {
            return JSON.stringify(value, null, 2);
        } catch (error) {
            return String(value);
        }
    }, [value]);
    return (
        <div className="cs-json-viewer">
            <div className="cs-json-viewer-head">
                <Text strong>{title || 'JSON'}</Text>
                <Space spacing={4}>
                    <CopyButton text={text} />
                    <Button theme="borderless" size="small" icon={open ? <IconChevronUp /> : <IconChevronDown />}
                        aria-expanded={open} aria-label={t(open ? 'common.collapse' : 'common.expand', null, open ? '收起' : '展开')}
                        onClick={() => setOpen(current => !current)} />
                </Space>
            </div>
            <Collapsible isOpen={open}>
                <pre className="cs-json-viewer-body">{text}</pre>
            </Collapsible>
        </div>
    );
}

export function KeyValueList({ items, columns = 2 }) {
    return (
        <Descriptions className="cs-description-list" layout="horizontal" align="plain" column={columns}
            data={items.filter(Boolean).map(item => ({ key: item.label, value: item.value ?? '—' }))} />
    );
}

export function confirmAction({ title, content, okText, cancelText = translate('common.cancel', null, '取消'), danger = true, onOk }) {
    Modal.confirm({
        title,
        content,
        okText: okText || translate('common.ok', null, '确定'),
        cancelText,
        okButtonProps: danger ? { type: 'danger' } : undefined,
        onOk
    });
}

const DRAWER_FOCUSABLE = 'a[href], button, input, select, textarea, iframe, [tabindex], [contenteditable="true"]';

export function Drawer({
    title, visible, onCancel, width = 560, footer, children, className, closeOnEsc = true, mask = true, maskClosable = true,
    onOk, formId, okText, cancelText, okButtonProps, cancelButtonProps, confirmLoading, contentKey, ...rest
}) {
    const t = useT();
    const dialogRef = useRef(null);
    const [pending, setPending] = useState(false);
    const loading = confirmLoading ?? pending;

    // SideSheet owns the dialog DOM and reserves its wrapper props for animation.
    const focusDialog = useCallback(anchor => {
        const dialog = anchor?.closest('[role="dialog"]');
        if (!dialog) return;
        dialogRef.current = dialog;
        const trigger = document.activeElement;
        if (mask) {
            dialog.setAttribute('aria-modal', 'true');
            queueMicrotask(() => {
                if (dialogRef.current === dialog && !dialog.contains(document.activeElement)) {
                    dialog.focus({ preventScroll: true });
                }
            });
        }
        return () => {
            dialogRef.current = null;
            if (!mask) return;
            dialog.removeAttribute('aria-modal');
            const active = document.activeElement;
            if (trigger?.isConnected && (dialog.contains(active) || active === document.body)) {
                trigger.focus({ preventScroll: true });
            }
        };
    }, [mask]);

    useEffect(() => {
        if (!visible) return;
        const handleKeyDown = event => {
            const dialog = dialogRef.current;
            const active = document.activeElement;
            if (event.defaultPrevented || !dialog?.contains(active)) return;
            if (event.key === 'Escape' && closeOnEsc && onCancel) {
                event.preventDefault();
                onCancel(event);
            }
            if (event.key !== 'Tab' || !mask) return;

            const tabbable = [...dialog.querySelectorAll(DRAWER_FOCUSABLE)]
                .filter(node => node.tabIndex >= 0 && !node.matches(':disabled') && node.getClientRects().length);
            const first = tabbable[0];
            const last = tabbable.at(-1);
            if (!first || (event.shiftKey ? active === first || active === dialog : active === last)) {
                event.preventDefault();
                (event.shiftKey ? last : first)?.focus();
            }
        };
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [closeOnEsc, mask, onCancel, visible]);

    const handleOk = event => {
        if (loading) return;
        const result = onOk?.(event);
        if (confirmLoading === undefined && typeof result?.then === 'function') {
            setPending(true);
            const finish = () => setPending(false);
            Promise.resolve(result).then(finish, finish);
        }
    };

    const actions = footer === undefined && (onOk || formId) ? (
        <>
            {onCancel && (
                <Button type="tertiary" onClick={onCancel} {...cancelButtonProps}>
                    {cancelText || t('common.cancel', null, '取消')}
                </Button>
            )}
            <Button
                theme="solid"
                type="primary"
                {...okButtonProps}
                loading={loading}
                disabled={loading || okButtonProps?.disabled}
                onClick={formId ? undefined : handleOk}
                form={formId}
                htmlType={formId ? 'submit' : 'button'}
            >
                {okText || t('common.ok', null, '确定')}
            </Button>
        </>
    ) : footer;

    return (
        <SideSheet
            title={title}
            visible={visible}
            onCancel={onCancel}
            width={width}
            footer={actions}
            mask={mask}
            maskClosable={maskClosable && !loading}
            closeOnEsc={false}
            className={`cs-drawer ${className || ''}`}
            aria-label={typeof title === 'string' ? title : undefined}
            {...rest}
        >
            <span hidden ref={focusDialog} />
            {contentKey !== undefined && contentKey !== null && contentKey !== '' ? (
                <motion.div
                    key={String(contentKey)}
                    className="cs-drawer-content-switch"
                    initial={{ opacity: 0, y: 6 }}
                    animate={{ opacity: 1, y: 0 }}
                    transition={{ duration: DURATION.fast, ease: EASE_OUT }}
                >
                    {children}
                </motion.div>
            ) : children}
        </SideSheet>
    );
}
