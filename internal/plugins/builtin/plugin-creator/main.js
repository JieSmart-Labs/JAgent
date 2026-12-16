#!/usr/bin/env node
"use strict";

// JAgent 内置插件「plugin-creator」的 Node.js 工具进程。
// 零第三方依赖，通过换行分隔的 JSON-RPC 2.0 over stdio 与宿主通信，提供：
//   - scaffold_plugin : 生成规范的 JAgent 插件脚手架（declarative / node / exec）
//   - validate_plugin : 校验插件目录与 plugin.json（与 internal/plugins/manifest.go 同口径）
//   - pack_jat        : 将通过校验的插件目录打包为标准 .jat（ZIP 格式，保留可执行权限与体量上限）
//   - get_host_models : 通过宿主 models/list 与 models/get API 读取当前大模型配置

const fs = require("node:fs");
const path = require("node:path");
const readline = require("node:readline");
const zlib = require("node:zlib");

const NAME_RE = /^[a-z0-9][a-z0-9._-]{0,63}$/;
const SETTING_KEY_RE = /^[A-Za-z][A-Za-z0-9._-]{0,63}$/;
const SAFE_VERSION_RE = /^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$/;

// 与 internal/plugins/package.go 保持一致的打包体量上限。
const MAX_PACKAGE_FILES = 2000;
const MAX_SINGLE_FILE_BYTES = 50 * 1024 * 1024;
const MAX_PACKAGE_BYTES = 100 * 1024 * 1024;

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
  hasWorkspaceParam: false,
  root: "",
  settings: {},
  settingsFile: "",
};

let nextHostReqID = 1;
const pendingHostReqs = new Map();

function sendLine(obj, cb) {
  const payload = JSON.stringify(obj) + "\n";
  if (typeof cb === "function") {
    process.stdout.write(payload, cb);
  } else {
    process.stdout.write(payload);
  }
}

function sendResult(id, result, cb) {
  sendLine({ jsonrpc: "2.0", id, result }, cb);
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
    if (typeof timer.unref === "function") {
      timer.unref();
    }
    pendingHostReqs.set(id, { resolve, reject, timer });
    sendLine({ jsonrpc: "2.0", id, method, params: params || {} });
  });
}

function failAllPendingHostReqs(reason) {
  for (const [id, entry] of pendingHostReqs.entries()) {
    clearTimeout(entry.timer);
    pendingHostReqs.delete(id);
    entry.reject(new Error(reason));
  }
}

function isPlainObject(v) {
  return v !== null && typeof v === "object" && !Array.isArray(v);
}

