export function sidecarConfig(target) {
  const windows = target.includes('windows');
  const arch = target.startsWith('aarch64') ? 'arm64' : 'amd64';
  const goos = windows ? 'windows' : target.includes('apple') ? 'darwin' : 'linux';
  // Linux ARM64 needs a static sidecar for AppImage relocation. Windows ARM64
  // uses the pure-Go rdesktop stub because the runner only provides an x64 C compiler.
  const cgoEnabled = (goos === 'linux' && arch === 'arm64') || (windows && arch === 'arm64') ? '0' : '1';
  return { windows, arch, goos, cgoEnabled };
}
