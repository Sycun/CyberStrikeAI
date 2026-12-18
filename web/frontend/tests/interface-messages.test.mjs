import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { audit, scanSource } from './locale-audit.mjs';
import { activateLocale, createTranslator, currentLanguage, translate } from '../src/lib/messages.js';
import { formatDate, formatDateTime, formatNumber, formatTime } from '../src/lib/format.js';
import { parseYaml, YamlError } from '../src/pages/settings/lib/yaml.js';

const languages = ['zh-CN', 'en-US', 'ru-RU', 'ar-SA'];
const catalogs = languages.map(lang =>
    JSON.parse(readFileSync(new URL(`../../static/i18n/${lang}.json`, import.meta.url), 'utf8'))
);
const source = path => readFileSync(new URL('../src/' + path, import.meta.url), 'utf8');
const lookup = (catalog, key) => key.split('.').reduce((obj, name) => obj?.[name], catalog);
const variables = text => [...new Set([...text.matchAll(/\{\{\s*(\w+)\s*\}\}/g)].map(match => match[1]))].sort();

function* messages(object, prefix = '') {
    for (const [name, item] of Object.entries(object)) {
        if (typeof item === 'string') yield [prefix + name, item];
        else if (item && typeof item === 'object') yield* messages(item, prefix + name + '.');
    }
}

function assertTranslated(keys) {
    const missing = [];
    for (const key of keys) {
        catalogs.forEach((catalog, index) => {
            const value = lookup(catalog, key);
            if (typeof value !== 'string' || !value.trim()) missing.push(languages[index] + ' ' + key);
        });
    }
    assert.deepEqual(missing, []);
}

test('translation resolves only own string leaves and interpolates without interpreting user text', () => {
    const current = Object.assign(Object.create({ inherited: 'wrong' }), {
        x: { item: '{{ name }} ({{count}}) {{name}} {{missing}}', other: {}, off: '{{flag}}' }
    });
    const t = createTranslator(current, { x: { other: 'EN' } }, { x: { other: 'ZH', local: '备用' } });
    assert.equal(t('x.item', { name: '$&{{count}}', count: 0 }), '$&{{count}} (0) $&{{count}} {{missing}}');
    assert.equal(t('x.off', { flag: false }), 'false');
    assert.equal(t('x.other'), 'EN');
    assert.equal(t('x.local'), '备用');
    assert.equal(t('inherited', { n: 3 }, 'Number {{n}}'), 'Number 3');
    assert.equal(t('unknown'), 'unknown');
    assert.equal(t('missing', Object.create({ value: 'wrong' }), '{{value}}'), '{{value}}');
});

test('dialogs, dates and numbers reflect the active locale without changing source data', () => {
    const date = new Date('2026-01-31T05:06:07Z');
    const time = date.getTime();
    catalogs.forEach((catalog, index) => {
        const lang = languages[index];
        activateLocale({ lang, t: createTranslator(catalog) });
        assert.equal(currentLanguage(), lang);
        assert.equal(translate('common.cancel'), catalog.common.cancel);
        assert.equal(formatNumber(123456.78), (123456.78).toLocaleString(lang));
        assert.equal(formatDateTime(date), date.toLocaleString(lang, { hour12: false }));
        assert.equal(formatTime(date), date.toLocaleTimeString(lang, { hour12: false }));
        assert.equal(formatDate(date), date.toLocaleDateString(lang));
        assert.equal(date.getTime(), time);
    });
    activateLocale({ lang: languages[0], t: createTranslator(catalogs[0]) });
});

test('all shared translations use the same variable names across languages', () => {
    for (const [key, text] of messages(catalogs[0])) {
        for (let i = 1; i < catalogs.length; i++) {
            const value = lookup(catalogs[i], key);
            if (typeof value === 'string') assert.deepEqual(variables(value), variables(text), languages[i] + ' ' + key);
        }
    }
});

test('all language catalogs expose the same keys and string leaves', () => {
    const keySets = catalogs.map(catalog => [...messages(catalog)].map(([key]) => key).sort());
    for (let i = 1; i < keySets.length; i++) {
        assert.deepEqual(keySets[i], keySets[0], languages[i] + ' key set differs');
    }
});

test('non-Chinese language packs only use Chinese characters for the language name', () => {
    for (const catalog of catalogs.slice(1)) {
        for (const [key, text] of messages(catalog)) {
            if (key !== 'lang.zhCN') assert.doesNotMatch(text, /\p{Script=Han}/u, key);
        }
    }
});

