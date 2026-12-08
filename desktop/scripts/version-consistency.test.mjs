import test from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const read = path => readFileSync(join(root, path), 'utf8');
const cargoLockVersion = text => /name = "chickreomte"\r?\nversion = "([^"]+)"/.exec(text)?.[1];

test('build and release metadata use the package version as their source', () => {
  const pkg = JSON.parse(read('desktop/package.json'));
  const lock = JSON.parse(read('desktop/package-lock.json'));
  const tauri = JSON.parse(read('desktop/src-tauri/tauri.conf.json'));
  const cargo = /^version = "([^"]+)"/m.exec(read('desktop/src-tauri/Cargo.toml'))?.[1];
  const cargoLock = cargoLockVersion(read('desktop/src-tauri/Cargo.lock'));
  const client = /version\s+string = "([^"]+)"/.exec(read('code/client/main.go'))?.[1];
  const server = /version\s+string = "([^"]+)"/.exec(read('code/server/main.go'))?.[1];
  const build = read('build');

  assert.match(build, /desktop\/package\.json/, 'build must resolve its default version from desktop/package.json');
  assert.equal(execFileSync('sh', ['build', '--version'], { cwd: root, encoding: 'utf8' }).trim(), pkg.version);
  assert.equal(execFileSync('sh', ['build', '--version'], {
    cwd: root,
    encoding: 'utf8',
    env: { ...process.env, BUILD_VERSION: '9.8.7' },
  }).trim(), '9.8.7');
  assert.equal(lock.version, pkg.version);
  assert.equal(lock.packages[''].version, pkg.version);
  assert.equal(tauri.version, pkg.version);
  assert.equal(cargo, pkg.version);
  assert.equal(cargoLock, pkg.version);
  assert.equal(client, pkg.version);
  assert.equal(server, pkg.version);
});

test('Cargo.lock version parsing accepts Windows CRLF checkout', () => {
  const text = '[[package]]\r\nname = "chickreomte"\r\nversion = "1.0.20261208"\r\n';
  assert.equal(cargoLockVersion(text), '1.0.20261208');
});
