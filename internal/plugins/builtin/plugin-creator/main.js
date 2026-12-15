#!/usr/bin/env node
"use strict";

// JAgent 内置插件「plugin-creator」的 Node.js 工具进程。
// 零第三方依赖，通过换行分隔的 JSON-RPC 2.0 over stdio 与宿主通信，提供：
//   - scaffold_plugin : 生成规范的 JAgent 插件脚手架（declarative / node / exec）
//   - validate_plugin : 校验插件目录与 plugin.json（含 settings / settingsUI / 路径安全）
//   - pack_jat        : 将通过校验的插件目录打包为标准 .jat（ZIP 格式，保留可执行权限）
//   - get_host_models : 通过宿主 models/list 与 models/get API 读取当前大模型配置

const fs = require("node:fs");
const path = require("node:path");
const readline = require("node:readline");
const zlib = require("node:zlib");

const NAME_RE = /^[a-z0-9][a-z0-9._-]{0,63}$/;
const SETTING_KEY_RE = /^[A-Za-z][A-Za-z0-9._-]{0,63}$/;
const KNOWN_TOP_FIELDS = new Set([
  "name",
  "version",
  "description",
  "engines",
  "skills",
  "agents",
  "mcpServers",
  "main",
  "runtime",
  "grants",
  "hooks",
  "settings",
  "settingsUI",
  "mention",
]);
const KNOWN_GRANTS = new Set(["sessions.read", "sessions.write", "notifications"]);
const KNOWN_HOOKS = new Set([
  "SessionStart",
  "UserPromptSubmit",
  "PreToolUse",
  "PermissionRequest",
  "PostToolUse",
  "PostToolUseFailure",
  "Stop",
]);
const KNOWN_SETTING_TYPES = new Set(["string", "bool", "int", "path", "model"]);
const KNOWN_ENTRY_SLOTS = new Set(["settings", "sidebar", "topRight"]);

const state = {
  workspace: "",
  root: "",
  settings: {},
  settingsFile: "",
};

let nextHostReqID = 1;
const pendingHostReqs = new Map();

function sendLine(obj) {
  process.stdout.write(JSON.stringify(obj) + "\n");
}

function sendResult(id, result) {
  sendLine({ jsonrpc: "2.0", id, result });
}

function sendError(id, code, message) {
  sendLine({ jsonrpc: "2.0", id, error: { code, message } });
}

function callHost(method, params) {
  return new Promise((resolve, reject) => {
    const id = nextHostReqID++;
    const timer = setTimeout(() => {
      pendingHostReqs.delete(id);
      reject(new Error(`宿主请求 ${method} 超时`));
    }, 15000);
    pendingHostReqs.set(id, { resolve, reject, timer });
    sendLine({ jsonrpc: "2.0", id, method, params: params || {} });
  });
}

// ---------------------------------------------------------------------------
// 工具定义
// ---------------------------------------------------------------------------

