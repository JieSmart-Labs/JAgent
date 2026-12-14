'use strict';

// 扫描 Go 源码里与 Kubai line 图标有关的行。纯粹的函数，不依赖 vscode，便于单测。
//
// 支持两种行：
//   1. 定义：`IconPlus = line.Plus()` / `icon := line.Folder()`
//   2. 调用（可选）：任意 `line.Folder()` 出现的位置
// 字符串、rune、原始字符串与块注释里的内容不会误判。

const DEF_RE =
  /^\s*(?:(?:var|const)\s+)?([A-Za-z_]\w*)\s*(?::=|=)\s*line\.([A-Za-z_]\w*)\(\)\s*$/;
const CALL_RE =
  /(?:\b([A-Za-z_]\w*)\s*(?::=|=)\s*)?\bline\.([A-Za-z_]\w*)\(/g;

function blank(n) {
  return ' '.repeat(Math.max(0, n));
}

// 把字符串、rune、注释换成空格，保留列位置；跨行状态写在 state 里。
function sanitizeLine(line, state) {
  let out = '';
  let i = 0;
  while (i < line.length) {
    if (state.block) {
      const end = line.indexOf('*/', i);
      if (end === -1) {
        out += blank(line.length - i);
        break;
      }
      out += blank(end + 2 - i);
      i = end + 2;
      state.block = false;
      continue;
    }
    if (state.raw) {
      const end = line.indexOf('`', i);
      if (end === -1) {
        out += blank(line.length - i);
        break;
      }
      out += blank(end + 1 - i);
      i = end + 1;
      state.raw = false;
      continue;
    }

    const ch = line[i];
    if (ch === '/' && line[i + 1] === '/') {
      out += blank(line.length - i);
      break;
    }
    if (ch === '/' && line[i + 1] === '*') {
      state.block = true;
      out += '  ';
      i += 2;
      continue;
    }
    if (ch === '`') {
      state.raw = true;
      out += ' ';
      i += 1;
      continue;
    }
    if (ch === '"' || ch === "'") {
      const quote = ch;
      out += ' ';
      i += 1;
      while (i < line.length) {
        if (line[i] === '\\') {
          out += blank(Math.min(2, line.length - i));
          i += 2;
          continue;
        }
        if (line[i] === quote) {
          out += ' ';
          i += 1;
          break;
        }
        out += ' ';
        i += 1;
      }
      continue;
    }
    out += ch;
    i += 1;
  }
  return out;
}

/**
 * 找出源码里的图标行。
 *
 * @param {string} text Go 源码。
 * @param {{usages?: boolean}} [options] usages 为 true 时连 `line.Xxx()` 的调用行也算。
 * @returns {Array<{line: number, key: string|null, func: string, text: string}>}
 *   line 从 1 开始；key 是赋值目标（调用行没有赋值时为 null）。
 */
function scanIconLines(text, options = {}) {
  const lines = text.split(/\r?\n/);
  const state = { block: false, raw: false };
  const found = [];
  for (let n = 0; n < lines.length; n++) {
    const raw = lines[n];
    const clean = sanitizeLine(raw, state);
    let match = clean.match(DEF_RE);
    if (match) {
      found.push({
        line: n + 1,
        key: match[1],
        func: match[2],
        text: raw.trim(),
      });
      continue;
    }
    if (!options.usages) continue;
    CALL_RE.lastIndex = 0;
    match = CALL_RE.exec(clean);
    if (match) {
      found.push({
        line: n + 1,
        key: match[1] || null,
        func: match[2],
        text: raw.trim(),
      });
    }
  }
  return found;
}

module.exports = { scanIconLines };
