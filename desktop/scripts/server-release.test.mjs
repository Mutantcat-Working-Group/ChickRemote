import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const workflow = readFileSync(new URL('../../.github/workflows/desktop.yml', import.meta.url), 'utf8');
const platforms = ['windows-x64', 'windows-arm64', 'macos-x64', 'macos-arm64', 'linux-x64', 'linux-aarch64'];

test('release workflow builds a server artifact in every platform job', () => {
  assert.match(workflow, /name: Build relay server/);
  assert.match(workflow, /node scripts\/server-artifact\.mjs/);
});

test('release workflow requires every server binary and checksum', () => {
  for (const platform of platforms) {
    assert.ok(workflow.includes(`_${platform}`), `missing ${platform}`);
  }
  assert.match(workflow, /chickreomte-svr_\$\{version\}_\$\{platform\}/);
});

test('release workflow uploads server artifacts and unified checksum manifests', () => {
  assert.match(workflow, /release\/chickreomte-svr-\*/);
  assert.match(workflow, /release\/SHA256SUMS\.txt/);
  assert.match(workflow, /release\/MD5SUMS\.txt/);
  assert.match(workflow, /release\/SHA1SUMS\.txt/);
});
