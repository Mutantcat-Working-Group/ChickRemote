import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { serverArtifactName, serverConfig } from './server-config.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const platform = process.env.ARTIFACT_PLATFORM;
if (!platform) throw new Error('ARTIFACT_PLATFORM is required');
const { goos, goarch } = serverConfig(platform);
const pkg = JSON.parse(readFileSync(join(root, 'desktop/package.json'), 'utf8'));
const outputDir = join(root, 'desktop/artifacts');
const artifact = join(outputDir, serverArtifactName(pkg.version, platform));
const hash = execFileSync('git', ['rev-parse', '--short', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
const reversion = execFileSync('git', ['rev-list', '--count', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
const buildTime = process.env.SOURCE_DATE_EPOCH
  ? new Date(Number(process.env.SOURCE_DATE_EPOCH) * 1000).toISOString()
  : new Date().toISOString();
const ldflags = [
  '-s', '-w',
  '-X', `main.version=${pkg.version}`,
  '-X', `main.gitHash=${hash}`,
  '-X', `main.gitReversion=${reversion}`,
  '-X', `main.buildTime=${buildTime}`,
].join(' ');

mkdirSync(outputDir, { recursive: true });
execFileSync('go', [
  'build', '-trimpath', '-buildvcs=false', '-ldflags', ldflags,
  '-o', artifact, './code/server',
], {
  cwd: root,
  stdio: 'inherit',
  env: { ...process.env, CGO_ENABLED: '0', GOOS: goos, GOARCH: goarch },
});

const digest = createHash('sha256').update(readFileSync(artifact)).digest('hex');
writeFileSync(`${artifact}.sha256`, `${digest}  ${artifact.split('/').pop()}\n`);
console.log(`Server ready: ${artifact}`);
