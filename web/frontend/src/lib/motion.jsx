/**
 * 全站统一动效令牌与共享交互原语：
 * - 统一弹簧参数、时长梯度与三次贝塞尔缓动曲线（与 styles/app.css CSS 变量严格对齐）
 * - 自动遵循系统 prefers-reduced-motion 与移动端触控降级
 * - 提供路由轻量切换（PageTransition）、数字机械滚动（AnimatedNumber / NumberFlowGroup）与进退场容器
 */
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { AnimatePresence, MotionConfig, motion, useReducedMotion } from 'motion/react';
import NumberFlow, { NumberFlowGroup, useCanAnimate } from '@number-flow/react';
import { formatNumber } from './format';
import { useI18n } from './i18n';

export { AnimatePresence, NumberFlowGroup, motion, useReducedMotion };

/** 与 app.css 中 --cs-ease-* 保持同一组控制点 */
export const EASE_OUT = [0.22, 1, 0.36, 1];
export const EASE_IN_OUT = [0.4, 0, 0.2, 1];

export const DURATION = {
    instant: 0.09,
    fast: 0.15,
    normal: 0.22,
    slow: 0.34
};

/** 紧凑跟手的交互弹簧：无多余回弹，~170ms 收敛 */
export const SPRING_SNAPPY = {
    type: 'spring',
    stiffness: 460,
    damping: 36,
    mass: 0.8
};

/** 卡片、停靠栏与列表重排的柔和弹簧：~220ms 自然归位 */
export const SPRING_PANEL = {
    type: 'spring',
    stiffness: 360,
    damping: 32,
    mass: 0.9
};

