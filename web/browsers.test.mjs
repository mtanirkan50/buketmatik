import assert from 'node:assert/strict';
import { readdir, readFile } from 'node:fs/promises';
import test from 'node:test';

// The web interface has no build step that would translate it for older
// browsers, and many of them are old: tablets that get no updates any more,
// TVs. It has to run in Chrome 66 and Safari 12, so what came later stays out
// or gets a fallback that is listed here.

const STATIC = new URL('./static/', import.meta.url);
const files = async (ending) => {
  const names = (await readdir(STATIC)).filter((f) => f.endsWith(ending));
  return Promise.all(names.map(async (name) => [name, await readFile(new URL(name, STATIC), 'utf8')]));
};

const TOO_NEW = {
  'optional chaining': /\?\.(?=[\w$([])/,
  'nullish coalescing': /\?\?/,
  'logical assignment': /(\|\||&&)=/,
  'Array.flat': /\.flat(Map)?\(/,
  'String.replaceAll': /\.replaceAll\(/,
  'String.matchAll': /\.matchAll\(/,
  'Array.at': /\.at\(/,
  'Object.fromEntries': /Object\.fromEntries/,
  'Object.hasOwn': /Object\.hasOwn/,
  'Promise.allSettled': /Promise\.(allSettled|any)/,
  structuredClone: /structuredClone/,
  AbortSignal: /AbortSignal\.timeout/,
  'numeric separators': /\b\d+_\d+/,
  'private fields': /this\.#/,
  'crypto.randomUUID': /randomUUID/,
};

test('scripts use only what older browsers know', async () => {
  const scripts = await files('.js');
  assert.ok(scripts.length >= 6, 'the scripts are found');
  for (const [name, source] of scripts) {
    source.split('\n').forEach((line, i) => {
      const code = line.replace(/^\s*\/\/.*$/, '');
      for (const [feature, pattern] of Object.entries(TOO_NEW)) {
        assert.ok(!pattern.test(code), `${name}:${i + 1} uses ${feature}: ${line.trim()}`);
      }
    });
  }
  const app = scripts.find(([name]) => name === 'app.js')[1];
  assert.match(app, /if \(!Element\.prototype\.replaceChildren\)/, 'replaceChildren (Chrome 86, Safari 14) needs its fallback');
  assert.match(app, /if \(window\.ResizeObserver\)/, 'ResizeObserver (Safari 13.1) needs its fallback');
});

test('the page says so when a browser is too old', async () => {
  const page = await readFile(new URL('index.html', STATIC), 'utf8');
  assert.match(page, /<script nomodule>notStarted\(\);<\/script>/);
  assert.match(page, /addEventListener\('error', notStarted, true\)/);
  for (const text of ['too old', 'çok eski', 'zu alt']) assert.ok(page.includes(text), `missing: ${text}`);
  // These scripts have to run in the browsers they are about.
  for (const [, code] of page.matchAll(/<script(?: nomodule)?>([^]*?)<\/script>/g)) {
    assert.doesNotMatch(code, /=>|`|\b(let|const)\s|\bclass\s+\w/, 'inline scripts stay ES5');
  }
  assert.match(await readFile(new URL('app.js', STATIC), 'utf8'), /^window\.started = true;/m);
});

test('styles have fallbacks', async () => {
  for (const [name, css] of await files('.css')) {
    const lines = css.split('\n');
    lines.forEach((line, i) => {
      const at = `${name}:${i + 1}`;
      const supports = /@supports/.test(line);
      assert.ok(!/color-mix\(/.test(line), `${at}: color-mix() drops the whole colour in older browsers; use a variable per theme`);
      assert.ok(supports || !/\binset:/.test(line), `${at}: write top, right, bottom, left`);
      // With var() in it, a rule the browser cannot read still replaces the
      // one before it: these functions need @supports.
      assert.ok(supports || !/(?<!min)(?:max|clamp|env)\(|(?<!-)\bmin\(/.test(line), `${at}: max(), min(), clamp() and env() need @supports`);
      if (/\d[ds]vh/.test(line)) {
        assert.ok(/\dvh/.test(line.replace(/\d[ds]vh/g, '')) || /\dvh/.test(lines[i - 1]), `${at}: dvh needs a vh fallback before it`);
      }
    });
    assert.match(css, /@supports not \(inset: 0\)/, `${name}: flex boxes need margins where gap is unknown`);
  }
});
