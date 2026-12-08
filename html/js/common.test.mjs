import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import vm from 'node:vm';

const source = readFileSync(fileURLToPath(new URL('./common.js', import.meta.url)), 'utf8');

function load(search) {
  const context = vm.createContext({ URL, URLSearchParams, location: { href: `http://127.0.0.1:8080/${search}` } });
  vm.runInContext(source, context);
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