export const NUMBER_FLOW_TIMING = {
    transformTiming: { duration: 520, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' },
    spinTiming: { duration: 520, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' },
    opacityTiming: { duration: 240, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' }
};

export function MotionProvider({ children }) {
    return (
        <MotionConfig reducedMotion="user" transition={SPRING_SNAPPY}>
            {children}
        </MotionConfig>
    );
}

/**
 * 路由级页面过渡：
 * - 普通滚动页使用 10px 上浮 + 240ms 减速曲线渐显，同级网格卡片保持统一相对坐标，动画结束后 transform 自动归为 none
 * - 全屏工作区页（如对话页）做平滑透明度过渡，避免分栏边框位移
 */
export function PageTransition({ pageKey, workspace = false, children }) {
    return (
        <motion.div
            key={pageKey}
            className={`cs-page-transition${workspace ? ' is-workspace' : ''}`}
            initial={workspace ? { opacity: 0 } : { opacity: 0, y: 10 }}
            animate={workspace ? { opacity: 1 } : { opacity: 1, y: 0 }}
            transition={{ duration: DURATION.normal, ease: EASE_OUT }}
        >
            {children}
        </motion.div>
    );
}

const ASCII_METRIC_PATTERN = /^([+-]?)\s*(\d{1,3}(?:,\d{3})+|\d+)(?:\.(\d+))?(\s*(?:%|ms|s|B|KB|MB|GB|TB|K|M|\+|毫秒|秒|万|百万|亿))?$/;

export function parseMetricNumber(value, locale = 'zh-CN') {
    if (typeof value === 'number') {
        if (!Number.isFinite(value)) return null;
        const integer = Number.isInteger(value);
        return {
            text: formatNumber(value, locale),
            numeric: value,
            locales: locale,
            format: {
                useGrouping: true,
                minimumFractionDigits: 0,
                maximumFractionDigits: integer ? 0 : 2
            },
            prefix: '',
            suffix: ''
        };
    }
    if (typeof value !== 'string') return null;
    const trimmed = value.trim();
    if (!trimmed || trimmed === '—' || trimmed === '…' || trimmed === '-') return null;

    const match = ASCII_METRIC_PATTERN.exec(trimmed);
    if (!match) return null;
    const [, sign = '', intPart, fracPart, suffix = ''] = match;
    // 保留形如 "01" 的前导零编号，不作为统计数值滚动
    if (! intPart.includes(',') && intPart.length > 1 && intPart.startsWith('0')) {
        return null;
    }
    const cleanNumber = Number(`${sign}${intPart.replaceAll(',', '')}${fracPart !== undefined ? `.${fracPart}` : ''}`);
    if (!Number.isFinite(cleanNumber)) return null;
    const fractionDigits = fracPart !== undefined ? fracPart.length : 0;
    const useGrouping = intPart.includes(',') || Math.abs(cleanNumber) < 1000;
    return {
        text: trimmed,
        numeric: cleanNumber,
        locales: 'en-US',
        format: {
            useGrouping,
            minimumFractionDigits: fractionDigits,
            maximumFractionDigits: fractionDigits
        },
        prefix: sign === '+' ? '+' : '',
        suffix
    };
}

const GLYPH_STYLE_ATTR = 'data-cs-glyph-style';

/**
 * 将 NumberFlow Shadow DOM 内的滚轮字符投影到 ::before 伪元素：
 * 既完整保留 WAAPI 机械滚轮视觉动画，又消除隐藏数字列（0-9）对 DOM 文本提取、复制与无障碍树的影响。
 */
function projectShadowGlyphs(root) {
    if (!root) return;
    if (!root.querySelector(`style[${GLYPH_STYLE_ATTR}]`)) {
        const style = document.createElement('style');
        style.setAttribute(GLYPH_STYLE_ATTR, '1');
        style.textContent = '.digit__num::before, .symbol__value::before { content: attr(data-glyph); }';
        root.appendChild(style);
    }
    const nodes = root.querySelectorAll('.digit__num, .symbol__value');
    for (const node of nodes) {
        if (node.childNodes.length > 0) {
            const raw = node.textContent;
            if (raw) node.setAttribute('data-glyph', raw);
            node.textContent = '';
        }
    }
}

/**
 * 统计指标滚动数字：
 * - Light DOM 保留 .cs-sr-only 原文，兼容屏幕阅读器、文本复制与精确文本断言
 * - Shadow DOM 内使用 NumberFlow 渲染平滑滚动轮盘，系统开启减少动态效果时自动退化为纯文本
 */
export function AnimatedNumber({ value, className = '' }) {
    const canAnimate = useCanAnimate();
    const reducedMotion = useReducedMotion();
    const { lang } = useI18n();
    const flowRef = useRef(null);
    const parsed = useMemo(() => parseMetricNumber(value, lang), [value, lang]);
    const active = Boolean(parsed && canAnimate && !reducedMotion);
    // 首屏挂载从 0 平滑滚入目标值，后续刷新直接从旧值滚向新值；Light DOM (.cs-sr-only) 始终同步保持目标文本
    const [displayNumeric, setDisplayNumeric] = useState(() => (active ? 0 : (parsed?.numeric ?? 0)));

    useEffect(() => {
        if (!parsed) return undefined;
        if (!active) {
            setDisplayNumeric(parsed.numeric);
            return undefined;
        }
        const frame = requestAnimationFrame(() => {
            setDisplayNumeric(parsed.numeric);
        });
        return () => cancelAnimationFrame(frame);
    }, [active, parsed]);

    useLayoutEffect(() => {
        if (!active) return undefined;
        const root = flowRef.current?.shadowRoot;
        if (!root) return undefined;
        projectShadowGlyphs(root);
        const observer = new MutationObserver(() => projectShadowGlyphs(root));
        observer.observe(root, { childList: true, subtree: true });
        return () => observer.disconnect();
    }, [active, displayNumeric, parsed?.text]);

    if (!parsed) {
        return <>{value ?? '—'}</>;
    }
    if (!active) {
        return <>{parsed.text}</>;
    }
    return (
        <span className={`cs-number-flow-wrap ${className}`.trim()}>
            <span className="cs-sr-only">{parsed.text}</span>
            <NumberFlow
                ref={flowRef}
                aria-hidden="true"
                className="cs-number-flow"
                value={displayNumeric}
                locales={parsed.locales}
                format={parsed.format}
                prefix={parsed.prefix}
                suffix={parsed.suffix}
                transformTiming={NUMBER_FLOW_TIMING.transformTiming}
                spinTiming={NUMBER_FLOW_TIMING.spinTiming}
                opacityTiming={NUMBER_FLOW_TIMING.opacityTiming}
                willChange={false}
            />
        </span>
    );
}
