export function serverConfig(platform) {
  const match = /^(windows|macos|linux)-(x64|arm64|aarch64)$/.exec(platform);
  if (!match) throw new Error(`Unsupported server platform: ${platform}`);
  const [, os, arch] = match;
  return {
    goos: os === 'macos' ? 'darwin' : os,
    goarch: arch === 'x64' ? 'amd64' : 'arm64',
    extension: os === 'windows' ? '.exe' : '',
  };
}

export function serverArtifactName(version, platform) {
  const { extension } = serverConfig(platform);
  return `chickreomte-svr_${version}_${platform}${extension}`;
}
