import test from 'node:test';
import assert from 'node:assert/strict';
import {
    buildCredentialScopeCandidates,
    consumeDelimitedScopeInput,
    joinCredentialScopes,
    parseCredentialScopes,
    shouldSplitPastedScopeText
} from '../src/lib/credential-scope.js';

test('parseCredentialScopes splits ASCII/full-width semicolons, commas, and newlines while preserving URL query commas', () => {
    const raw = [
        'https://account.ninebot.example.test/oauth?scope=openid,profile；https://mall.ninebot.example.test/login',
        'api.ninebot.example.test, 10.20.0.0/16，https://bbs.ninebot.example.test/signin\nhttps://mall.ninebot.example.test/login'
    ].join('; ');

    assert.deepEqual(parseCredentialScopes(raw), [
        'https://account.ninebot.example.test/oauth?scope=openid,profile',
        'https://mall.ninebot.example.test/login',
        'api.ninebot.example.test',
        '10.20.0.0/16',
        'https://bbs.ninebot.example.test/signin'
    ]);
    assert.equal(
        joinCredentialScopes(['https://a.example.test/login；https://b.example.test/login', 'https://a.example.test/login']),
        'https://a.example.test/login; https://b.example.test/login'
    );
});

test('consumeDelimitedScopeInput commits completed entries on trailing delimiter without breaking mid-URL query comma', () => {
    assert.deepEqual(consumeDelimitedScopeInput('https://account.example.test/login；'), {
        committed: ['https://account.example.test/login'],
        clear: true
    });
    assert.deepEqual(consumeDelimitedScopeInput('https://account.example.test/login;'), {
        committed: ['https://account.example.test/login'],
        clear: true
    });
    assert.deepEqual(consumeDelimitedScopeInput('app.example.test,'), {
        committed: ['app.example.test'],
        clear: true
    });
    assert.deepEqual(consumeDelimitedScopeInput('https://sso.example.test/oauth?scope=openid,'), {
        committed: [],
        clear: false
    });
    assert.equal(shouldSplitPastedScopeText('https://a.example.test；https://b.example.test'), true);
    assert.equal(shouldSplitPastedScopeText('https://single.example.test/login'), false);
});

test('buildCredentialScopeCandidates prioritizes auth endpoints, non-excluded declared URLs, sibling scopes, and assets', () => {
    const options = buildCredentialScopeCandidates({
        assets: [
            { id: 'a1', domain: 'account.example.test', port: 443, protocol: 'https' },
            { id: 'a2', domain: 'mall.example.test', port: 8443, protocol: 'https' }
        ],
        graphNodes: [
            {
                id: 'ep1',
                kind: 'endpoint',
                title: 'POST /api/v1/login',
                body: JSON.stringify({ asset_id: 'a1', method: 'POST', path: '/api/v1/login' }),
                asset_ids: ['a1']
            },
            {
                id: 'ep2',
                kind: 'endpoint',
                title: 'GET /healthz',
                body: JSON.stringify({ asset_id: 'a2', method: 'GET', path: '/healthz' }),
                asset_ids: ['a2']
            }
        ],
        declaredTexts: [
            '对 https://portal.example.test/sso/login 做越权对照测试。',
            '排除 https://pay-exclude.example.test/login'
        ],
        scopeTargets: ['*.corp.example.test'],
        existingCredentials: [{ target_scope: 'https://existing.example.test/auth' }]
    });

    const values = options.map(item => item.value);
    assert.equal(values[0], 'https://account.example.test/api/v1/login');
    assert.ok(values.includes('https://portal.example.test/sso/login'));
    assert.ok(values.includes('*.corp.example.test'));
    assert.ok(values.includes('https://existing.example.test/auth'));
    assert.ok(values.includes('https://account.example.test'));
    assert.ok(values.includes('https://mall.example.test:8443'));
    assert.ok(!values.some(v => v.includes('pay-exclude.example.test')));
});
