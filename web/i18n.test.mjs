import assert from 'node:assert/strict';
import { readdir, readFile } from 'node:fs/promises';
import { join } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

// The tablet UI is written in English; i18n/<lang>.json holds the other
// languages keyed by the English text. These checks keep code and catalogs
// in step without a build step.

const STATIC = new URL('./static/', import.meta.url);
const SOURCES = ['app.js', 'guide.js', 'library.js', 'lists.js', 'programme.js', 'receiver.js', 'system.js'];
const LANGUAGES = ['tr', 'de'];

const LITERAL = String.raw`'(?:\\.|[^'\\\n])*'|"(?:\\.|[^"\\\n])*"|\x60(?:\\.|[^\x60\\])*\x60`;
// A call of t/tx/tn itself: not obj.t(…) or foot(…), but ...t(…) is fine.
const NOT_MEMBER = String.raw`(?<![\w$]|[^.]\.)`;
// t('…') and tx('…'): the first argument is the key.
const T_CALL = new RegExp(String.raw`${NOT_MEMBER}(tx?)\(\s*(${LITERAL})`, 'g');
// tn(n, 'one', 'other'): keyed by the English "other" form.
const TN_CALL = new RegExp(String.raw`${NOT_MEMBER}tn\([^'"\x60()]*(?:\([^()]*\)[^'"\x60()]*)*,\s*(${LITERAL})\s*,\s*(${LITERAL})`, 'g');
// Every call site, to catch keys that are not literals (they cannot be checked).
const ANY_CALL = new RegExp(String.raw`${NOT_MEMBER}(?<!function )(tx?|tn)\(`, 'g');

const CYRILLIC = /[\u0400-\u04FF]/;

function unquote(literal, where) {
  assert.ok(!literal.startsWith('`') || !literal.includes('${'), `${where}: a translation key must not interpolate: ${literal}`);
  // The literal comes from our own source file.
  return new Function(`return ${literal}`)();
}

const placeholders = (text) => [...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();

async function usedKeys() {
  const plain = new Map(); // key -> first location
  const counted = new Map(); // other form -> { one, where }
  for (const file of SOURCES) {
    // Whole-line comments may mention t() without being calls.
    const source = (await readFile(new URL(file, STATIC), 'utf8')).replace(/^[ \t]*\/\/.*$/gm, '');
    const line = (index) => `${file}:${source.slice(0, index).split('\n').length}`;
    const checked = new Set();
    for (const m of source.matchAll(T_CALL)) {
      checked.add(m.index);
      const key = unquote(m[2], line(m.index));
      if (!plain.has(key)) plain.set(key, line(m.index));
    }
    for (const m of source.matchAll(TN_CALL)) {
      checked.add(m.index);
      const where = line(m.index);
      const one = unquote(m[1], where);
      const other = unquote(m[2], where);
      if (!counted.has(other)) counted.set(other, { one, where });
    }
    const unchecked = [...source.matchAll(ANY_CALL)].filter((m) => !checked.has(m.index)).map((m) => line(m.index));
    assert.deepEqual(unchecked, [], `${file}: t()/tx()/tn() calls need literal keys`);
  }
  return { plain, counted };
}

async function catalog(lang) {
  const text = await readFile(new URL(`i18n/${lang}.json`, STATIC), 'utf8');
  return JSON.parse(text);
}

test('every script is checked', async () => {
  const scripts = (await readdir(fileURLToPath(STATIC))).filter((f) => f.endsWith('.js')).sort();
  assert.deepEqual(scripts, SOURCES);
});

test('source strings are found', async () => {
  const { plain, counted } = await usedKeys();
  assert.ok(plain.size > 200, `only ${plain.size} t() keys found: is the scanner broken?`);
  assert.ok(counted.size >= 5, `only ${counted.size} tn() keys found: is the scanner broken?`);
  for (const key of counted.keys()) assert.ok(!plain.has(key), `"${key}" is used by both t() and tn()`);
});

test('counted English phrases have matching forms', async () => {
  const { counted } = await usedKeys();
  for (const [other, { one, where }] of counted) {
    assert.deepEqual(placeholders(one), placeholders(other), `${where}: "${one}" / "${other}" placeholders differ`);
  }
});

for (const lang of LANGUAGES) {
  test(`${lang}.json covers every UI string with the same placeholders`, async () => {
    const { plain, counted } = await usedKeys();
    const cat = await catalog(lang);
    for (const [key, where] of plain) {
      assert.ok(Object.hasOwn(cat, key), `${lang}.json is missing "${key}" (${where})`);
      const value = cat[key];
      assert.equal(typeof value, 'string', `${lang}.json "${key}" must be a string (${where})`);
      assert.ok(value.trim(), `${lang}.json "${key}" is empty`);
      assert.deepEqual(placeholders(value), placeholders(key), `${lang}.json "${key}" placeholders differ`);
    }
    for (const [key, { where }] of counted) {
      assert.ok(Object.hasOwn(cat, key), `${lang}.json is missing counted "${key}" (${where})`);
      const value = cat[key];
      const forms = typeof value === 'string' ? [value] : value && typeof value === 'object' ? [value.one, value.other] : [];
      assert.ok(forms.length && forms.every((f) => f === undefined || typeof f === 'string'), `${lang}.json "${key}" must be a string or {one, other}`);
      assert.ok(typeof value === 'string' || typeof value.other === 'string', `${lang}.json "${key}" needs an "other" form`);
      assert.deepEqual(Object.keys(typeof value === 'string' ? {} : value).filter((k) => k !== 'one' && k !== 'other'), [], `${lang}.json "${key}" has unknown forms`);
      for (const form of forms.filter((f) => f !== undefined)) {
        assert.ok(form.trim(), `${lang}.json "${key}" has an empty form`);
        assert.deepEqual(placeholders(form), placeholders(key), `${lang}.json "${key}" form "${form}" placeholders differ`);
      }
    }
  });

  test(`${lang}.json has no stale keys`, async () => {
    const { plain, counted } = await usedKeys();
    const stale = Object.keys(await catalog(lang)).filter((key) => !plain.has(key) && !counted.has(key));
    assert.deepEqual(stale, [], `${lang}.json keys no longer used in the scripts`);
  });
}

test('no Cyrillic text is left in the web UI', async () => {
  const dir = fileURLToPath(STATIC);
  const files = (await readdir(dir, { recursive: true })).filter((f) => /\.(js|html|css|json|webmanifest|svg)$/.test(f));
  assert.ok(files.includes('app.js') && files.some((f) => f.endsWith('tr.json')) && files.some((f) => f.endsWith('de.json')));
  for (const file of files) {
    const lines = (await readFile(join(dir, file), 'utf8')).split('\n');
    const hits = lines.flatMap((text, i) => (CYRILLIC.test(text) ? [`${file}:${i + 1}: ${text.trim().slice(0, 80)}`] : []));
    assert.deepEqual(hits, [], `Cyrillic text in ${file}`);
  }
});
