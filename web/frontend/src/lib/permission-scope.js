// Match Session.ScopeFor. A permission-specific scope takes precedence over
// the account-wide fallback. Missing or malformed input cannot grant a write.
export function permissionScope(access, permission) {
    if (!Array.isArray(access?.permissions)) return null;
    if (!access.permissions.includes(permission)) return 'none';
    const scopes = access.permission_scopes ?? access.permissionScopes;
    if (scopes != null && (typeof scopes !== 'object' || Array.isArray(scopes))) return null;
    const override = scopes?.[permission];
    if (override != null && typeof override !== 'string') return null;
    const scope = override?.trim() || (typeof access.scope === 'string' && access.scope.trim());
    return ['all', 'assigned', 'own'].includes(scope) ? scope : null;
}

// Reset only views whose authorization changed. Never put credentials in a React key.
export function visibilityKey(access, ...permissions) {
    return JSON.stringify([
        access?.user?.id, access?.user?.username,
        ...permissions.map(permission => permissionScope(access, permission))
    ]);
}
