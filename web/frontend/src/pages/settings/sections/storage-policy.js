export function intOr(raw, fallback) {
    const value = parseInt(raw, 10);
    return Number.isFinite(value) && value >= 0 ? value : fallback;
}

export function policyFromMeta(meta) {
    const categories = {};
    for (const item of meta.categories || []) {
        categories[item.key] = { enabled: Boolean(item.enabled), retention_days: Number(item.retention_days) || 0 };
    }
    return {
        auto_clean: Boolean(meta.auto_clean),
        interval_minutes: Number(meta.interval_minutes) || 0,
        orphan_grace_days: Number(meta.orphan_grace_days) || 0,
        active_grace_hours: Number(meta.active_grace_hours) || 0,
        categories
    };
}

// Send only edited fields. Their previous values are checked under the same
// server-side lock as the write, including false switches and zero-day values.
export function policyChanges(meta, draft) {
    const base = {};
    const patch = {};
    const original = policyFromMeta(meta);
    const next = {
        auto_clean: Boolean(draft.auto_clean),
        interval_minutes: Math.max(5, intOr(draft.interval_minutes, 5)),
        orphan_grace_days: intOr(draft.orphan_grace_days, 0),
        active_grace_hours: Math.max(1, intOr(draft.active_grace_hours, 1))
    };
    for (const [key, value] of Object.entries(next)) {
        if (value !== original[key]) {
            base[key] = original[key];
            patch[key] = value;
        }
    }
    for (const [key, value] of Object.entries(draft.categories)) {
        const prev = original.categories[key];
        if (!prev) continue;
        const fields = { enabled: Boolean(value.enabled), retention_days: intOr(value.retention_days, 0) };
        for (const [field, updated] of Object.entries(fields)) {
            if (prev[field] === updated) continue;
            base.categories ??= {};
            patch.categories ??= {};
            base.categories[key] ??= {};
            patch.categories[key] ??= {};
            base.categories[key][field] = prev[field];
            patch.categories[key][field] = updated;
        }
    }
    return { base, patch };
}

export function policyApplied(meta, patch) {
    if (!meta) return false;
    return Object.entries(patch).every(([key, value]) => {
        if (key !== 'categories') return meta[key] === value;
        return Object.entries(value).every(([id, fields]) => {
            const current = meta.categories?.find(item => item.key === id);
            return current && Object.entries(fields).every(([name, next]) => current[name] === next);
        });
    });
}
