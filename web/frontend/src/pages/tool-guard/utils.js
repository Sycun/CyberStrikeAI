/** 调用拦截页的工具函数：配置归一化、字节长度、规则校验与草稿比较。 */
import { translate } from '../../lib/messages.js';

export const MAX_RULES = 100;
const NAME_LIMIT = 200;
const TEXT_LIMIT = 4096;

/** 与服务端 Session.ScopeFor 一致，多个角色的总范围不能扩大写权限范围。 */
export function configWriteScope(access) {
    if (!Array.isArray(access?.permissions)) return null;
    if (!access.permissions.includes('config:write')) return 'none';
    const scope = access.permission_scopes?.['config:write']?.trim() || access.scope?.trim();
    return ['all', 'assigned', 'own'].includes(scope) ? scope : null;
}

export function normalizeConfig(raw) {
    if (!raw || typeof raw.enabled !== 'boolean' || (raw.rules != null && !Array.isArray(raw.rules))) {
        throw new Error(translate('toolGuard.invalidResponse', null, '服务端返回的配置格式不正确'));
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

/** 单条规则校验时使用：忽略总开关与规则启停，只看这一条。 */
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