const TOOL_SPECS = [
  {
    name: "scaffold_plugin",
    description:
      "Create a new JAgent plugin directory with a valid plugin.json, optional skill/agent, settings (including model picker), settingsUI entry points, and starter code.",
    inputSchema: {
      type: "object",
      properties: {
        name: {
          type: "string",
          description: "Plugin name matching ^[a-z0-9][a-z0-9._-]{0,63}$ (also used as directory name).",
        },
        description: {
          type: "string",
          description: "Short Chinese or English description of what the plugin does.",
        },
        version: {
          type: "string",
          description: "Semver version string, default 0.1.0.",
        },
        mode: {
          type: "string",
          enum: ["declarative", "node", "exec"],
          description: "Plugin template type; defaults to plugin setting defaultRuntime or node.",
        },
        targetDir: {
          type: "string",
          description: "Optional destination directory. Defaults to <outputDir or workspace>/<name>.",
        },
        entries: {
          type: "array",
          items: { type: "string", enum: ["settings", "sidebar", "topRight"] },
          description: "Optional host UI locations to register plugin settings entry points.",
        },
        inlineSettings: {
          type: "boolean",
          description: "Whether the plugin item in Settings -> Plugins shows an expandable settings section.",
        },
        mention: {
          type: "boolean",
          description: "Whether this plugin can be summoned in the chat composer via @ completion list. Defaults to false.",
        },
        includeModelSetting: {
          type: "boolean",
          description: "Include a model selector setting (with follow-default option). Defaults to true.",
        },
        includeSkill: {
          type: "boolean",
          description: "Generate skills/<name>/SKILL.md. Defaults to true.",
        },
        includeAgent: {
          type: "boolean",
          description: "Generate agents/<name>.md. Defaults to false.",
        },
        grants: {
          type: "array",
          items: { type: "string" },
          description: "Optional host channel grants (sessions.read, sessions.write, notifications).",
        },
        hooks: {
          type: "array",
          items: { type: "string" },
          description: "Optional hook event names to intercept.",
        },
      },
      required: ["name"],
    },
  },
  {
    name: "validate_plugin",
    description:
      "Validate a JAgent plugin directory and its plugin.json manifest against JAgent rules (schema, paths, settings, settingsUI, entry file).",
    readOnly: true,
    inputSchema: {
      type: "object",
      properties: {
        dir: {
          type: "string",
          description: "Absolute or workspace-relative path to the plugin directory.",
        },
      },
      required: ["dir"],
    },
  },
  {
    name: "pack_jat",
    description:
      "Validate a JAgent plugin directory and package it into a shareable .jat archive (standard ZIP preserving executable permissions).",
    inputSchema: {
      type: "object",
      properties: {
        dir: {
          type: "string",
          description: "Path to the plugin directory to package.",
        },
        outputPath: {
          type: "string",
          description: "Optional destination .jat file path. Defaults to <parent>/<name>-<version>.jat.",
        },
      },
      required: ["dir"],
    },
  },
  {
    name: "get_host_models",
    description:
      "Query JAgent's configured LLM models and current default model via the host JSON-RPC API (models/list and models/get).",
    readOnly: true,
    inputSchema: {
      type: "object",
      properties: {
        ref: {
          type: "string",
          description:
            "Optional model ref (providerId/modelId) or 'default' to resolve via models/get; omit to list all models via models/list.",
        },
      },
    },
  },
];

// ---------------------------------------------------------------------------
// 路径辅助
// ---------------------------------------------------------------------------

function resolveUserPath(raw) {
  const trimmed = String(raw || "").trim();
  if (!trimmed) return "";
  if (path.isAbsolute(trimmed)) return path.resolve(trimmed);
  const base = state.workspace || process.cwd();
  return path.resolve(base, trimmed);
}

function defaultBaseDir() {
  const configured = String(state.settings.outputDir || "").trim();
  if (configured) return resolveUserPath(configured);
  return state.workspace || process.cwd();
}

function insideDir(root, candidate) {
  const rel = path.relative(root, candidate);
  return rel !== ".." && !rel.startsWith(".." + path.sep) && !path.isAbsolute(rel);
}

// ---------------------------------------------------------------------------
// 校验逻辑（与 internal/plugins/manifest.go 保持同口径）
// ---------------------------------------------------------------------------