test('each registered page, navigation group and assessment tab has a translated title', () => {
    const nav = source('lib/nav.js');
    const ids = [...source('pages/registry.js').matchAll(/^\s*['"]?([\w-]+)['"]?:\s*lazy\(/gm)].map(m => m[1]);
    const items = new Map([...nav.matchAll(/id:\s*'([^']+)',\s*i18n:\s*'([^']+)'/g)].map(m => [m[1], m[2]]));
    assert.ok(ids.length);
    for (const id of ids) assert.ok(items.has(id), id);
    const tabs = [...source('pages/deep-assessments/Workbench.jsx').matchAll(/i18n:\s*'([^']+)'/g)].map(m => m[1]);
    assert.ok(tabs.length);
    assertTranslated([...items.values(), ...tabs]);
});

const inventory = audit();

test('literal keys used by UI are available without fallback', () => {
    const keys = new Set(inventory.references.filter(({ key }) => key).map(({ key }) => key));
    assert.ok(keys.has('retrievalLogs.query'));
    assert.ok(keys.has('settings.yaml.tab'));
    assertTranslated(keys);
});

test('JSX text and attributes have no hard-coded Chinese', () => {
    const embedded = inventory.chinese.filter(({ kind }) => kind === 'jsx');
    assert.deepEqual(embedded, []);
});

test('locale audit separates UI strings, expressions, fallbacks and dynamic keys, ignoring comments', () => {
    const sample = scanSource(`
        // 注释 t('fake')
        const label = isReady ? '就绪' : t(name);
        const form = <div title={'提示'}>标题<input placeholder="姓名" />{t('a.b', {}, '回退')}</div>;
    `, 'example.jsx');
    assert.deepEqual(sample.references.map(item => item.key), [null, 'a.b']);
    assert.deepEqual(sample.chinese.map(item => [item.kind, item.text]), [
        ['candidate', '就绪'], ['jsx', '提示'], ['jsx', '标题'], ['jsx', '姓名'], ['fallback', '回退']
    ]);
});

test('dynamic key families resolve in every catalog', () => {
    const domains = /^(dashboard|webSearch|settingsStorage|settingsProbe|settingsBasic|settingsDisplay|updateUi|rbac|projects\.(graphNodeTypes|graphConfidence)|graph\.(relations|verdicts)|tasks\.activity\.mode|deepAssessments\.(states|graphKinds|graphStates|workbench\.events|acceptanceStatus|confidence|exploration|graphRelations|coverage|surface\.kinds))\./;
    const keys = new Set(catalogs.flatMap(catalog => [...messages(catalog)].map(([key]) => key)).filter(key => domains.test(key)));
    assert.ok(keys.has('settingsStorage.catHint.chat_uploads'));
    assert.ok(keys.has('settingsProbe.profiles.default'));
    assert.ok(keys.has('deepAssessments.acceptanceStatus.has_evidence'));
    assert.ok(keys.has('deepAssessments.confidence.observed'));
    assert.ok(keys.has('deepAssessments.exploration.assets'));
    assertTranslated(keys);
});

test('an existing YAML diagnostic can be re-rendered without re-parsing or changing the line number', () => {
    assert.throws(() => parseYaml('example: 1\n\tinvalid: 2'), error => {
        assert.ok(error instanceof YamlError);
        assert.equal(error.line, 2);
        for (const catalog of catalogs) {
            const text = error.localized(createTranslator(catalog));
            assert.ok(text.includes(catalog.settings.yaml.tab));
            assert.match(text, /2/);
            assert.doesNotMatch(text, /\{\{/);
        }
        return true;
    });
});

test('stored messages match the exact default, associated ID and locale', () => {
    const [zh, en] = catalogs;
    const t = createTranslator({}, en, zh);
    const event = 'deepAssessments.eventMessages';
    const raw = zh.deepAssessments.eventMessages['reopened:resume'];
    assert.equal(t.stored(event, raw, 'reopened'), en.deepAssessments.eventMessages['reopened:resume']);
    assert.equal(t.stored(event, raw, 'guidance'), raw);
    assert.equal(t.stored(event, raw + '!', 'reopened'), raw + '!');
    assert.equal(t.stored('settingsAudit.messages', '创建对话'), en.settingsAudit.messages.createConversation);
    assert.equal(t.stored('settingsAudit.messages', '创建对话 (custom)'), '创建对话 (custom)');
    assert.equal(t.stored('toolGuard.defaultNames', '政府网站保护', 'education-domains'), '政府网站保护');
    assert.equal(t.stored('toolGuard.defaultNames', '自定义规则', 'government-domains'), '自定义规则');
    for (const catalog of catalogs) {
        for (const template of Object.values(catalog.toolGuard.defaultMessages)) {
            assert.equal(template.match(/\{match\}/g)?.length, 1);
        }
    }
});
