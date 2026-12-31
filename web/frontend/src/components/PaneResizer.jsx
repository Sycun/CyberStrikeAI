/**
 * 共享分栏拖拽调宽手柄与宽度持久化 Hook：
 * - 支持鼠标/触控拖拽、双击恢复默认宽度、方向键无障碍微调与 RTL（ar-SA）镜像方向自动适配
 * - 拖动期间临时禁用文本选择，松手后将栏宽持久化到 localStorage
 */
import { useCallback, useRef, useState } from 'react';
import { useT } from '../lib/i18n';

function clampWidth(value, min, max) {
    const num = Math.round(Number(value));
    if (!Number.isFinite(num)) return min;
    return Math.min(max, Math.max(min, num));
}

export function useResizableWidth(storageKey, { defaultWidth, minWidth, maxWidth }) {
    const [width, setWidthState] = useState(() => {
        try {
            const raw = localStorage.getItem(storageKey);
            if (raw === null) return defaultWidth;
            return clampWidth(Number(raw), minWidth, maxWidth);
        } catch {
            return defaultWidth;
        }
    });

    const setWidth = useCallback(next => {
        setWidthState(prev => {
            const resolved = typeof next === 'function' ? next(prev) : next;
            const clamped = clampWidth(resolved, minWidth, maxWidth);
            try {
                localStorage.setItem(storageKey, String(clamped));
            } catch {
                /* 忽略存储受限异常 */
            }
            return clamped;
        });
    }, [maxWidth, minWidth, storageKey]);

    const resetWidth = useCallback(() => {
        setWidth(defaultWidth);
    }, [defaultWidth, setWidth]);

    return { width, setWidth, resetWidth, minWidth, maxWidth, defaultWidth };
}

export function PaneResizer({ width, minWidth, maxWidth, onResize, onReset, className = '' }) {
    const t = useT();
    const [dragging, setDragging] = useState(false);
    const startRef = useRef(null);
    const label = t('common.resizeSidebar', null, '拖动调整栏宽（双击重置）');

    const onPointerDown = event => {
        if (event.button !== 0 && event.pointerType === 'mouse') return;
        event.preventDefault();
        const target = event.currentTarget;
        target.setPointerCapture?.(event.pointerId);
        const rtl = getComputedStyle(target).direction === 'rtl';
        startRef.current = { x: event.clientX, width, rtl };
        setDragging(true);
        document.body.classList.add('cs-is-resizing');

        const onMove = moveEvent => {
            if (!startRef.current) return;
            const rawDelta = moveEvent.clientX - startRef.current.x;
            const delta = startRef.current.rtl ? -rawDelta : rawDelta;
            onResize(clampWidth(startRef.current.width + delta, minWidth, maxWidth));
        };

        const finish = () => {
            startRef.current = null;
            setDragging(false);
            document.body.classList.remove('cs-is-resizing');
            target.removeEventListener('pointermove', onMove);
            target.removeEventListener('pointerup', finish);
            target.removeEventListener('pointercancel', finish);
        };

        target.addEventListener('pointermove', onMove);
        target.addEventListener('pointerup', finish);
        target.addEventListener('pointercancel', finish);
    };

    const onKeyDown = event => {
        const rtl = getComputedStyle(event.currentTarget).direction === 'rtl';
        const step = event.shiftKey ? 32 : 12;
        if (event.key === 'ArrowRight') {
            event.preventDefault();
            onResize(clampWidth(width + (rtl ? -step : step), minWidth, maxWidth));
        } else if (event.key === 'ArrowLeft') {
            event.preventDefault();
            onResize(clampWidth(width + (rtl ? step : -step), minWidth, maxWidth));
        } else if (event.key === 'Home') {
            event.preventDefault();
            onReset?.();
        }
    };

    return (
        <div
            role="separator"
            tabIndex={0}
            aria-orientation="vertical"
            aria-label={label}
            aria-valuemin={minWidth}
            aria-valuemax={maxWidth}
            aria-valuenow={width}
            title={label}
            className={`cs-pane-resizer${dragging ? ' is-dragging' : ''} ${className}`.trim()}
            onPointerDown={onPointerDown}
            onDoubleClick={onReset}
            onKeyDown={onKeyDown}
        />
    );
}