function validatePluginDir(dirInput) {
  const dir = resolveUserPath(dirInput);
  const errors = [];
  const warnings = [];
  if (!dir || !fs.existsSync(dir) || !fs.statSync(dir).isDirectory()) {
    return { ok: false, dir, errors: ["插件目录不存在或不是目录"], warnings };
  }
  const manifestPath = path.join(dir, "plugin.json");
  if (!fs.existsSync(manifestPath)) {
    return { ok: false, dir, errors: ["缺少 plugin.json"], warnings };
  }
  let raw;
  try {
    raw = JSON.parse(fs.readFileSync(manifestPath, "utf8"));
  } catch (err) {
    return { ok: false, dir, errors: ["plugin.json 不是合法 JSON：" + err.message], warnings };
  }
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) {
    return { ok: false, dir, errors: ["plugin.json 顶层必须是 JSON 对象"], warnings };
  }

  for (const key of Object.keys(raw)) {
    if (!KNOWN_TOP_FIELDS.has(key)) {
      warnings.push(`顶层未知字段 ${JSON.stringify(key)}，加载时会被忽略`);
    }
  }

  const dirName = path.basename(dir);
  const name = typeof raw.name === "string" ? raw.name.trim() : "";
  if (!name) {
    errors.push("name：必填");
  } else if (!NAME_RE.test(name)) {
    errors.push(`name：${JSON.stringify(name)} 不合法，必须匹配 ${NAME_RE}`);
  } else if (name !== dirName) {
    errors.push(`name：${JSON.stringify(name)} 与目录名 ${JSON.stringify(dirName)} 不一致`);
  }

  const checkRel = (field, val) => {
    if (val === undefined || val === null || val === "") return "";
    if (typeof val !== "string") {
      errors.push(`${field}：必须是相对路径字符串`);
      return "";
    }
    const trimmed = val.trim();
    if (!trimmed) return "";
    if (path.isAbsolute(trimmed)) {
      errors.push(`${field}：必须是相对插件根目录的路径`);
      return "";
    }
    const abs = path.resolve(dir, trimmed);
    if (!insideDir(dir, abs)) {
      errors.push(`${field}：${JSON.stringify(trimmed)} 指向插件目录之外`);
      return "";
    }
    return trimmed;
  };

  checkRel("skills", raw.skills);
  checkRel("agents", raw.agents);
  const mainRel = checkRel("main", raw.main);
  const runtime = typeof raw.runtime === "string" ? raw.runtime.trim() : "";

  if (runtime && runtime !== "node" && runtime !== "exec") {
    errors.push(`runtime：${JSON.stringify(runtime)} 不支持，只能是 node 或 exec`);
  }
  if (Boolean(mainRel) !== Boolean(runtime)) {
    errors.push("main：main 与 runtime 必须同时给出");
  }
  if (mainRel) {
    const mainAbs = path.resolve(dir, mainRel);
    if (!fs.existsSync(mainAbs) || fs.statSync(mainAbs).isDirectory()) {
      errors.push(`main：入口文件 ${JSON.stringify(mainRel)} 不存在或是目录`);
    }
  }

  if (Array.isArray(raw.grants)) {
    for (const g of raw.grants) {
      const val = typeof g === "string" ? g.trim() : "";
      if (!KNOWN_GRANTS.has(val)) {
        errors.push(`grants：${JSON.stringify(g)} 不在白名单（sessions.read、sessions.write、notifications）`);
      }
    }
  }

  if (Array.isArray(raw.hooks)) {
    for (const h of raw.hooks) {
      const val = typeof h === "string" ? h.trim() : "";
      if (!KNOWN_HOOKS.has(val)) {
        errors.push(`hooks：${JSON.stringify(h)} 不是已知事件`);
      }
    }
  }

  if (Array.isArray(raw.settings)) {
    const seenKeys = new Set();
    raw.settings.forEach((s, i) => {
      const prefix = `settings[${i}]`;
      const key = typeof s?.key === "string" ? s.key.trim() : "";
      const typ = typeof s?.type === "string" ? s.type.trim() : "";
      if (!key) {
        errors.push(`${prefix}.key：必填`);
        return;
      }
      if (!SETTING_KEY_RE.test(key)) {
        errors.push(`${prefix}.key：${JSON.stringify(key)} 不合法`);
        return;
      }
      if (seenKeys.has(key)) {
        errors.push(`${prefix}.key：${JSON.stringify(key)} 重复声明`);
        return;
      }
      seenKeys.add(key);
      if (!KNOWN_SETTING_TYPES.has(typ)) {
        errors.push(`${prefix}.type：${JSON.stringify(typ)} 不支持`);
      }
    });
  }

  if (raw.settingsUI !== undefined && raw.settingsUI !== null) {
    if (typeof raw.settingsUI !== "object" || Array.isArray(raw.settingsUI)) {
      errors.push("settingsUI：必须是对象");
    } else if (Array.isArray(raw.settingsUI.entries)) {
      for (const slot of raw.settingsUI.entries) {
        const val = typeof slot === "string" ? slot.trim() : "";
        if (!KNOWN_ENTRY_SLOTS.has(val)) {
          errors.push(`settingsUI.entries：${JSON.stringify(slot)} 不是已知入口位置（settings、sidebar、topRight）`);
        }
      }
    }
  }

  if (raw.mention !== undefined && raw.mention !== null) {
    if (typeof raw.mention !== "boolean") {
      if (typeof raw.mention !== "object" || Array.isArray(raw.mention)) {
        errors.push("mention：必须是布尔值（true/false）或配置对象");
      } else if (raw.mention.name !== undefined && raw.mention.name !== "") {
        const mName = typeof raw.mention.name === "string" ? raw.mention.name.trim() : "";
        if (!NAME_RE.test(mName)) {
          errors.push(`mention.name：${JSON.stringify(raw.mention.name)} 不合法`);
        }
      }
    }
  }

  return {
    ok: errors.length === 0,
    dir,
    name,
    version: (typeof raw.version === "string" && raw.version.trim()) || "0.0.0",
    errors,
    warnings,
  };
}

