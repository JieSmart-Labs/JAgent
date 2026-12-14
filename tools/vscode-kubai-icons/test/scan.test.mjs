import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const require = createRequire(import.meta.url);
const { scanIconLines } = require('../lib/scan.js');

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, '..', '..', '..');
const iconsGo = path.join(repoRoot, 'internal', 'ui', 'kit', 'icons.go');

test('扫描 icons.go 得到全部图标定义', () => {
  const source = fs.readFileSync(iconsGo, 'utf8');
  const found = scanIconLines(source);
  assert.ok(found.length >= 37);
  assert.deepEqual(found[0], {
    line: 19,
    key: 'IconPlus',
    func: 'Plus',
    text: 'IconPlus             = line.Plus()',
  });
  const keys = found.map((item) => item.key);
  for (const key of [
      'IconPlus',
      'IconChevronDown',
      'IconSend',
      'IconCheck',
      'IconX',
      'IconStop',
      'IconLoader',
      'IconMessageSquareDot',
      'IconFolder',
      'IconSparkles',
      'IconSettings',
      'IconHand',
      'IconShieldHalf',
      'IconCircleAlert',
      'IconCircleCheck',
      'IconCircleDotDashed',
      'IconClockFading',
      'IconPaperclip',
      'IconTerminal',
      'IconFeather',
      'IconBrain',
      'IconFileText',
      'IconBlocks',
      'IconFile',
      'IconFileImage',
      'IconLightbulb',
      'IconListCheck',
      'IconSun',
      'IconPanelLeftClose',
      'IconPanelLeftOpen',
      'IconPanelRightClose',
      'IconPanelRightOpen',
      'IconCopy',
      'IconPencil',
      'IconArchive',
      'IconTrash',
      'IconMic',
  ]) {
    assert.ok(keys.includes(key), `缺少 ${key}`);
  }
});

test('跳过注释、字符串与原始字符串', () => {
  const source = [
    'package kit',
    '// IconFake = line.Fake()',
    '/* line.Fake2()',
    '   IconFake3 = line.Fake3() */',
    'var s = "line.Fake4()"',
    'var raw = `line.Fake5()',
    'IconFake6 = line.Fake6()`',
    'IconFolder = line.Folder() // 行尾注释',
    'x := line.Settings()',
  ].join('\n');
  const found = scanIconLines(source, { usages: true });
  assert.deepEqual(found, [
    {
      line: 8,
      key: 'IconFolder',
      func: 'Folder',
      text: 'IconFolder = line.Folder() // 行尾注释',
    },
    {
      line: 9,
      key: 'x',
      func: 'Settings',
      text: 'x := line.Settings()',
    },
  ]);
});

test('默认不扫描普通调用行', () => {
  const source = 'func view(c *ui.Context) {\n\tline.Folder().View(c)\n}\n';
  assert.deepEqual(scanIconLines(source), []);
  assert.deepEqual(scanIconLines(source, { usages: true }), [
    {
      line: 2,
      key: null,
      func: 'Folder',
      text: 'line.Folder().View(c)',
    },
  ]);
});
