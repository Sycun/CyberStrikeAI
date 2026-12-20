/**
 * Internationalization: reuses the existing web/static/i18n/*.json entries and
 * keeps key names aligned with the backend and documentation.
 */
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { activateLocale, createTranslator } from './messages.js';

export const LANGUAGES = [
    { id: 'zh-CN', label: '简体中文' },
    { id: 'en-US', label: 'English' },
    { id: 'ru-RU', label: 'Русский' },
    { id: 'ar-SA', label: 'العربية' }
];

const STORAGE_KEY = 'csai_lang';
const DEFAULT_LANG = 'en-US';
const RESOURCE_PREFIX = '/static/i18n';
const cache = new Map();

export function detectLanguage() {
    try {
        const stored = localStorage.getItem(STORAGE_KEY);
        if (stored && LANGUAGES.some(item => item.id === stored)) return stored;
    } catch (error) { /* storage unavailable */ }
    const nav = String(navigator.language || '').toLowerCase();
    if (nav.startsWith('zh')) return 'zh-CN';
    if (nav.startsWith('ru')) return 'ru-RU';
    if (nav.startsWith('ar')) return 'ar-SA';
    if (nav.startsWith('en')) return 'en-US';
    return DEFAULT_LANG;
}

function loadResource(lang) {
    if (!cache.has(lang)) {
        cache.set(lang, fetch(`${RESOURCE_PREFIX}/${lang}.json`, { cache: 'no-cache' })
            .then(response => {
                if (!response.ok) throw new Error(String(response.status));
                return response.json();
            })
            .catch(() => {
                cache.delete(lang);
                return {};
            }));
    }
    return cache.get(lang);
}

const I18nContext = createContext({ lang: DEFAULT_LANG, t: createTranslator(), ready: false, setLanguage: () => {} });

export function I18nProvider({ children }) {
    const [requested, setRequested] = useState(detectLanguage);
    const [locale, setLocale] = useState(null);

    useEffect(() => {
        let cancelled = false;
        // Keep the previous tree mounted while loading. Language, direction,
        // imperative messages and React translations switch as a unit.
        Promise.all([loadResource(requested), loadResource('en-US'), loadResource('zh-CN')])
            .then(([current, english, chinese]) => {
                if (cancelled) return;
                const next = { lang: requested, t: createTranslator(current, english, chinese) };
                activateLocale(next);
                document.documentElement.lang = requested;
                document.documentElement.dir = requested === 'ar-SA' ? 'rtl' : 'ltr';
                try { localStorage.setItem(STORAGE_KEY, requested); } catch (error) { /* ignore */ }
                setLocale(next);
            });
        return () => { cancelled = true; };
    }, [requested]);

    const previous = useRef(null);
    useEffect(() => {
        if (!locale) return;
        if (previous.current && previous.current !== locale.lang) {
            window.dispatchEvent(new CustomEvent('csai:languagechange', { detail: { lang: locale.lang } }));
        }
        previous.current = locale.lang;
    }, [locale]);

    const setLanguage = useCallback(next => {
        if (LANGUAGES.some(item => item.id === next)) setRequested(next);
    }, []);

    const value = useMemo(() => ({ ...locale, ready: locale?.lang === requested, setLanguage }),
        [locale, requested, setLanguage]);
    if (!locale) return null;
    return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n() {
    return useContext(I18nContext);
}

export function useT() {
    return useContext(I18nContext).t;
}