// ---------------------------------------------------------------------------
// 脚手架生成
// ---------------------------------------------------------------------------

function scaffoldPlugin(args) {
  const name = String(args?.name || "").trim();
  if (!NAME_RE.test(name)) {
    throw new Error(`插件名 ${JSON.stringify(name)} 不合法，必须匹配 ${NAME_RE}`);
  }
  const version = String(args?.version || "0.1.0").trim() || "0.1.0";
  const description = String(args?.description || `${name} 插件`).trim();
  const mode = String(args?.mode || state.settings.defaultRuntime || "node").trim();
  if (!["declarative", "node", "exec"].includes(mode)) {
    throw new Error(`mode 只能是 declarative、node 或 exec，收到 ${JSON.stringify(mode)}`);
  }

  const dest = args?.targetDir
    ? resolveUserPath(args.targetDir)
    : path.join(defaultBaseDir(), name);
  if (path.basename(dest) !== name) {
    throw new Error(`目标目录名（${path.basename(dest)}）必须与插件名（${name}）一致`);
  }
  if (fs.existsSync(dest) && fs.readdirSync(dest).length > 0) {
    throw new Error(`目标目录已存在且非空：${dest}`);
  }

  const includeSkill = args?.includeSkill !== false;
  const includeAgent = Boolean(args?.includeAgent);
  const includeModelSetting = args?.includeModelSetting !== false;

  const manifest = {
    name,
    version,
    description,
    engines: { jagent: "^0.1.0" },
  };
  if (includeSkill) manifest.skills = "skills";
  if (includeAgent) manifest.agents = "agents";
  if (mode === "node") {
    manifest.main = "main.js";
    manifest.runtime = "node";
  } else if (mode === "exec") {
    manifest.main = "bin/run.sh";
    manifest.runtime = "exec";
  }
  if (Array.isArray(args?.grants) && args.grants.length > 0) {
    manifest.grants = args.grants;
  }
  if (Array.isArray(args?.hooks) && args.hooks.length > 0) {
    manifest.hooks = args.hooks;
  }

  const settings = [];
  if (includeModelSetting) {
    settings.push({
      key: "model",
      type: "model",
      title: "使用模型",
      description: "从 JAgent 大模型列表选择；留空跟随默认模型",
      default: "",
    });
  }
  settings.push({
    key: "enabled",
    type: "bool",
    title: "启用功能",
    description: "控制插件核心功能开关",
    default: true,
  });
  manifest.settings = settings;

  const entries = Array.isArray(args?.entries) ? args.entries.filter((e) => KNOWN_ENTRY_SLOTS.has(e)) : [];
  manifest.settingsUI = {
    title: name,
    icon: "puzzle",
    entries,
    inline: args?.inlineSettings !== false,
  };
  if (args?.mention === true) {
    manifest.mention = true;
  }

  fs.mkdirSync(dest, { recursive: true });
  const created = [];

  const writeFile = (rel, content, fileMode) => {
    const full = path.join(dest, rel);
    fs.mkdirSync(path.dirname(full), { recursive: true });
    fs.writeFileSync(full, content, { encoding: "utf8", mode: fileMode || 0o644 });
    if (fileMode) fs.chmodSync(full, fileMode);
    created.push(rel);
  };

  writeFile("plugin.json", JSON.stringify(manifest, null, 2) + "\n");

  if (includeSkill) {
    writeFile(
      path.join("skills", name, "SKILL.md"),
      `---\nname: ${name}\ndescription: ${description}\n---\n\n# ${name}\n\n在此编写该技能的使用说明与工作流步骤。\n`
    );
  }
  if (includeAgent) {
    writeFile(
      path.join("agents", `${name}.md`),
      `---\nname: ${name}\ndescription: ${description}\ntype: general\n---\n\n你是 ${name} 专用子代理，请按插件规范完成任务。\n`
    );
  }
  if (mode === "node") {
    writeFile("main.js", renderNodeMainTemplate(name, description), 0o755);
  } else if (mode === "exec") {
    writeFile("bin/run.sh", renderExecTemplate(name), 0o755);
  }

  const validation = validatePluginDir(dest);
  return {
    dir: dest,
    files: created,
    validation,
  };
}

