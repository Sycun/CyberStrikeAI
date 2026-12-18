/** String lookup for React and imperative UI (dialogs, toasts and network errors). */
function lookup(resource, key) {
    let node = resource;
    for (const part of key.split('.')) {
        if (!node || typeof node !== 'object' || !Object.hasOwn(node, part)) return;
        node = node[part];
    }
    if (typeof node === 'string') return node;
}

export function createTranslator(current, english, chinese) {
    return (key, vars, fallback) => {
        if (!key) return fallback ?? '';
        const path = String(key);
        const text = lookup(current, path) ?? lookup(english, path) ?? lookup(chinese, path) ?? fallback ?? path;
        if (!vars || typeof text !== 'string') return text;
        return text.replace(/\{\{\s*(\w+)\s*\}\}/g, (match, name) =>
            Object.hasOwn(vars, name) && vars[name] !== undefined ? String(vars[name]) : match);
    };
}

// Outside React these functions read the most recently activated locale at call time.
let active = { lang: 'zh-CN', t: createTranslator() };
export function activateLocale(locale) {
    active = locale;
}
export function currentLanguage() {
    return active.lang;
}
export function translate(...args) {
    return active.t(...args);
}
