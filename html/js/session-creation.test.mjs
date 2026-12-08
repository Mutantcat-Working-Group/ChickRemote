import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

for (const name of ['shell', 'vnc', 'code']) {
  test(`${name} creates sessions with POST`, () => {
    const path = fileURLToPath(new URL(`../${name}/index.js`, import.meta.url));
    const source = readFileSync(path, 'utf8');
    assert.match(source, /\$\.post\('\/new(?:\?|')/, `${name} must POST to /new`);
    assert.doesNotMatch(source, /\$\.get\('\/new/, `${name} must not GET /new`);
  });
}

test('code workspace iframe is bound to the returned session id', () => {
  const path = fileURLToPath(new URL('../code/index.js', import.meta.url));
  const source = readFileSync(path, 'utf8');
  assert.match(source, /ret\.name/, 'code session response must provide the workspace name');
  assert.match(source, /ret\.id/, 'code session response must provide the workspace id');
  assert.match(source, /chickreomte_connection_id=/, 'code iframe must carry its session id');
});