function renderNodeMainTemplate(name, description) {
  return `#!/usr/bin/env node
"use strict";

// ${name} - ${description}
// JAgent 插件进程模板（JSON-RPC 2.0 over stdio）。

const readline = require("node:readline");

let pluginSettings = {};
let nextReqID = 1;
const pending = new Map();

function send(obj) {
  process.stdout.write(JSON.stringify(obj) + "\\n");
}

function callHost(method, params) {
  return new Promise((resolve, reject) => {
    const id = nextReqID++;
    pending.set(id, { resolve, reject });
    send({ jsonrpc: "2.0", id, method, params: params || {} });
  });
}

const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
rl.on("line", async (line) => {
  if (!line.trim()) return;
  let msg;
  try {
    msg = JSON.parse(line);
  } catch {
    return;
  }
  if (!msg.method && msg.id !== undefined) {
    const entry = pending.get(msg.id);
    if (entry) {
      pending.delete(msg.id);
      if (msg.error) entry.reject(new Error(msg.error.message || "host error"));
      else entry.resolve(msg.result);
    }
    return;
  }
  const answer = (result) => send({ jsonrpc: "2.0", id: msg.id, result });
  const fail = (message) => send({ jsonrpc: "2.0", id: msg.id, error: { code: -32603, message } });

  try {
    switch (msg.method) {
      case "lifecycle/activate":
        pluginSettings = (msg.params && msg.params.settings) || {};
        answer({ ok: true });
        break;
      case "lifecycle/deactivate":
        answer({ ok: true });
        process.exit(0);
        break;
      case "tools/list":
        answer({
          tools: [
            {
              name: "status",
              description: "Show ${name} status and resolved JAgent model.",
              readOnly: true,
              inputSchema: { type: "object", properties: {} },
            },
          ],
        });
        break;
      case "tools/call": {
        const ref = typeof pluginSettings.model === "string" ? pluginSettings.model : "";
        const resolved = await callHost("models/get", { ref });
        answer({
          content: [
            {
              type: "text",
              text: JSON.stringify({ plugin: "${name}", settings: pluginSettings, model: resolved }, null, 2),
            },
          ],
        });
        break;
      }
      case "hook/run":
        answer({ decision: "allow" });
        break;
      default:
        send({ jsonrpc: "2.0", id: msg.id, error: { code: -32601, message: "未知方法：" + msg.method } });
    }
  } catch (err) {
    fail(err && err.message ? err.message : String(err));
  }
});
`;
}

function renderExecTemplate(name) {
  return `#!/bin/sh
# ${name} 可执行插件入口（将此脚本替换为编译后的二进制或可执行程序）
echo "请实现 ${name} 的 JSON-RPC 2.0 stdio 协议" >&2
exit 1
`;
}

