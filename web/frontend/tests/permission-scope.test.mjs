import test from 'node:test';
import assert from 'node:assert/strict';
import { permissionScope, visibilityKey } from '../src/lib/permission-scope.js';

const account = {
    user: { id: 'alice' }, scope: 'all',
    permissions: ['audit:read', 'config:write'],
    permissionScopes: { 'audit:read': 'own', 'config:write': ' assigned ' }
};

test('a global role does not expand a narrower permission', () => {
    assert.equal(permissionScope(account, 'config:write'), 'assigned');
    assert.equal(permissionScope(account, 'audit:read'), 'own');
    assert.equal(permissionScope(account, 'rbac:write'), 'none');
    assert.equal(permissionScope({ ...account, permissionScopes: {} }, 'audit:read'), 'all');
    assert.equal(permissionScope({ ...account, permissionScopes: { 'audit:read': 'invalid' } }, 'audit:read'), null);
    assert.equal(permissionScope({ ...account, permissionScopes: { 'audit:read': 1 } }, 'audit:read'), null);
    assert.equal(permissionScope({ ...account, permissionScopes: [] }, 'config:write'), null);
    assert.equal(permissionScope(null, 'audit:read'), null);
});

test('management views reset only for a relevant access change', () => {
    const key = visibilityKey(account, 'audit:read');
    assert.equal(key, visibilityKey({ ...account, permissions: ['audit:read'] }, 'audit:read'));
    assert.notEqual(key, visibilityKey({ ...account, permissionScopes: {} }, 'audit:read'));
    assert.notEqual(key, visibilityKey({ ...account, permissions: [] }, 'audit:read'));
    assert.notEqual(key, visibilityKey({ ...account, user: { id: 'bob' } }, 'audit:read'));
});
