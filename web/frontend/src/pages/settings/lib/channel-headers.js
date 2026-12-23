export const MASKED_HEADER = '********';
const HEADER_NAME = /^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/;
const CONTROL_CHARACTER = /[\x00-\x1f\x7f-\x9f]/;

// Keep row identity separate from the editable name until validation succeeds.
export function channelHeaderRows(headers) {
    return Object.entries(headers || {}).map(([name, value], id) => ({ id, savedName: name, name, value }));
}

export function sameHeaderRows(rows, saved) {
    return rows.length === saved.length && rows.every(({ name, value, savedName }, index) =>
        savedName === saved[index].savedName && name === saved[index].name && value === saved[index].value);
}

function endpoint({ provider, base_url }) {
    return base_url.trim().replace(/\/+$/, '') ||
        (provider === 'claude' ? 'https://api.anthropic.com' : 'https://api.openai.com/v1');
}

export function channelHeaderErrors(t, form, baseline) {
    const sameIdentity = form.provider === baseline.provider && endpoint(form) === endpoint(baseline)
        && form.api_key.trim() === baseline.api_key.trim();
    const names = new Set();
    return form.headers.map(({ name, value, savedName }) => {
        const key = name.toLowerCase();
        if (!name.trim()) return { name: t('settingsProbe.headerNameRequired') };
        if (!HEADER_NAME.test(name)) return { name: t('settingsProbe.headerNameInvalid') };
        if (names.has(key)) return { name: t('settingsProbe.headerDuplicate') };
        names.add(key);
        if (!value.trim()) return { value: t('settingsProbe.headerValueRequired') };
        if (CONTROL_CHARACTER.test(value)) return { value: t('settingsProbe.headerValueInvalid') };
        if (value.includes(MASKED_HEADER)) {
            if (value !== MASKED_HEADER || savedName?.toLowerCase() !== key) {
                return { value: t('settingsProbe.headerReenter') };
            }
            if (!sameIdentity) return { value: t('settingsProbe.headerIdentityChanged') };
        }
        return null;
    });
}