// ---------------------------------------------------------------------------
// 纯 Node.js .jat（标准 ZIP）打包器：零外部命令依赖，保留 POSIX 可执行位
// ---------------------------------------------------------------------------

const CRC_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let i = 0; i < 256; i++) {
    let c = i;
    for (let k = 0; k < 8; k++) {
      c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[i] = c >>> 0;
  }
  return table;
})();

function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    c = CRC_TABLE[(c ^ buf[i]) & 0xff] ^ (c >>> 8);
  }
  return (c ^ 0xffffffff) >>> 0;
}

function collectPackFiles(rootDir) {
  const out = [];
  const walk = (cur) => {
    for (const entry of fs.readdirSync(cur, { withFileTypes: true })) {
      const name = entry.name;
      if (name === ".git" || name === "__MACOSX" || name === ".DS_Store") continue;
      const full = path.join(cur, name);
      if (entry.isSymbolicLink()) {
        throw new Error(`插件目录包含符号链接 ${path.relative(rootDir, full)}，无法跨设备打包`);
      }
      if (entry.isDirectory()) {
        walk(full);
      } else if (entry.isFile()) {
        const rel = path.relative(rootDir, full).split(path.sep).join("/");
        const st = fs.statSync(full);
        out.push({ rel, full, mode: st.mode, size: st.size });
      }
    }
  };
  walk(rootDir);
  out.sort((a, b) => (a.rel < b.rel ? -1 : a.rel > b.rel ? 1 : 0));
  return out;
}

function buildZipBuffer(files) {
  const localParts = [];
  const centralParts = [];
  let offset = 0;

  for (const item of files) {
    const raw = fs.readFileSync(item.full);
    const compressed = zlib.deflateRawSync(raw);
    const nameBuf = Buffer.from(item.rel, "utf8");
    const checksum = crc32(raw);
    const unixPerm = (item.mode & 0o111) !== 0 ? 0o100755 : 0o100644;
    const extAttr = (unixPerm << 16) >>> 0;

    // Local file header (30 bytes + name)
    const lfh = Buffer.alloc(30);
    lfh.writeUInt32LE(0x04034b50, 0);
    lfh.writeUInt16LE(20, 4); // version needed
    lfh.writeUInt16LE(0x0800, 6); // UTF-8 flag
    lfh.writeUInt16LE(8, 8); // deflate
    lfh.writeUInt16LE(0, 10); // mod time
    lfh.writeUInt16LE(0, 12); // mod date
    lfh.writeUInt32LE(checksum, 14);
    lfh.writeUInt32LE(compressed.length, 18);
    lfh.writeUInt32LE(raw.length, 22);
    lfh.writeUInt16LE(nameBuf.length, 26);
    lfh.writeUInt16LE(0, 28);

    localParts.push(lfh, nameBuf, compressed);

    // Central directory header (46 bytes + name)
    const cdh = Buffer.alloc(46);
    cdh.writeUInt32LE(0x02014b50, 0);
    cdh.writeUInt16LE((3 << 8) | 20, 4); // version made by: Unix
    cdh.writeUInt16LE(20, 6); // version needed
    cdh.writeUInt16LE(0x0800, 8); // UTF-8 flag
    cdh.writeUInt16LE(8, 10); // deflate
    cdh.writeUInt16LE(0, 12);
    cdh.writeUInt16LE(0, 14);
    cdh.writeUInt32LE(checksum, 16);
    cdh.writeUInt32LE(compressed.length, 20);
    cdh.writeUInt32LE(raw.length, 24);
    cdh.writeUInt16LE(nameBuf.length, 28);
    cdh.writeUInt16LE(0, 30);
    cdh.writeUInt16LE(0, 32);
    cdh.writeUInt16LE(0, 34);
    cdh.writeUInt16LE(0, 36);
    cdh.writeUInt32LE(extAttr, 38);
    cdh.writeUInt32LE(offset, 42);

    centralParts.push(cdh, nameBuf);
    offset += lfh.length + nameBuf.length + compressed.length;
  }

  const centralBuf = Buffer.concat(centralParts);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(0, 4);
  eocd.writeUInt16LE(0, 6);
  eocd.writeUInt16LE(files.length, 8);
  eocd.writeUInt16LE(files.length, 10);
  eocd.writeUInt32LE(centralBuf.length, 12);
  eocd.writeUInt32LE(offset, 16);
  eocd.writeUInt16LE(0, 20);

  return Buffer.concat([...localParts, centralBuf, eocd]);
}

