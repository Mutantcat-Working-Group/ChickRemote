import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import vm from 'node:vm';

const source = readFileSync(fileURLToPath(new URL('./common.js', import.meta.url)), 'utf8');

function load(search) {
  const listeners = {};
  const context = vm.createContext({
    URL,
    URLSearchParams,
    location: { href: `http://127.0.0.1:8080/${search}`, origin: 'http://127.0.0.1:8080' },
    document: { addEventListener(type, handler) { listeners[type] = handler; } },
  });
  vm.runInContext(source, context);
  context.listeners = listeners;
  return context;
}

test('withToken preserves existing query parameters', () => {
  const context = load('?token=abc&name=shell');
  assert.equal(
    context.withToken('/terminal.html?name=shell'),
    'http://127.0.0.1:8080/terminal.html?name=shell&token=abc',
  );
});

test('withToken leaves URLs unchanged without a token', () => {
  const context = load('');
  assert.equal(context.withToken('/terminal.html?name=shell'), '/terminal.html?name=shell');
});

test('embedded navigation keeps the dashboard token on same-origin links', () => {
  const context = load('?token=abc');
  const anchor = { href: 'http://127.0.0.1:8080/terminal.html?name=desktop', target: '' };
  context.listeners.click({ target: { closest: () => anchor } });
  assert.equal(anchor.href, 'http://127.0.0.1:8080/terminal.html?name=desktop&token=abc');
});

test('embedded navigation does not leak the token to external links', () => {
  const context = load('?token=abc');
  const anchor = { href: 'https://example.com/', target: '' };
  context.listeners.click({ target: { closest: () => anchor } });
  assert.equal(anchor.href, 'https://example.com/');
});

test('embedded form submission keeps the dashboard token', () => {
  const context = load('?token=abc');
  const form = { action: 'http://127.0.0.1:8080/clipboard', method: 'post' };
  context.listeners.submit({ target: form });
  assert.equal(form.action, 'http://127.0.0.1:8080/clipboard?token=abc');
});

test('dashboard, VNC, code and shell assets embed the shared common script', () => {
  for (const path of ['../dashboard/js/common.js', '../vnc/common.js', '../code/common.js', '../shell/common.js']) {
    const copy = readFileSync(fileURLToPath(new URL(path, import.meta.url)), 'utf8');
    assert.equal(copy, source, `${path} must match html/js/common.js`);
  }
});
