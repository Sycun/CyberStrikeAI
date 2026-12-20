import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { runInNewContext } from 'node:vm';

const html = readFileSync(new URL('../index.html', import.meta.url), 'utf8');
const bootstrap = html.match(/<script>([\s\S]*?)<\/script>/)[1];

function firstPaint(language, getItem, dark = false) {
    const root = { style: {}, setAttribute(key, value) { this[key] = value; } };
    runInNewContext(bootstrap, {
        document: { documentElement: root },
        localStorage: { getItem },
        navigator: { language },
        window: { matchMedia: () => ({ matches: dark }) },
    });
    return root;
}

test('blocked storage preserves browser language, text direction and system theme', () => {
    for (const [nav, lang] of [
        ['ar-EG', 'ar-SA'], ['ru', 'ru-RU'], ['en-GB', 'en-US'],
        ['zh-TW', 'zh-CN'], ['fr-FR', 'zh-CN'],
    ]) {
        const root = firstPaint(nav, () => { throw new Error('blocked'); }, true);
        assert.equal(root.lang, lang, nav);
        assert.equal(root.dir, lang === 'ar-SA' ? 'rtl' : 'ltr', nav);
        assert.equal(root['data-theme'], 'dark');
        assert.equal(root['data-theme-preference'], 'system');
    }
});

test('saved language and theme survive independent storage errors', () => {
    const saved = firstPaint('en-GB', key => {
        if (key === 'csai_lang') return 'ar-SA';
        throw new Error('theme unavailable');
    });
    assert.equal(saved.lang, 'ar-SA');
    assert.equal(saved.dir, 'rtl');

    const fallback = firstPaint('ru-RU', key => {
        if (key === 'cyberstrike-theme') return 'light';
        throw new Error('language unavailable');
    }, true);
    assert.equal(fallback.lang, 'ru-RU');
    assert.equal(fallback.dir, 'ltr');
    assert.equal(fallback['data-theme'], 'light');
});

test('only supported language preferences override the browser language', () => {
    for (const lang of ['en-US', 'zh-CN', 'ru-RU', 'ar-SA', 'unknown', null]) {
        const root = firstPaint('ar-EG', key => key === 'csai_lang' ? lang : 'dark');
        const expected = !lang || lang === 'unknown' ? 'ar-SA' : lang;
        assert.equal(root.lang, expected);
        assert.equal(root.dir, expected === 'ar-SA' ? 'rtl' : 'ltr');
        assert.equal(root.style.colorScheme, 'dark');
    }
});
