import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

for (const name of ['shell', 'vnc', 'code']) {
  test(`${name} creates sessions with POST`, () => {
    const path = fileURLToPath(new URL(`../${name}/index.js`, import.meta.url));
    const source = readFileSync(path, 'utf8');
    assert.match(source, /\$\.post\(withToken\('\/new(?:\?|')/, `${name} must POST to /new with the dashboard token`);
    assert.doesNotMatch(source, /\$\.get\(withToken\('\/new/, `${name} must not GET /new`);
  });
}

for (const name of ['shell', 'vnc']) {
  test(`${name} authenticates its websocket with the dashboard token`, () => {
    const path = fileURLToPath(new URL(`../${name}/index.js`, import.meta.url));
    const source = readFileSync(path, 'utf8');
    assert.match(source, /new WebSocket\(withToken\(/, `${name} websocket must carry the dashboard token`);
  });
}

test('dashboard API calls carry the token in embedded sessions', () => {
  for (const name of ['index', 'terminal']) {
    const path = fileURLToPath(new URL(`../dashboard/js/${name}.js`, import.meta.url));
    const source = readFileSync(path, 'utf8');
    assert.match(source, /\$\.get\(withToken\('\/api\//, `${name} API calls must carry the dashboard token`);
  }
});

test('code workspace iframe is bound to the returned session id', () => {
  const path = fileURLToPath(new URL('../code/index.js', import.meta.url));
  const source = readFileSync(path, 'utf8');
  assert.match(source, /ret\.name/, 'code session response must provide the workspace name');
  assert.match(source, /ret\.id/, 'code session response must provide the workspace id');
  assert.match(source, /chickreomte_connection_id=/, 'code iframe must carry its session id');
});

test('shell resize carries the dashboard token', () => {
  const path = fileURLToPath(new URL('../shell/index.js', import.meta.url));
  const source = readFileSync(path, 'utf8');
  assert.match(source, /\$\.post\(withToken\('\/resize'\)/, 'shell resize must carry the dashboard token');
});

test('VNC automatic paste does not forward Ctrl+V twice', () => {
  const path = fileURLToPath(new URL('../vnc/index.js', import.meta.url));
  const source = readFileSync(path, 'utf8');
  assert.match(source, /e\.which === 86 && \(e\.ctrlKey \|\| e\.metaKey\)/, 'VNC must defer Ctrl/Cmd+V to the clipboard paste flow');
});
