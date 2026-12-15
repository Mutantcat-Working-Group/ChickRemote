import { readdirSync, mkdirSync, copyFileSync, writeFileSync, readFileSync, mkdtempSync, rmdirSync, lstatSync } from 'node:fs';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { setTimeout as delay } from 'node:timers/promises';
import { createHash } from 'node:crypto';
const version = JSON.parse(readFileSync('package.json')).version;
const platform = process.env.ARTIFACT_PLATFORM;
if (!platform) throw new Error('ARTIFACT_PLATFORM is required');
const extension = platform.startsWith('windows') ? '.exe' : platform.startsWith('macos') ? '.dmg' : '.AppImage';
const folder = extension === '.exe' ? 'nsis' : extension === '.dmg' ? 'dmg' : 'appimage';
const target = process.env.TAURI_TARGET;
const source = target
  ? `src-tauri/target/${target}/release/bundle/${folder}`
  : `src-tauri/target/release/bundle/${folder}`;
// An arm64 installer can be built on an Intel macOS runner, but it cannot be
// executed there. Signature and image checks still run; only the runtime smoke
// test is skipped for a cross target.
const cross = Boolean(target) && process.platform === 'darwin' && (
  (target.startsWith('aarch64') && process.arch !== 'arm64') ||
  (target.startsWith('x86_64') && process.arch !== 'x64')
);
const files = readdirSync(source).filter(name => name.endsWith(extension));
if (files.length !== 1) throw new Error(`Expected one installer, got ${files.length}`);
mkdirSync('artifacts', { recursive: true });
const name = `ChickReomte_${version}_${platform}${extension}`;
const output = join('artifacts', name);
copyFileSync(join(source, files[0]), output);
const archive = `ChickReomte_${version}_${platform}.tar.gz`;
execFileSync('tar', ['-czf', join('artifacts', archive), '-C', 'artifacts', name]);
if (extension === '.dmg') {
  const mount = mkdtempSync(join(tmpdir(), 'chickreomte-dmg-'));
  execFileSync('hdiutil', ['attach', output, '-mountpoint', mount, '-nobrowse', '-readonly'], { input: 'Y\n', stdio: ['pipe', 'inherit', 'inherit'] });
  try {
    execFileSync('codesign', ['--verify', '--deep', '--strict', join(mount, 'ChickReomte.app')], { stdio: 'inherit' });
    if (!lstatSync(join(mount, 'Applications')).isSymbolicLink()) {
      throw new Error('DMG is missing the /Applications shortcut');
    }
    const bin = join(mount, 'ChickReomte.app/Contents/MacOS');
    if (cross) {
      console.log(`cross target ${target}: skipping packaged runtime smoke test`);
    } else {
      execFileSync(join(bin, 'chickreomte-cli'), ['version'], { stdio: 'inherit' });
      const app = spawn(join(bin, 'chickreomte'), [], { stdio: 'inherit' });
      const exited = once(app, 'exit');
      try {
        await Promise.race([delay(5000), exited.then(([code]) => { throw new Error(`Packaged app exited early: ${code}`); })]);
      } finally {
        if (app.exitCode === null) app.kill('SIGTERM');
        await exited;
      }
    }
  } finally {
    execFileSync('hdiutil', ['detach', mount], { stdio: 'inherit' });
    rmdirSync(mount);
  }
  execFileSync('codesign', ['--force', '--sign', '-', output], { stdio: 'inherit' });
  execFileSync('codesign', ['--verify', '--verbose=2', output], { stdio: 'inherit' });
  execFileSync('hdiutil', ['verify', output], { stdio: 'inherit' });
}
const hash = createHash('sha256').update(readFileSync(output)).digest('hex');
writeFileSync(`${output}.sha256`, `${hash}  ${name}\n`);
const archiveHash = createHash('sha256').update(readFileSync(join('artifacts', archive))).digest('hex');
writeFileSync(`${join('artifacts', archive)}.sha256`, `${archiveHash}  ${archive}\n`);
console.log(output);
