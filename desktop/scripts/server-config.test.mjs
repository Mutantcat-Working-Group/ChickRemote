import test from 'node:test';
import assert from 'node:assert/strict';
import { serverArtifactName, serverConfig } from './server-config.mjs';

const cases = [
  ['windows-x64', 'windows', 'amd64', '.exe'],
  ['windows-arm64', 'windows', 'arm64', '.exe'],
  ['macos-x64', 'darwin', 'amd64', ''],
  ['macos-arm64', 'darwin', 'arm64', ''],
  ['linux-x64', 'linux', 'amd64', ''],
  ['linux-aarch64', 'linux', 'arm64', ''],
];

for (const [platform, goos, goarch, extension] of cases) {
  test(`maps ${platform} to ${goos}/${goarch}`, () => {
    assert.deepEqual(serverConfig(platform), { goos, goarch, extension });
  });

  test(`names the ${platform} server artifact`, () => {
    assert.equal(
      serverArtifactName('1.2.3', platform),
      `chickreomte-svr_1.2.3_${platform}${extension}`,
    );
  });
}

test('rejects unsupported server platforms', () => {
  assert.throws(() => serverConfig('linux-riscv64'), /Unsupported server platform/);
});