function sanitizeSingleLine(raw, fallback) {
  const cleaned = String(raw ?? "")
    .replace(/[\r\n\u2028\u2029]+/g, " ")
    .trim();
  return cleaned || fallback;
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
          description: "Version string (default 0.1.0; must not contain path separators or '..').",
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
      "Validate a JAgent plugin directory and its plugin.json manifest against JAgent rules (schema, engines, paths, settings, settingsUI, mention, mcpServers, entry file).",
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
      "Validate a JAgent plugin directory and package it into a shareable .jat archive (standard ZIP preserving executable permissions). Defaults to <outputDir or parent>/<name>-<version>.jat.",
    inputSchema: {
      type: "object",
      properties: {
        dir: {
          type: "string",
          description: "Path to the plugin directory to package.",
        },
        outputPath: {
          type: "string",
          description: "Optional destination .jat file path. Defaults to <outputDir or parent>/<name>-<version>.jat.",
        },
      },
      required: ["dir"],
    },
  },
  {
    name: "get_host_models",
    description:
      "Query JAgent's configured LLM models and current default model via the host JSON-RPC API (models/list and models/get), plus this plugin's configuredSettingModel.",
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

function canonicalPath(p) {
  const abs = path.resolve(p);
  try {
    return fs.realpathSync(abs);
  } catch {
    // 目标尚未创建时，向上解析最近存在的祖先目录的真实路径，避免 macOS /var -> /private/var 失配。
    const parts = [];
    let cur = abs;
    while (true) {
      const parent = path.dirname(cur);
      if (parent === cur) return abs;
      parts.push(path.basename(cur));
      cur = parent;
      try {
        const real = fs.realpathSync(cur);
        return path.join(real, ...parts.reverse());
      } catch {}
    }
  }
}

function effectiveWorkspace() {
  const ws = String(state.workspace || "").trim();
  if (ws) return path.resolve(ws);
  // 宿主已显式下发 workspace: "" 表示当前未打开工作区，不得回落到 process.cwd()。
  if (state.hasWorkspaceParam) return "";
  const cwd = canonicalPath(process.cwd());
  const root = String(state.root || "").trim() ? canonicalPath(state.root) : "";
  // 兼容未下发 workspace 字段的旧宿主：若 cwd 与插件根目录一致，绝不把内置目录当工作区。
  if (root && cwd === root) return "";
  return cwd;
}

function resolveUserPath(raw) {
  const trimmed = String(raw || "").trim();
  if (!trimmed) return "";
  if (path.isAbsolute(trimmed)) return path.resolve(trimmed);
  const base = effectiveWorkspace();
  if (!base) {
    throw new Error(`当前未打开工作区，无法解析相对路径：${trimmed}；请传入绝对路径或在设置中配置默认输出目录`);
  }
  return path.resolve(base, trimmed);
}

function configuredOutputDir() {
  const configured = String(state.settings.outputDir || "").trim();
  if (!configured) return "";
  return resolveUserPath(configured);
}

function defaultBaseDir() {
  const out = configuredOutputDir();
  if (out) return out;
  const ws = effectiveWorkspace();
  if (ws) return ws;
  throw new Error("当前未打开工作区且未配置默认输出目录（outputDir），请显式传入 targetDir 或在插件设置中配置默认输出目录");
}

function insideDir(root, candidate) {
  const rel = path.relative(root, candidate);
  return rel !== ".." && !rel.startsWith(".." + path.sep) && !path.isAbsolute(rel);
}

function isSafeVersion(v) {
  if (!v) return false;
  if (v.includes("/") || v.includes("\\") || v.includes("..")) return false;
  return SAFE_VERSION_RE.test(v);
}

// ---------------------------------------------------------------------------
// 校验逻辑（与 internal/plugins/manifest.go 保持同口径）
// ---------------------------------------------------------------------------

function editDistanceAtMostOne(a, b) {
  if (a === b) return true;
  if (a.length > b.length) [a, b] = [b, a];
  if (b.length - a.length > 1) return false;
  let i = 0;
  while (i < a.length && a[i] === b[i]) i++;
  if (a.length === b.length) {
    return a.slice(i + 1) === b.slice(i + 1);
  }
  return a.slice(i) === b.slice(i + 1);
}

function closeFieldName(misspelled) {
  const lower = String(misspelled || "").trim().toLowerCase();
  if (!lower) return "";
  for (const known of KNOWN_TOP_FIELDS) {
    if (known === lower) return "";
    if (editDistanceAtMostOne(lower, known)) return known;
  }
  return "";
}

function parseStrictSemver(v) {
  const parts = String(v).split(".");
  if (parts.length !== 3) return null;
  const nums = [];
  for (const part of parts) {
    if (!/^\d+$/.test(part)) return null;
    const n = Number(part);
    if (!Number.isSafeInteger(n) || n < 0) return null;
    nums.push(n);
  }
  return nums;
}

function validateEngineConstraint(rawConstraint) {
  const trimmed = rawConstraint.trim();
  if (!trimmed) return "";
  const body = trimmed.startsWith("^") ? trimmed.slice(1).trim() : trimmed;
  if (!parseStrictSemver(body)) {
    return `${JSON.stringify(trimmed)} 不合法，只支持 ^x.y.z 或 x.y.z`;
  }
  return "";
}

function validatePluginDir(dirInput) {
  let dir;
  try {
    dir = resolveUserPath(dirInput);
  } catch (err) {
    return { ok: false, dir: String(dirInput || ""), errors: [err.message], warnings: [] };
  }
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
  if (!isPlainObject(raw)) {
    return { ok: false, dir, errors: ["plugin.json 顶层必须是 JSON 对象"], warnings };
  }

  for (const key of Object.keys(raw).sort()) {
    if (!KNOWN_TOP_FIELDS.has(key)) {
      const suggestion = closeFieldName(key);
      const hint = suggestion ? `（是否想写 ${JSON.stringify(suggestion)}？）` : "";
      warnings.push(`${key}：未知字段，已忽略${hint}`);
    }
  }

  const dirName = path.basename(dir);
  let name = "";
  if (raw.name === undefined || raw.name === null || raw.name === "") {
    errors.push("name：必填");
  } else if (typeof raw.name !== "string") {
    errors.push("name：必须是字符串");
  } else {
    name = raw.name.trim();
    if (!name) {
      errors.push("name：必填");
    } else if (!NAME_RE.test(name)) {
      errors.push(`name：${JSON.stringify(name)} 不合法，必须匹配 ${NAME_RE}`);
    } else if (name !== dirName) {
      errors.push(`name：${JSON.stringify(name)} 与目录名 ${JSON.stringify(dirName)} 不一致`);
    }
  }

  let version = "0.0.0";
  if (raw.version !== undefined && raw.version !== null) {
    if (typeof raw.version !== "string") {
      errors.push("version：必须是字符串");
    } else {
      const trimmedVer = raw.version.trim();
      if (trimmedVer) {
        if (!isSafeVersion(trimmedVer)) {
          errors.push(`version：${JSON.stringify(trimmedVer)} 包含非法字符，只能包含字母、数字与 . _ + - 且不能含 ..`);
        } else {
          version = trimmedVer;
        }
      }
    }
  }

  if (raw.description !== undefined && raw.description !== null && typeof raw.description !== "string") {
    errors.push("description：必须是字符串");
  }

  if (raw.engines !== undefined && raw.engines !== null) {
    if (!isPlainObject(raw.engines)) {
      errors.push("engines：必须是对象");
    } else if (raw.engines.jagent !== undefined && raw.engines.jagent !== null) {
      if (typeof raw.engines.jagent !== "string") {
        errors.push("engines.jagent：必须是字符串");
      } else {
        const engineErr = validateEngineConstraint(raw.engines.jagent);
        if (engineErr) {
          errors.push(`engines.jagent：${engineErr}`);
        }
      }
    }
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

  let runtime = "";
  if (raw.runtime !== undefined && raw.runtime !== null) {
    if (typeof raw.runtime !== "string") {
      errors.push("runtime：必须是字符串");
    } else {
      runtime = raw.runtime.trim();
    }
  }

  if (runtime && runtime !== "node" && runtime !== "exec") {
    errors.push(`runtime：${JSON.stringify(runtime)} 不支持，只能是 node 或 exec`);
  }
  if (Boolean(mainRel) !== Boolean(runtime)) {
    errors.push("main：main 与 runtime 必须同时给出");
  }
  if (mainRel) {
    const mainAbs = path.resolve(dir, mainRel);
    let lst;
    try {
      lst = fs.lstatSync(mainAbs);
    } catch {
      lst = null;
    }
    if (!lst) {
      errors.push(`main：入口文件 ${JSON.stringify(mainRel)} 不存在`);
    } else if (lst.isSymbolicLink()) {
      errors.push(`main：入口文件 ${JSON.stringify(mainRel)} 不能是符号链接`);
    } else if (lst.isDirectory()) {
      errors.push(`main：入口文件 ${JSON.stringify(mainRel)} 不能是目录`);
    } else {
      try {
        const realRoot = fs.realpathSync(dir);
        const realMain = fs.realpathSync(mainAbs);
        if (!insideDir(realRoot, realMain)) {
          errors.push(`main：入口文件 ${JSON.stringify(mainRel)} 实际指向插件目录之外`);
        }
      } catch {
        errors.push(`main：无法解析入口文件 ${JSON.stringify(mainRel)}`);
      }
    }
  }

  if (raw.grants !== undefined && raw.grants !== null) {
    if (!Array.isArray(raw.grants)) {
      errors.push("grants：必须是字符串数组");
    } else {
      for (const g of raw.grants) {
        if (typeof g !== "string") {
          errors.push(`grants：${JSON.stringify(g)} 必须是字符串`);
          continue;
        }
        const val = g.trim();
        if (!KNOWN_GRANTS.has(val)) {
          errors.push(`grants：${JSON.stringify(g)} 不在白名单（sessions.read、sessions.write、notifications）`);
        }
      }
    }
  }

  if (raw.hooks !== undefined && raw.hooks !== null) {
    if (!Array.isArray(raw.hooks)) {
      errors.push("hooks：必须是字符串数组");
    } else {
      for (const h of raw.hooks) {
        if (typeof h !== "string") {
          errors.push(`hooks：${JSON.stringify(h)} 必须是字符串`);
          continue;
        }
        const val = h.trim();
        if (!KNOWN_HOOKS.has(val)) {
          errors.push(`hooks：${JSON.stringify(h)} 不是已知事件`);
        }
      }
    }
  }

  if (raw.settings !== undefined && raw.settings !== null) {
    if (!Array.isArray(raw.settings)) {
      errors.push("settings：必须是数组");
    } else {
      const seenKeys = new Set();
      raw.settings.forEach((s, i) => {
        const prefix = `settings[${i}]`;
        if (!isPlainObject(s)) {
          errors.push(`${prefix}：必须是对象`);
          return;
        }
        if (s.key !== undefined && s.key !== null && typeof s.key !== "string") {
          errors.push(`${prefix}.key：必须是字符串`);
          return;
        }
        const key = typeof s.key === "string" ? s.key.trim() : "";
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

        if (s.title !== undefined && s.title !== null && typeof s.title !== "string") {
          errors.push(`${prefix}.title：必须是字符串`);
        }
        if (s.description !== undefined && s.description !== null && typeof s.description !== "string") {
          errors.push(`${prefix}.description：必须是字符串`);
        }

        if (typeof s.type !== "string") {
          errors.push(`${prefix}.type：必须是字符串`);
          return;
        }
        const typ = s.type.trim();
        if (!KNOWN_SETTING_TYPES.has(typ)) {
          errors.push(`${prefix}.type：${JSON.stringify(typ)} 不支持`);
          return;
        }

        const hasDefault = s.default !== undefined && s.default !== null;
        let effectiveDefault;
        if (!hasDefault) {
          effectiveDefault = typ === "bool" ? false : typ === "int" ? 0 : "";
        } else if (typ === "bool") {
          if (typeof s.default !== "boolean") {
            errors.push(`${prefix}.default：type 为 bool 时 default 必须是 true / false`);
            return;
          }
          effectiveDefault = s.default;
        } else if (typ === "int") {
          if (typeof s.default !== "number" || !Number.isInteger(s.default)) {
            errors.push(`${prefix}.default：type 为 int 时 default 必须是整数`);
            return;
          }
          effectiveDefault = s.default;
        } else {
          if (typeof s.default !== "string") {
            errors.push(`${prefix}.default：type 为 ${typ} 时 default 必须是字符串`);
            return;
          }
          effectiveDefault = s.default;
        }

        if (typ === "int") {
          const hasMin = s.min !== undefined && s.min !== null;
          const hasMax = s.max !== undefined && s.max !== null;
          if (hasMin && (typeof s.min !== "number" || !Number.isInteger(s.min))) {
            errors.push(`${prefix}.min：必须是整数`);
            return;
          }
          if (hasMax && (typeof s.max !== "number" || !Number.isInteger(s.max))) {
            errors.push(`${prefix}.max：必须是整数`);
            return;
          }
          if (hasMin && hasMax && s.min > s.max) {
            errors.push(`${prefix}：min ${s.min} 大于 max ${s.max}`);
            return;
          }
          if ((hasMin && effectiveDefault < s.min) || (hasMax && effectiveDefault > s.max)) {
            const minVal = hasMin ? s.min : 0;
            const maxVal = hasMax ? s.max : 0;
            errors.push(`${prefix}.default：${effectiveDefault} 不在 [${minVal}, ${maxVal}] 内`);
          }
        }
      });
    }
  }

  if (raw.settingsUI !== undefined && raw.settingsUI !== null) {
    if (!isPlainObject(raw.settingsUI)) {
      errors.push("settingsUI：必须是对象");
    } else {
      if (raw.settingsUI.title !== undefined && raw.settingsUI.title !== null && typeof raw.settingsUI.title !== "string") {
        errors.push("settingsUI.title：必须是字符串");
      }
      if (raw.settingsUI.icon !== undefined && raw.settingsUI.icon !== null && typeof raw.settingsUI.icon !== "string") {
        errors.push("settingsUI.icon：必须是字符串");
      }
      if (raw.settingsUI.inline !== undefined && raw.settingsUI.inline !== null && typeof raw.settingsUI.inline !== "boolean") {
        errors.push("settingsUI.inline：必须是布尔值");
      }
      if (raw.settingsUI.entries !== undefined && raw.settingsUI.entries !== null) {
        if (!Array.isArray(raw.settingsUI.entries)) {
          errors.push("settingsUI.entries：必须是字符串数组");
        } else {
          for (const slot of raw.settingsUI.entries) {
            if (typeof slot !== "string") {
              errors.push(`settingsUI.entries：${JSON.stringify(slot)} 必须是字符串`);
              continue;
            }
            const val = slot.trim();
            if (!KNOWN_ENTRY_SLOTS.has(val)) {
              errors.push(`settingsUI.entries：${JSON.stringify(slot)} 不是已知入口位置（settings、sidebar、topRight）`);
            }
          }
        }
      }
    }
  }

  if (raw.mention !== undefined && raw.mention !== null) {
    if (typeof raw.mention !== "boolean") {
      if (!isPlainObject(raw.mention)) {
        errors.push("mention：必须是布尔值（true/false）或配置对象");
      } else {
        if (raw.mention.enabled !== undefined && raw.mention.enabled !== null && typeof raw.mention.enabled !== "boolean") {
          errors.push("mention.enabled：必须是布尔值");
        }
        for (const f of ["name", "description", "icon", "prompt"]) {
          if (raw.mention[f] !== undefined && raw.mention[f] !== null && typeof raw.mention[f] !== "string") {
            errors.push(`mention.${f}：必须是字符串`);
          }
        }
        const mentionEnabled = raw.mention.enabled !== false;
        if (mentionEnabled && typeof raw.mention.name === "string" && raw.mention.name.trim() !== "") {
          const mName = raw.mention.name.trim();
          if (!NAME_RE.test(mName)) {
            errors.push(`mention.name：${JSON.stringify(mName)} 不合法`);
          }
        }
      }
    }
  }

  if (raw.mcpServers !== undefined && raw.mcpServers !== null) {
    if (!isPlainObject(raw.mcpServers)) {
      errors.push("mcpServers：必须是对象");
    } else {
      for (const [srvName, srv] of Object.entries(raw.mcpServers)) {
        const trimmedName = srvName.trim();
        if (!trimmedName) {
          errors.push("mcpServers：服务器名不能为空");
          continue;
        }
        const prefix = `mcpServers.${trimmedName}`;
        if (!isPlainObject(srv)) {
          errors.push(`${prefix}：必须是对象`);
          continue;
        }
        for (const f of ["transport", "type", "command", "url"]) {
          if (srv[f] !== undefined && srv[f] !== null && typeof srv[f] !== "string") {
            errors.push(`${prefix}.${f}：必须是字符串`);
          }
        }
        if (srv.enabled !== undefined && srv.enabled !== null && typeof srv.enabled !== "boolean") {
          errors.push(`${prefix}.enabled：必须是布尔值`);
        }
        if (srv.args !== undefined && srv.args !== null) {
          if (!Array.isArray(srv.args) || srv.args.some((a) => typeof a !== "string")) {
            errors.push(`${prefix}.args：必须是字符串数组`);
          }
        }
        for (const mapField of ["env", "headers"]) {
          if (srv[mapField] !== undefined && srv[mapField] !== null) {
            if (!isPlainObject(srv[mapField]) || Object.values(srv[mapField]).some((v) => typeof v !== "string")) {
              errors.push(`${prefix}.${mapField}：必须是字符串键值对象`);
            }
          }
        }
      }
    }
  }

  return {
    ok: errors.length === 0,
    dir,
    name,
    version,
    errors,
    warnings,
  };
}

// ---------------------------------------------------------------------------
// 脚手架生成
// ---------------------------------------------------------------------------

function normalizeUniqueWhitelist(input, fieldName, whitelist) {
  if (input === undefined || input === null) return [];
  if (!Array.isArray(input)) {
    throw new Error(`${fieldName} 必须是字符串数组`);
  }
  const seen = new Set();
  const out = [];
  for (const item of input) {
    if (typeof item !== "string") {
      throw new Error(`${fieldName} 包含非字符串项：${JSON.stringify(item)}`);
    }
    const val = item.trim();
    if (!whitelist.has(val)) {
      throw new Error(`${fieldName} 包含不支持的值：${JSON.stringify(item)}`);
    }
    if (!seen.has(val)) {
      seen.add(val);
      out.push(val);
    }
  }
  return out;
}

function scaffoldPlugin(args) {
  const name = String(args?.name || "").trim();
  if (!NAME_RE.test(name)) {
    throw new Error(`插件名 ${JSON.stringify(name)} 不合法，必须匹配 ${NAME_RE}`);
  }
  const version = String(args?.version || "0.1.0").trim() || "0.1.0";
  if (!isSafeVersion(version)) {
    throw new Error(`版本号 ${JSON.stringify(version)} 不合法，只能包含字母、数字与 . _ + - 且不能含 ..`);
  }
  const description = sanitizeSingleLine(args?.description, `${name} 插件`);
  const rawMode = args?.mode !== undefined && args?.mode !== null && String(args.mode).trim() !== ""
    ? args.mode
    : state.settings.defaultRuntime || "node";
  const mode = String(rawMode).trim().toLowerCase();
  if (!["declarative", "node", "exec"].includes(mode)) {
    throw new Error(`mode 只能是 declarative、node 或 exec，收到 ${JSON.stringify(rawMode)}`);
  }

  // 在落盘创建目录之前先完成全部参数预校验，防止留下残缺目录。
  const grants = normalizeUniqueWhitelist(args?.grants, "grants", KNOWN_GRANTS);
  const hooks = normalizeUniqueWhitelist(args?.hooks, "hooks", KNOWN_HOOKS);
  const entries = normalizeUniqueWhitelist(args?.entries, "entries", KNOWN_ENTRY_SLOTS);

  const dest = args?.targetDir
    ? resolveUserPath(args.targetDir)
    : path.join(defaultBaseDir(), name);
  if (path.basename(dest) !== name) {
    throw new Error(`目标目录名（${path.basename(dest)}）必须与插件名（${name}）一致`);
  }
  if (state.root && insideDir(canonicalPath(state.root), canonicalPath(dest))) {
    throw new Error(`不能把新插件创建在内置插件目录内：${dest}`);
  }
  if (fs.existsSync(dest)) {
    if (!fs.statSync(dest).isDirectory()) {
      throw new Error(`目标路径已存在且不是目录：${dest}`);
    }
    if (fs.readdirSync(dest).length > 0) {
      throw new Error(`目标目录已存在且非空：${dest}`);
    }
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
  if (grants.length > 0) manifest.grants = grants;
  if (hooks.length > 0) manifest.hooks = hooks;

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

  const quotedDesc = JSON.stringify(description);
  if (includeSkill) {
    writeFile(
      path.join("skills", name, "SKILL.md"),
      `---\nname: ${name}\ndescription: ${quotedDesc}\n---\n\n# ${name}\n\n在此编写该技能的使用说明与工作流步骤。\n`
    );
  }
  if (includeAgent) {
    const agentName = `${name}-agent`;
    writeFile(
      path.join("agents", `${agentName}.md`),
      `---\nname: ${agentName}\ndescription: ${quotedDesc}\ntype: general\n---\n\n你是 ${name} 专用子代理，请按插件规范完成任务。\n`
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
  const safeCommentDesc = sanitizeSingleLine(description, `${name} 插件`);
  return `#!/usr/bin/env node
"use strict";

// ${name} - ${safeCommentDesc}
// JAgent 插件进程模板（JSON-RPC 2.0 over stdio）。

const readline = require("node:readline");

let pluginSettings = {};
let workspace = "";
let nextReqID = 1;
const pending = new Map();

function send(obj, cb) {
  const line = JSON.stringify(obj) + "\\n";
  if (typeof cb === "function") process.stdout.write(line, cb);
  else process.stdout.write(line);
}

function callHost(method, params) {
  return new Promise((resolve, reject) => {
    const id = nextReqID++;
    const timer = setTimeout(() => {
      pending.delete(id);
      reject(new Error("宿主请求 " + method + " 超时"));
    }, 15000);
    if (typeof timer.unref === "function") timer.unref();
    pending.set(id, { resolve, reject, timer });
    send({ jsonrpc: "2.0", id, method, params: params || {} });
  });
}

const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
rl.on("close", () => {
  for (const [id, entry] of pending.entries()) {
    clearTimeout(entry.timer);
    pending.delete(id);
    entry.reject(new Error("宿主连接已关闭"));
  }
});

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
      clearTimeout(entry.timer);
      if (msg.error) entry.reject(new Error(msg.error.message || "host error"));
      else entry.resolve(msg.result);
    }
    return;
  }
  if (!msg.method) return;
  // 按 JSON-RPC 2.0 规范，通知（无 id）不得回复响应。
  if (msg.id === undefined || msg.id === null) return;

  const answer = (result, cb) => send({ jsonrpc: "2.0", id: msg.id, result }, cb);
  const fail = (code, message) => send({ jsonrpc: "2.0", id: msg.id, error: { code, message } });

  try {
    switch (msg.method) {
      case "lifecycle/activate":
        workspace = (msg.params && msg.params.workspace) || "";
        pluginSettings = (msg.params && msg.params.settings) || {};
        answer({ ok: true });
        break;
      case "lifecycle/deactivate":
        answer({ ok: true }, () => process.exit(0));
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
        const toolName = msg.params && msg.params.name;
        if (toolName !== "status") {
          answer({ isError: true, content: [{ type: "text", text: "未知工具：" + String(toolName || "") }] });
          break;
        }
        const ref = typeof pluginSettings.model === "string" ? pluginSettings.model : "";
        const resolved = await callHost("models/get", { ref });
        answer({
          content: [
            {
              type: "text",
              text: JSON.stringify({ plugin: "${name}", workspace, settings: pluginSettings, model: resolved }, null, 2),
            },
          ],
        });
        break;
      }
      case "hook/run":
        answer({ decision: "allow" });
        break;
      default:
        fail(-32601, "未知方法：" + msg.method);
    }
  } catch (err) {
    if (msg.method === "tools/call") {
      answer({ isError: true, content: [{ type: "text", text: err && err.message ? err.message : String(err) }] });
    } else {
      fail(-32603, err && err.message ? err.message : String(err));
    }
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
// 纯 Node.js .jat（标准 ZIP）打包器：零外部命令依赖，保留 POSIX 可执行位与体量上限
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

function toDosDateTime(date) {
  const d = date instanceof Date && !Number.isNaN(date.getTime()) ? date : new Date(1980, 0, 1);
  const year = d.getFullYear();
  if (year < 1980 || year > 2107) {
    return { dosTime: 0, dosDate: 0x0021 };
  }
  const dosTime =
    ((d.getHours() & 0x1f) << 11) |
    ((d.getMinutes() & 0x3f) << 5) |
    ((Math.floor(d.getSeconds() / 2)) & 0x1f);
  const dosDate =
    (((year - 1980) & 0x7f) << 9) |
    (((d.getMonth() + 1) & 0x0f) << 5) |
    (d.getDate() & 0x1f);
  return { dosTime, dosDate };
}

function collectPackFiles(rootDir) {
  const out = [];
  let totalBytes = 0;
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
        if (out.length + 1 > MAX_PACKAGE_FILES) {
          throw new Error(`插件文件数超过上限（${MAX_PACKAGE_FILES}）`);
        }
        if (st.size > MAX_SINGLE_FILE_BYTES) {
          throw new Error(`文件 ${JSON.stringify(rel)} 超过单文件大小上限（${MAX_SINGLE_FILE_BYTES >> 20} MiB）`);
        }
        totalBytes += st.size;
        if (totalBytes > MAX_PACKAGE_BYTES) {
          throw new Error(`插件总大小超过上限（${MAX_PACKAGE_BYTES >> 20} MiB）`);
        }
        out.push({ rel, full, mode: st.mode, size: st.size, mtime: st.mtime });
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
    const { dosTime, dosDate } = toDosDateTime(item.mtime);

    // Local file header (30 bytes + name)
    const lfh = Buffer.alloc(30);
    lfh.writeUInt32LE(0x04034b50, 0);
    lfh.writeUInt16LE(20, 4); // version needed
    lfh.writeUInt16LE(0x0800, 6); // UTF-8 flag
    lfh.writeUInt16LE(8, 8); // deflate
    lfh.writeUInt16LE(dosTime, 10);
    lfh.writeUInt16LE(dosDate, 12);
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
    cdh.writeUInt16LE(dosTime, 12);
    cdh.writeUInt16LE(dosDate, 14);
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
  if (!isSafeVersion(check.version)) {
    throw new Error(`插件版本号 ${JSON.stringify(check.version)} 包含非法路径字符，无法生成包文件名`);
  }
  let outPath = args?.outputPath ? resolveUserPath(args.outputPath) : "";
  if (!outPath) {
    const outBase = configuredOutputDir() || path.dirname(check.dir);
    outPath = path.join(outBase, `${check.name}-${check.version}.jat`);
    if (!insideDir(outBase, outPath) || path.dirname(outPath) !== path.resolve(outBase)) {
      throw new Error(`默认输出路径越界：${outPath}`);
    }
  } else if (!outPath.toLowerCase().endsWith(".jat")) {
    throw new Error("插件包文件名必须以 .jat 结尾");
  }
  if (insideDir(canonicalPath(check.dir), canonicalPath(outPath))) {
    throw new Error(`输出路径不能位于待打包插件目录内部：${outPath}`);
  }

  const files = collectPackFiles(check.dir);
  const zipData = buildZipBuffer(files);
  fs.mkdirSync(path.dirname(outPath), { recursive: true });
  const suffix = `${process.pid}-${Date.now()}-${Math.random().toString(16).slice(2, 8)}`;
  const tmpPath = `${outPath}.tmp-${suffix}`;
  try {
    fs.writeFileSync(tmpPath, zipData);
    fs.renameSync(tmpPath, outPath);
  } catch (err) {
    try {
      fs.unlinkSync(tmpPath);
    } catch {}
    throw err;
  }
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
rl.on("close", () => {
  failAllPendingHostReqs("宿主连接已关闭");
});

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
  // 按 JSON-RPC 2.0 规范，对无 id 的通知（如 notifications/cancelled）不得回复响应。
  if (msg.id === undefined || msg.id === null) return;

  try {
    switch (msg.method) {
      case "lifecycle/activate":
        state.hasWorkspaceParam = Boolean(msg.params && Object.prototype.hasOwnProperty.call(msg.params, "workspace"));
        state.workspace = (msg.params && typeof msg.params.workspace === "string" && msg.params.workspace) || "";
        state.root = (msg.params && typeof msg.params.root === "string" && msg.params.root) || "";
        state.settings = (msg.params && isPlainObject(msg.params.settings) && msg.params.settings) || {};
        state.settingsFile = (msg.params && typeof msg.params.settingsFile === "string" && msg.params.settingsFile) || "";
        sendResult(msg.id, { ok: true });
        break;
      case "lifecycle/deactivate":
        sendResult(msg.id, { ok: true }, () => process.exit(0));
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
