/** Helper functions for the tool guard page: config normalization, byte length, rule validation, and draft comparison. */
import { translate } from '../../lib/messages.js';

export const MAX_RULES = 100;
const NAME_LIMIT = 200;
const TEXT_LIMIT = 4096;

/** Matches server-side Session.ScopeFor: combining roles must not widen the write permission scope. */
export function configWriteScope(access) {
    if (!Array.isArray(access?.permissions)) return null;
    if (!access.permissions.includes('config:write')) return 'none';
    const scope = access.permission_scopes?.['config:write']?.trim() || access.scope?.trim();
    return ['all', 'assigned', 'own'].includes(scope) ? scope : null;
}

export function normalizeConfig(raw) {
    if (!raw || typeof raw.enabled !== 'boolean' || (raw.rules != null && !Array.isArray(raw.rules))) {
        throw new Error(translate('toolGuard.invalidResponse', null, "The server returned an invalid configuration"));
    }
    return {
        enabled: raw.enabled,
        rules: (raw.rules || []).map(rule => ({
            id: String(rule.id || ''),
            name: String(rule.name || ''),
            enabled: Boolean(rule.enabled),
            pattern: String(rule.pattern || ''),
            message: String(rule.message || '')
        }))
    };
}

export function newRuleId() {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
        return crypto.randomUUID();
    }
    return `rule-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
}

export function byteLength(text) {
    return new TextEncoder().encode(String(text || '')).length;
}

export function validateRule(rule, mode, t) {
    if (!rule.name.trim()) return t('toolGuard.nameRequired');
    if (!rule.pattern.trim()) return t(mode === 'domain' ? 'toolGuard.invalidDomain' : 'toolGuard.valueRequired');
    if (byteLength(rule.name) > NAME_LIMIT || byteLength(rule.pattern) > TEXT_LIMIT || byteLength(rule.message) > TEXT_LIMIT) {
        return t('toolGuard.fieldTooLong');
    }
    return '';
}

export function isDirty(config, saved) {
    if (!config || !saved) return false;
    return JSON.stringify(config) !== JSON.stringify(saved);
}

export function requestConfig(config) {
    return {
        enabled: Boolean(config?.enabled),
        rules: (config?.rules || []).map(rule => ({
            id: rule.id,
            name: rule.name,
            enabled: Boolean(rule.enabled),
            pattern: rule.pattern,
            message: rule.message
        }))
    };
}

/** Used when validating a single rule: ignore the global switch and rule enabled state, and check only this rule. */
export function singleRuleConfig(rule) {
    return {
        enabled: true,
        rules: [{ id: rule.id, name: rule.name, enabled: true, pattern: rule.pattern, message: rule.message }]
    };
}

// Translate only unchanged defaults for the corresponding rule ID. Keep the
// raw configuration for comparisons, validation, tests and PUT requests.
export function ruleName(t, rule) {
    return t.stored('toolGuard.defaultNames', rule.name, rule.id || '');
}

export function ruleMessage(t, rule) {
    return t.stored('toolGuard.defaultMessages', rule.message, rule.id || '');
}
