#!/usr/bin/env node
'use strict';

const crypto = require('crypto');
const fs = require('fs');
const https = require('https');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const pkg = require('../package.json');
const VERSION = pkg.version;
const REPO = 'zarya8096-max/nero-sandbox';

function getPlatformTarget() {
  const platformMap = { linux: 'linux', darwin: 'darwin', win32: 'windows' };
  const archMap = { x64: 'amd64', arm64: 'arm64' };
  const goos = platformMap[process.platform];
  const goarch = archMap[process.arch];
  if (!goos || !goarch) {
    throw new Error(`Unsupported platform: ${process.platform}/${process.arch}`);
  }
  const ext = goos === 'windows' ? '.exe' : '';
  return {
    goos,
    goarch,
    ext,
    assetName: `nero_${VERSION}_${goos}_${goarch}${ext}`
  };
}

function getCacheDir() {
  const base =
    process.env.NERO_CACHE_DIR ||
    (process.platform === 'win32'
      ? path.join(process.env.LOCALAPPDATA || os.homedir(), 'nero-sandbox', 'cache')
      : path.join(process.env.XDG_CACHE_HOME || path.join(os.homedir(), '.cache'), 'nero-sandbox'));
  return path.join(base, `v${VERSION}`);
}

function fetchBuffer(url, redirects = 0) {
  if (redirects > 5) return Promise.reject(new Error('Too many redirects'));
  const parsed = new URL(url);
  if (parsed.protocol !== 'https:') {
    return Promise.reject(new Error(`Refusing non-HTTPS download URL: ${url}`));
  }
  const allowedHosts = ['github.com', 'objects.githubusercontent.com', 'release-assets.githubusercontent.com'];
  if (!allowedHosts.some((h) => parsed.hostname === h || parsed.hostname.endsWith('.' + h))) {
    return Promise.reject(new Error(`Refusing untrusted download host: ${parsed.hostname}`));
  }

  return new Promise((resolve, reject) => {
    https
      .get(url, { headers: { 'User-Agent': `nero-sandbox-launcher/${VERSION}` } }, (res) => {
        if (res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
          res.resume();
          resolve(fetchBuffer(res.headers.location, redirects + 1));
          return;
        }
        if (res.statusCode !== 200) {
          res.resume();
          reject(new Error(`Download failed (${res.statusCode}) for ${url}`));
          return;
        }
        const chunks = [];
        res.on('data', (c) => chunks.push(c));
        res.on('end', () => resolve(Buffer.concat(chunks)));
        res.on('error', reject);
      })
      .on('error', reject);
  });
}

async function ensureBinary() {
  if (process.env.NERO_BINARY_PATH && fs.existsSync(process.env.NERO_BINARY_PATH)) {
    return process.env.NERO_BINARY_PATH;
  }

  const target = getPlatformTarget();
  const cacheDir = getCacheDir();
  const binPath = path.join(cacheDir, `nero${target.ext}`);

  // Works fully offline once cached
  if (fs.existsSync(binPath)) {
    return binPath;
  }

  fs.mkdirSync(cacheDir, { recursive: true });
  const baseUrl = `https://github.com/${REPO}/releases/download/v${VERSION}`;

  process.stderr.write(`[nero-sandbox] Downloading verified binary ${target.assetName}...\n`);
  const checksumText = (await fetchBuffer(`${baseUrl}/SHA256SUMS.txt`)).toString('utf8');
  const expectedLine = checksumText
    .split(/\r?\n/)
    .map((l) => l.trim())
    .find((l) => l.endsWith(`  ${target.assetName}`) || l.endsWith(` ${target.assetName}`));

  if (!expectedLine) {
    throw new Error(`Checksum entry not found for ${target.assetName} in SHA256SUMS.txt`);
  }
  const expectedHash = expectedLine.split(/\s+/)[0].toLowerCase();

  const binBuf = await fetchBuffer(`${baseUrl}/${target.assetName}`);
  const actualHash = crypto.createHash('sha256').update(binBuf).digest('hex').toLowerCase();
  if (actualHash !== expectedHash) {
    throw new Error(`SHA256 checksum mismatch for ${target.assetName}: expected ${expectedHash}, got ${actualHash}`);
  }

  const tmpPath = `${binPath}.tmp-${process.pid}`;
  fs.writeFileSync(tmpPath, binBuf, { mode: 0o755 });
  fs.renameSync(tmpPath, binPath);
  return binPath;
}

(async () => {
  try {
    const binPath = await ensureBinary();
    const res = spawnSync(binPath, process.argv.slice(2), {
      stdio: 'inherit'
    });
    if (res.error) {
      process.stderr.write(`[nero-sandbox] Failed to execute binary: ${res.error.message}\n`);
      process.exit(1);
    }
    process.exit(res.status ?? 0);
  } catch (err) {
    process.stderr.write(`[nero-sandbox] Error: ${err.message}\n`);
    process.stderr.write(`[nero-sandbox] Tip: Set NERO_BINARY_PATH to a locally built 'nero' binary for offline or custom builds.\n`);
    process.exit(1);
  }
})();
