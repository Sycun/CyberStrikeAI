import assert from 'node:assert/strict';
import test from 'node:test';
import { buildPattern, describePattern } from '../src/pages/tool-guard/patterns.js';
import { configWriteScope, validateRule } from '../src/pages/tool-guard/utils.js';

test('literal keywords and domains round-trip without interpreting RE2 metacharacters', () => {
    for (const [mode, value] of [
        ['keyword', 'x.y+[abc]*?{1,3}($)^|\\E'],
        ['keyword', '中文 (text)'],
        ['keyword', 'https://example.org/a?b=1.2'],
        ['domain', 'example.com'],
        ['domain', '管理.示例-1.测试']
    ]) {
        const pattern = buildPattern(mode, value);
        assert.deepEqual(describePattern(pattern), { mode, value });
        if (mode === 'keyword') {
            const literal = new RegExp(pattern.slice(4, -1), 'i');
            assert.equal(literal.exec(value)[0], value);
            assert.equal(literal.test('unrelated'), false);
        }
    }
    for (const input of ['https://a.example', 'a.example:123', '*.example.org', 'example..org', 'example.org/file', '127.0.0.1', '-a.test']) {
        assert.equal(buildPattern('domain', input), '');
    }
});

test('custom and modified patterns are never simplified by guessing', () => {
    for (const value of ['(?i:a.b)', '(?i:^foo$)', '(?i: area )', '(?P<match>demo)', '(?i:foo\\d)', '(?i:foo\nbar)',
        buildPattern('domain', 'example.org').replace('example', 'ex[a]mple')]) {
        assert.deepEqual(describePattern(value), { mode: 'regex', value });
        assert.equal(buildPattern('regex', value), value);
    }
});

test('byte limits include UTF-8 text and the generated RE2 escapes', () => {
    const valid = { name: '示例', pattern: 'example', message: '' };
    const validate = patch => validateRule({ ...valid, ...patch }, 'keyword', key => key);
    assert.equal(validate({ name: '字'.repeat(66) }), '');
    for (const patch of [{ name: '字'.repeat(67) }, { message: '字'.repeat(1366) }, { pattern: buildPattern('keyword', '+'.repeat(2048)) }]) {
        assert.equal(validate(patch), 'toolGuard.fieldTooLong');
    }
});

test('tool guard uses the scope for config:write and requires an actual grant', () => {
    const all = { permissions: ['config:read', 'config:write'], scope: 'all' };
    assert.equal(configWriteScope(all), 'all');
    assert.equal(configWriteScope({ ...all, permissions: ['config:read'] }), 'none');
    for (const scope of ['own', 'assigned']) {
        assert.equal(configWriteScope({ ...all, scope }), scope);
        assert.equal(configWriteScope({ ...all, permission_scopes: { 'config:read': 'all', 'config:write': scope } }), scope);
    }
    assert.equal(configWriteScope({ ...all, scope: '' }), null);
    assert.equal(configWriteScope({ ...all, scope: 'unknown' }), null);
    assert.equal(configWriteScope(null), null);
});
