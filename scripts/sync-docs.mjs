#!/usr/bin/env node
import { createHash } from 'node:crypto';
import { copyFileSync, existsSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const rootDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const srcPath = path.join(rootDir, 'docs', 'index.html');
const dstPath = path.join(rootDir, 'frontend', 'public', 'guide.html');

function sha256(filePath) {
  return createHash('sha256').update(readFileSync(filePath)).digest('hex');
}

const checkOnly = process.argv.includes('--check');

if (!existsSync(srcPath)) {
  console.error(`Source file missing: ${srcPath}`);
  process.exit(1);
}

if (checkOnly) {
  if (!existsSync(dstPath)) {
    console.error(`Target file missing: ${dstPath}`);
    process.exit(1);
  }
  const srcHash = sha256(srcPath);
  const dstHash = sha256(dstPath);
  if (srcHash !== dstHash) {
    console.error('Docs out of sync!');
    console.error(`  docs/index.html:            ${srcHash}`);
    console.error(`  frontend/public/guide.html: ${dstHash}`);
    console.error('Run `node scripts/sync-docs.mjs` (or `make sync-docs`) to synchronize.');
    process.exit(1);
  }
  console.log(`Docs in sync (SHA-256: ${srcHash})`);
  process.exit(0);
}

copyFileSync(srcPath, dstPath);
console.log(`Synced docs/index.html -> frontend/public/guide.html (SHA-256: ${sha256(dstPath)})`);