function packJat(args) {
  const check = validatePluginDir(args?.dir);
  if (!check.ok) {
    throw new Error("插件校验未通过，无法打包：\n" + check.errors.join("\n"));
  }
  let outPath = args?.outputPath ? resolveUserPath(args.outputPath) : "";
  if (!outPath) {
    outPath = path.join(path.dirname(check.dir), `${check.name}-${check.version}.jat`);
  } else if (!outPath.toLowerCase().endsWith(".jat")) {
    throw new Error("插件包文件名必须以 .jat 结尾");
  }
  const files = collectPackFiles(check.dir);
  const zipData = buildZipBuffer(files);
  fs.mkdirSync(path.dirname(outPath), { recursive: true });
  const tmpPath = outPath + `.tmp-${process.pid}`;
  fs.writeFileSync(tmpPath, zipData);
  fs.renameSync(tmpPath, outPath);
  return {
    outputPath: outPath,
    name: check.name,
    version: check.version,
    files: files.length,
    bytes: zipData.length,
  };
}

// ---------------------------------------------------------------------------
// JSON-RPC 主循环
// ---------------------------------------------------------------------------

async function handleToolCall(name, args) {
  switch (name) {
    case "scaffold_plugin":
      return scaffoldPlugin(args);
    case "validate_plugin":
      return validatePluginDir(args?.dir);
    case "pack_jat":
      return packJat(args);
    case "get_host_models": {
      const ref = typeof args?.ref === "string" ? args.ref.trim() : "";
      if (ref) {
        return await callHost("models/get", { ref });
      }
      const list = await callHost("models/list", {});
      return {
        configuredSettingModel: state.settings.model || "",
        ...list,
      };
    }
    default:
      throw new Error(`未知工具：${name}`);
  }
}

const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
rl.on("line", async (line) => {
  if (!line.trim()) return;
  let msg;
  try {
    msg = JSON.parse(line);
  } catch {
    return;
  }
  // 宿主对我方发起请求的应答
  if (!msg.method && msg.id !== undefined) {
    const entry = pendingHostReqs.get(msg.id);
    if (entry) {
      pendingHostReqs.delete(msg.id);
      clearTimeout(entry.timer);
      if (msg.error) entry.reject(new Error(msg.error.message || "host error"));
      else entry.resolve(msg.result);
    }
    return;
  }
  if (!msg.method) return;

  try {
    switch (msg.method) {
      case "lifecycle/activate":
        state.workspace = (msg.params && msg.params.workspace) || "";
        state.root = (msg.params && msg.params.root) || "";
        state.settings = (msg.params && msg.params.settings) || {};
        state.settingsFile = (msg.params && msg.params.settingsFile) || "";
        sendResult(msg.id, { ok: true });
        break;
      case "lifecycle/deactivate":
        sendResult(msg.id, { ok: true });
        process.exit(0);
        break;
      case "tools/list":
        sendResult(msg.id, { tools: TOOL_SPECS });
        break;
      case "tools/call": {
        const toolName = msg.params && msg.params.name;
        const toolArgs = (msg.params && msg.params.arguments) || {};
        const data = await handleToolCall(toolName, toolArgs);
        sendResult(msg.id, {
          content: [{ type: "text", text: JSON.stringify(data, null, 2) }],
        });
        break;
      }
      default:
        sendError(msg.id, -32601, "未知方法：" + msg.method);
    }
  } catch (err) {
    if (msg.method === "tools/call") {
      sendResult(msg.id, {
        isError: true,
        content: [{ type: "text", text: err && err.message ? err.message : String(err) }],
      });
    } else {
      sendError(msg.id, -32603, err && err.message ? err.message : String(err));
    }
  }
});
