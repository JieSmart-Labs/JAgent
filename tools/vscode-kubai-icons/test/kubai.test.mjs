import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { createRequire } from 'node:module';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const require = createRequire(import.meta.url);
const {
  cacheDirFor,
  decodeIcon,
  findModule,
  writeIconAssets,
} = require('../lib/kubai.js');
const { scanIconLines } = require('../lib/scan.js');

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, '..', '..', '..');
const iconsGo = path.join(repoRoot, 'internal', 'ui', 'kit', 'icons.go');

async function moduleOrSkip(t) {
  try {
    return await findModule(repoRoot);
  } catch (error) {
    t.skip(`需要 Go 与 mygo-kubai-icons 模块缓存：${error.message}`);
    return null;
  }
}

test('从 go.mod 的模块缓存实时解码新图标', async (t) => {
  const module = await moduleOrSkip(t);
  if (!module) return;
  assert.ok(module.registry.has('Plus'));
  assert.ok(module.registry.has('CircleCheck'));
  assert.ok(module.registry.has('CircleDotDashed'));
  assert.ok(module.registry.has('ClockFading'));
  assert.ok(module.registry.has('Anchor'));
  assert.ok(module.registry.size > 1000);

  for (const func of ['Plus', 'CircleCheck', 'CircleDotDashed', 'ClockFading', 'Anchor']) {
    const icon = decodeIcon(module, func);
    assert.equal(icon.func, func);
    assert.ok(icon.markup.length > 0);

    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kubai-icons-'));
    try {
      const files = writeIconAssets(icon, dir);
      const inline = fs.readFileSync(files.icon, 'utf8');
      const large = fs.readFileSync(files.outline, 'utf8');
      assert.match(inline, /width="16" height="16"/);
      assert.match(large, /width="160" height="160"/);
      assert.match(inline, /#5393FF/);
      assert.match(large, /#5393FF/);
      assert.ok(!inline.includes('currentColor'));
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  }
});

test('icons.go 里的所有函数都能从当前模块解码', async (t) => {
  const module = await moduleOrSkip(t);
  if (!module) return;
  const source = fs.readFileSync(iconsGo, 'utf8');
  const entries = scanIconLines(source);
  assert.ok(entries.length >= 37);
  for (const entry of entries) {
    const icon = decodeIcon(module, entry.func);
    assert.equal(icon.func, entry.func);
  }
});

test('模块目录变化时缓存目录也跟着变化', () => {
  const a = cacheDirFor('/tmp/storage', { hash: 'aaa' });
  const b = cacheDirFor('/tmp/storage', { hash: 'bbb' });
  assert.notEqual(a, b);
  assert.match(a, /icons\/v1-aaa$/);
});

test('未知图标明确报错', async (t) => {
  const module = await moduleOrSkip(t);
  if (!module) return;
  assert.throws(
    () => decodeIcon(module, 'DefinitelyNotAnIcon'),
    /图标库里没有/,
  );
});
