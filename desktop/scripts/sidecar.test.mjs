import test from 'node:test';
import assert from 'node:assert/strict';
import { sidecarConfig } from './sidecar-config.mjs';

test('Windows ARM64 sidecar builds without cgo', () => {
  assert.equal(sidecarConfig('aarch64-pc-windows-msvc').cgoEnabled, '0');
});
