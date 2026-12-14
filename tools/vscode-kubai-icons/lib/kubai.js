'use strict';

// 运行时读取 go.mod 固定的 mygo-kubai-icons：定位模块目录、解码 line/icons_gen.go 里的
// 「base64(raw deflate(JSON))」几何数据，并按需生成两档 SVG（16px 行内、160px 浮窗大图）。
// 纯 Node 实现，不依赖生成器，也不把图标资源打进扩展包。

const crypto = require('crypto');
const fs = require('fs');
const path = require('path');
const zlib = require('zlib');
const { execFile } = require('child_process');
const { promisify } = require('util');

const execFileAsync = promisify(execFile);

const MODULE_PATH = 'github.com/JieSmart/mygo-kubai-icons';
const DEFAULT_COLOR = '#5393FF';
const CACHE_FORMAT = 'v1';

const TOK_LIGHT =
  'var(--kl-light, color-mix(in srgb, currentColor 42%, var(--kl-bg, #FFFFFF)))';
const TOK_FILL =
  'var(--kl-fill, color-mix(in srgb, currentColor 20%, var(--kl-bg, #FFFFFF)))';
const TOK_BADGE = 'var(--ki-b, currentColor)';

function escapeModulePath(value) {
  // Go module cache 把大写字母写成 `!` + 小写字母。
  return value.replace(/[A-Z]/g, (c) => `!${c.toLowerCase()}`);
}

function parseRegistry(source) {
  const registry = new Map();
  for (const m of source.matchAll(
    /func\s+(\w+)\(\)\s+\*Icon\s*\{\s*return\s+(f\w+)\.icon\((f\w+Data),\s*"([^"]+)"\)\s*\}/g,
  )) {
    registry.set(m[1], { dataConst: m[3], id: m[4] });
  }
  return registry;
}

function loadModule(dir) {
  const iconsGen = path.join(dir, 'line', 'icons_gen.go');
  const source = fs.readFileSync(iconsGen, 'utf8');
  const registry = parseRegistry(source);
  if (registry.size === 0) {
    throw new Error(`${iconsGen} 里没有解析出图标函数`);
  }
  return {
    dir,
    iconsGen,
    source,
    registry,
    version: path.basename(dir).split('@').pop() || 'unknown',
    hash: crypto.createHash('sha1').update(dir).digest('hex').slice(0, 12),
  };
}

async function runGo(args, cwd) {
  const { stdout } = await execFileAsync('go', args, {
    cwd,
    encoding: 'utf8',
    timeout: 15000,
    maxBuffer: 4 * 1024 * 1024,
  });
  return stdout.trim();
}

function versionFromGoMod(workspaceDir) {
  const gomod = path.join(workspaceDir, 'go.mod');
  if (!fs.existsSync(gomod)) return null;
  const source = fs.readFileSync(gomod, 'utf8');
  const pattern = new RegExp(
    MODULE_PATH.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s+(v[^\\s]+)',
  );
  const match = source.match(pattern);
  return match ? match[1] : null;
}

/**
 * 找到工作区当前使用的图标库模块目录。
 *
 * 优先 `go list -m -f '{{.Dir}}'`，它能正确处理 replace、workspace 和版本升级；
 * 失败时退回 go.mod 里的版本 + GOMODCACHE 路径。
 *
 * @param {string} workspaceDir 包含 go.mod 的目录。
 * @returns {Promise<ReturnType<typeof loadModule>>}
 */
async function findModule(workspaceDir) {
  try {
    const dir = await runGo(
      ['list', '-m', '-f', '{{.Dir}}', MODULE_PATH],
      workspaceDir,
    );
    const first = dir.split(/\r?\n/).filter(Boolean).pop();
    const resolved = first
      ? path.isAbsolute(first)
        ? first
        : path.resolve(workspaceDir, first)
      : '';
    if (resolved && fs.existsSync(path.join(resolved, 'line', 'icons_gen.go'))) {
      return loadModule(resolved);
    }
  } catch {
    // 继续走 GOMODCACHE 兜底。
  }

  const version = versionFromGoMod(workspaceDir);
  if (!version) {
    throw new Error(
      `没在 ${workspaceDir}/go.mod 里找到 ${MODULE_PATH}。请确认工作区是 JAgent 仓库根目录。`,
    );
  }

  let cacheRoot = '';
  try {
    cacheRoot = await runGo(['env', 'GOMODCACHE'], workspaceDir);
  } catch {
    throw new Error('找不到 go 命令。请确认 Go 已安装并在 PATH 中。');
  }

  const candidates = [
    path.join(cacheRoot, `${escapeModulePath(MODULE_PATH)}@${version}`),
    path.join(cacheRoot, 'github.com', 'JieSmart', `mygo-kubai-icons@${version}`),
  ];
  for (const dir of candidates) {
    if (fs.existsSync(path.join(dir, 'line', 'icons_gen.go'))) {
      return loadModule(dir);
    }
  }

  throw new Error(
    `找不到 ${MODULE_PATH}@${version} 的模块缓存。请先运行 go mod download。`,
  );
}

function normalizeMarkup(markup, prefix) {
  let out = markup
    .replace(/\s+data-l="[^"]*"/g, '')
    .split(TOK_LIGHT)
    .join('var(--kubai-light)')
    .split(TOK_FILL)
    .join('var(--kubai-fill)')
    .split(TOK_BADGE)
    .join('currentColor');
  out = out.replace(/\bid="([^"]+)"/g, (_, id) => `id="${prefix}-${id}"`);
  out = out.replace(/url\(#([^)]+)\)/g, (_, id) => `url(#${prefix}-${id})`);
  return out;
}

function hexToRgb(hex) {
  const n = parseInt(hex.slice(1), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function mixHex(hex, toward, t) {
  const a = hexToRgb(hex);
  const b = hexToRgb(toward);
  const m = a.map((v, i) => Math.round(v * (1 - t) + b[i] * t));
  return '#' + m.map((v) => v.toString(16).padStart(2, '0')).join('');
}

function staticSvg(markup, size) {
  const light = mixHex(DEFAULT_COLOR, '#FFFFFF', 0.58);
  const fill = mixHex(DEFAULT_COLOR, '#FFFFFF', 0.8);
  const body = markup
    .split('var(--kubai-light)')
    .join(light)
    .split('var(--kubai-fill)')
    .join(fill)
    .split('currentColor')
    .join(DEFAULT_COLOR);
  return (
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" ' +
    `width="${size}" height="${size}" fill="none">${body}</svg>\n`
  );
}

/**
 * 解码一个图标在 outline / 2 描边下的静止几何。
 *
 * @param {Awaited<ReturnType<typeof findModule>>} module
 * @param {string} func Go 函数名，如 `CircleCheck`。
 * @returns {{func: string, id: string, markup: string}}
 */
function decodeIcon(module, func) {
  const entry = module.registry.get(func);
  if (!entry) {
    throw new Error(`图标库里没有 ${func}()`);
  }
  const match = module.source.match(
    new RegExp('const\\s+' + entry.dataConst + '\\s*=\\s*`\\n([^`]+)`'),
  );
  if (!match) {
    throw new Error(`找不到 ${entry.dataConst} 的图标数据`);
  }
  const packed = match[1].replace(/\s+/g, '');
  const data = JSON.parse(
    zlib.inflateRawSync(Buffer.from(packed, 'base64')).toString('utf8'),
  );
  const raw = data.marks?.[1]?.[0];
  if (typeof raw !== 'string' || raw.length === 0) {
    throw new Error(`${func}() 缺少 outline / 2 的几何`);
  }
  return {
    func,
    id: entry.id,
    markup: normalizeMarkup(raw, `kubai-${entry.id}`),
  };
}

/**
 * 把图标的 16px 与 160px SVG 写进缓存目录。
 *
 * @param {{id: string, markup: string}} icon
 * @param {string} dir
 * @returns {{dir: string, icon: string, outline: string}}
 */
function writeIconAssets(icon, dir) {
  fs.mkdirSync(dir, { recursive: true });
  const iconFile = path.join(dir, `${icon.id}-16.svg`);
  const outlineFile = path.join(dir, `${icon.id}.svg`);
  fs.writeFileSync(iconFile, staticSvg(icon.markup, 16));
  fs.writeFileSync(outlineFile, staticSvg(icon.markup, 160));
  return { dir, icon: iconFile, outline: outlineFile };
}

/**
 * 扩展 globalStorage 下的按模块目录隔离的缓存目录。
 *
 * @param {string} storageRoot `context.globalStorageUri.fsPath`
 * @param {{hash: string}} module
 */
function cacheDirFor(storageRoot, module) {
  return path.join(storageRoot, 'icons', `${CACHE_FORMAT}-${module.hash}`);
}

module.exports = {
  DEFAULT_COLOR,
  MODULE_PATH,
  cacheDirFor,
  decodeIcon,
  findModule,
  writeIconAssets,
};
