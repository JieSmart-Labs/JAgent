'use strict';

const fs = require('fs');
const path = require('path');
const vscode = require('vscode');
const { scanIconLines } = require('./lib/scan');
const {
  cacheDirFor,
  decodeIcon,
  findModule,
  writeIconAssets,
} = require('./lib/kubai');

const SHOW_GALLERY = 'kubaiIcons.showGallery';
const SHOW_CURRENT = 'kubaiIcons.showCurrent';
const RELOAD = 'kubaiIcons.reload';
const COPY_ICON = 'kubaiIcons.copy';

/** @type {vscode.ExtensionContext | undefined} */
let extensionContext;
/** @type {Map<string, {version: number, entries: any[]}>} */
const documentCache = new Map();
/** @type {Map<string, NodeJS.Timeout>} */
const pendingDecorate = new Map();
/** @type {Map<string, Promise<Runtime>>} */
const runtimePromises = new Map();
/** @type {Map<string, Runtime>} */
const runtimes = new Map();
const warned = new Set();
let decorationType;
let statusItem;
let lastClick = { key: '', at: 0 };

class Runtime {
  constructor(module, cacheDir) {
    this.module = module;
    this.cacheDir = cacheDir;
    this.metas = new Map();
    this.pending = new Map();
    this.unknown = new Set();
  }

  has(func) {
    return this.module.registry.has(func);
  }

  peek(func) {
    return this.metas.get(func);
  }

  async ensure(funcs) {
    const jobs = [];
    for (const func of new Set(funcs)) {
      if (this.metas.has(func) || this.unknown.has(func) || !this.has(func)) continue;
      let job = this.pending.get(func);
      if (!job) {
        job = Promise.resolve()
          .then(() => {
            const icon = decodeIcon(this.module, func);
            const files = writeIconAssets(icon, this.cacheDir);
            this.metas.set(func, { func, id: icon.id, files });
          })
          .catch((error) => {
            this.unknown.add(func);
            throw error;
          })
          .finally(() => this.pending.delete(func));
        this.pending.set(func, job);
      }
      jobs.push(job);
    }
    const results = await Promise.allSettled(jobs);
    const failure = results.find((result) => result.status === 'rejected');
    if (failure) throw failure.reason;
  }
}

function getConfig() {
  const cfg = vscode.workspace.getConfiguration('kubaiIcons');
  return {
    enabled: cfg.get('enabled', true),
    showUsages: cfg.get('showUsages', false),
    clickToPreview: cfg.get('clickToPreview', true),
  };
}

function findGoModDir(start) {
  let dir = start;
  for (;;) {
    if (fs.existsSync(path.join(dir, 'go.mod'))) return dir;
    const parent = path.dirname(dir);
    if (parent === dir) return start;
    dir = parent;
  }
}

function workspaceRootFor(document) {
  const folder = vscode.workspace.getWorkspaceFolder(document.uri);
  const start =
    document.uri.scheme === 'file' ? path.dirname(document.uri.fsPath) : folder?.uri.fsPath;
  if (!start) return process.cwd();
  const moduleRoot = findGoModDir(start);
  if (moduleRoot !== start || fs.existsSync(path.join(start, 'go.mod'))) return moduleRoot;
  return folder ? folder.uri.fsPath : moduleRoot;
}

function invalidateRuntime(root) {
  runtimePromises.delete(root);
  runtimes.delete(root);
  warned.delete(root);
}

function invalidateAll() {
  runtimePromises.clear();
  runtimes.clear();
  warned.clear();
}

function warnOnce(root, error) {
  if (warned.has(root)) return;
  warned.add(root);
  const message =
    error && error.message ? error.message : String(error || '未知错误');
  vscode.window
    .showWarningMessage(`Kubai Icons：${message}`, '重试')
    .then((choice) => {
      if (choice !== '重试') return;
      invalidateRuntime(root);
      refreshAll();
    });
}

function runtimeFor(root) {
  let promise = runtimePromises.get(root);
  if (promise) return promise;
  promise = findModule(root)
    .then((module) => {
      const runtime = new Runtime(
        module,
        cacheDirFor(extensionContext.globalStorageUri.fsPath, module),
      );
      runtimes.set(root, runtime);
      return runtime;
    })
    .catch((error) => {
      runtimePromises.delete(root);
      runtimes.delete(root);
      warnOnce(root, error);
      throw error;
    });
  runtimePromises.set(root, promise);
  return promise;
}

function scanForDocument(document) {
  const key = document.uri.toString();
  const cached = documentCache.get(key);
  if (cached && cached.version === document.version) return cached.entries;
  const entries = scanIconLines(document.getText(), {
    usages: getConfig().showUsages,
  });
  documentCache.set(key, { version: document.version, entries });
  return entries;
}

function resolveEntries(runtime, entries) {
  const icons = [];
  for (const entry of entries) {
    const meta = runtime.peek(entry.func);
    if (meta) icons.push({ ...entry, meta });
  }
  return icons;
}

function hoverFor(icon) {
  const markdown = new vscode.MarkdownString('', true);
  markdown.isTrusted = { enabledCommands: [COPY_ICON] };
  const base = icon.meta.files.dir.endsWith(path.sep)
    ? icon.meta.files.dir
    : `${icon.meta.files.dir}${path.sep}`;
  markdown.baseUri = vscode.Uri.file(base);
  const title = icon.key || `line.${icon.func}()`;
  markdown.appendMarkdown(
    icon.key
      ? `**${title}** · \`line.${icon.func}()\`\n\n`
      : `**${title}**\n\n`,
  );
  markdown.appendMarkdown(
    `![${icon.meta.id}](${path.basename(icon.meta.files.outline)})\n\n`,
  );
  markdown.appendMarkdown(
    `[复制 line.${icon.func}()](command:${COPY_ICON}?${encodeURIComponent(icon.func)})`,
  );
  return markdown;
}

function setDecorations(editor, icons) {
  const decorations = [];
  for (const icon of icons) {
    const line = icon.line - 1;
    if (line < 0 || line >= editor.document.lineCount) continue;
    const lineText = editor.document.lineAt(line).text;
    if (!lineText.trim()) continue;
    decorations.push({
      range: new vscode.Range(line, 0, line, Math.min(1, lineText.length)),
      hoverMessage: hoverFor(icon),
      renderOptions: {
        before: {
          contentIconPath: vscode.Uri.file(icon.meta.files.icon),
          width: '16px',
          height: '16px',
          margin: '0 6px 0 0',
        },
      },
    });
  }
  editor.setDecorations(decorationType, decorations);
}

async function applyDecorations(editor) {
  if (!decorationType) return;
  const cfg = getConfig();
  if (!cfg.enabled || !editor || editor.document.languageId !== 'go') {
    editor?.setDecorations(decorationType, []);
    return;
  }

  const entries = scanForDocument(editor.document);
  if (entries.length === 0) {
    editor.setDecorations(decorationType, []);
    return;
  }

  const root = workspaceRootFor(editor.document);
  let runtime;
  try {
    runtime = await runtimeFor(root);
  } catch {
    editor.setDecorations(decorationType, []);
    return;
  }

  setDecorations(editor, resolveEntries(runtime, entries));

  const missing = entries.filter(
    (entry) => runtime.has(entry.func) && !runtime.peek(entry.func),
  );
  if (missing.length === 0) return;
  runtime
    .ensure(missing.map((entry) => entry.func))
    .then(() => {
      for (const visible of vscode.window.visibleTextEditors) {
        if (visible.document === editor.document) applyDecorations(visible);
      }
      refreshStatus();
    })
    .catch((error) => warnOnce(root, error));
}

function scheduleDecorations(document) {
  const key = document.uri.toString();
  const previous = pendingDecorate.get(key);
  if (previous) clearTimeout(previous);
  const timer = setTimeout(() => {
    pendingDecorate.delete(key);
    for (const editor of vscode.window.visibleTextEditors) {
      if (editor.document === document) applyDecorations(editor);
    }
    refreshStatus();
  }, 120);
  pendingDecorate.set(key, timer);
}

function refreshStatus() {
  if (!statusItem) return;
  const cfg = getConfig();
  const editor = vscode.window.activeTextEditor;
  if (!cfg.enabled || !editor || editor.document.languageId !== 'go') {
    statusItem.hide();
    return;
  }
  const runtime = runtimes.get(workspaceRootFor(editor.document));
  const count = runtime
    ? resolveEntries(runtime, scanForDocument(editor.document)).length
    : 0;
  if (count > 0) {
    statusItem.text = `$(symbol-color) ${count} 图标`;
    statusItem.tooltip = 'Kubai Icons — 点击选择图标，在浮窗里查看大图';
    statusItem.show();
  } else {
    statusItem.hide();
  }
}

function refreshAll() {
  for (const editor of vscode.window.visibleTextEditors) applyDecorations(editor);
  refreshStatus();
}

function delay(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function showHoverAt(editor, line) {
  if (!editor) return;
  try {
    const position = new vscode.Position(line, 0);
    const range = new vscode.Range(position, position);
    editor.selection = new vscode.Selection(position, position);
    editor.revealRange(range, vscode.TextEditorRevealType.InCenterIfOutsideViewport);
    await delay(50);
    await vscode.commands.executeCommand('editor.action.showHover');
  } catch (error) {
    console.warn('[kubai-icons] 无法显示悬停浮窗', error);
  }
}

async function revealAndShowHover(document, icon) {
  const position = new vscode.Position(icon.line - 1, 0);
  const range = new vscode.Range(position, position);
  const editor = await vscode.window.showTextDocument(document, {
    selection: range,
    preserveFocus: false,
  });
  editor.revealRange(range, vscode.TextEditorRevealType.InCenterIfOutsideViewport);
  await applyDecorations(editor);
  await showHoverAt(editor, icon.line - 1);
}

async function showGallery() {
  const editor = vscode.window.activeTextEditor;
  if (!editor || editor.document.languageId !== 'go') {
    vscode.window.showInformationMessage('Kubai Icons：请先打开一个 Go 文件。');
    return;
  }
  const document = editor.document;
  const entries = scanForDocument(document);
  if (entries.length === 0) {
    vscode.window.showInformationMessage(
      'Kubai Icons：当前文件没有 line 图标。',
    );
    return;
  }

  const root = workspaceRootFor(document);
  let runtime;
  try {
    runtime = await runtimeFor(root);
  } catch {
    return;
  }

  try {
    await runtime.ensure(entries.map((entry) => entry.func));
  } catch (error) {
    warnOnce(root, error);
  }
  const icons = resolveEntries(runtime, entries);
  if (icons.length === 0) {
    vscode.window.showInformationMessage(
      'Kubai Icons：当前文件没有可读取的 line 图标。',
    );
    return;
  }
  await applyDecorations(editor);

  const items = icons.map((icon) => ({
    label: icon.key || `line.${icon.func}()`,
    description: `${icon.meta.id} · line.${icon.func}()`,
    iconPath: vscode.Uri.file(icon.meta.files.icon),
    icon,
  }));
  const picked = await vscode.window.showQuickPick(items, {
    title: 'Kubai Icons',
    placeHolder: '选择要查看的图标，回车在浮窗里看大图',
    matchOnDescription: true,
  });
  if (!picked) return;
  await revealAndShowHover(document, picked.icon);
}

async function showCurrent() {
  const editor = vscode.window.activeTextEditor;
  if (!editor) return;
  const line = editor.selection.active.line;
  const entry = scanForDocument(editor.document).find(
    (item) => item.line === line + 1,
  );
  if (!entry) {
    vscode.window.showInformationMessage('Kubai Icons：当前行没有 line 图标。');
    return;
  }
  const root = workspaceRootFor(editor.document);
  let runtime;
  try {
    runtime = await runtimeFor(root);
  } catch {
    return;
  }
  try {
    await runtime.ensure([entry.func]);
  } catch (error) {
    warnOnce(root, error);
  }
  if (!runtime.peek(entry.func)) {
    vscode.window.showInformationMessage(
      `Kubai Icons：图标库里没有 ${entry.func}()。`,
    );
    return;
  }
  await applyDecorations(editor);
  showHoverAt(editor, line);
}

async function copyIcon(func) {
  const name = typeof func === 'string' ? func : '';
  if (!/^[A-Za-z_]\w*$/.test(name)) return;
  await vscode.env.clipboard.writeText(`line.${name}()`);
  vscode.window.setStatusBarMessage(`已复制 line.${name}()`, 2500);
}

function handleSelectionChange(event) {
  const cfg = getConfig();
  if (!cfg.enabled || !cfg.clickToPreview) return;
  if (event.kind !== vscode.TextEditorSelectionChangeKind.Mouse) return;
  const editor = event.textEditor;
  if (!editor || editor.document.languageId !== 'go') return;
  if (event.selections.length !== 1) return;
  const selection = event.selections[0];
  if (!selection.isEmpty || selection.active.character !== 0) return;

  const lineNumber = selection.active.line + 1;
  const entry = scanForDocument(editor.document).find(
    (item) => item.line === lineNumber,
  );
  if (!entry) return;

  const runtime = runtimes.get(workspaceRootFor(editor.document));
  if (!runtime || !runtime.peek(entry.func)) return;

  // 图标是行内装饰，它占据的是第 0 列之前的位置。点击图标会得到第 0 列的
  // 空光标；缩进行和 IconXxx 定义行除此之外很难在第 0 列被点到，因此误触很少。
  const lineText = editor.document.lineAt(selection.active.line).text;
  const isDefinition = Boolean(entry.key && /^Icon[A-Z]/.test(entry.key));
  if (!/^\s/.test(lineText) && !isDefinition) return;

  const clickKey = `${entry.func}:${lineNumber}`;
  const now = Date.now();
  if (lastClick.key === clickKey && now - lastClick.at < 700) return;
  lastClick = { key: clickKey, at: now };
  showHoverAt(editor, selection.active.line);
}

function activate(context) {
  extensionContext = context;

  decorationType = vscode.window.createTextEditorDecorationType({
    rangeBehavior: vscode.DecorationRangeBehavior.ClosedClosed,
  });

  statusItem = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Right, 90);
  statusItem.command = SHOW_GALLERY;

  context.subscriptions.push(
    decorationType,
    statusItem,
    vscode.commands.registerCommand(SHOW_GALLERY, showGallery),
    vscode.commands.registerCommand(SHOW_CURRENT, showCurrent),
    vscode.commands.registerCommand(RELOAD, () => {
      invalidateAll();
      documentCache.clear();
      refreshAll();
    }),
    vscode.commands.registerCommand(COPY_ICON, copyIcon),
    vscode.window.onDidChangeActiveTextEditor((editor) => {
      if (editor) applyDecorations(editor);
      refreshStatus();
    }),
    vscode.window.onDidChangeVisibleTextEditors(refreshAll),
    vscode.window.onDidChangeTextEditorSelection(handleSelectionChange),
    vscode.workspace.onDidChangeTextDocument((event) => {
      documentCache.delete(event.document.uri.toString());
      if (path.basename(event.document.fileName) === 'go.mod') {
        invalidateRuntime(path.dirname(event.document.uri.fsPath));
        refreshAll();
        return;
      }
      scheduleDecorations(event.document);
    }),
    vscode.workspace.onDidCloseTextDocument((document) => {
      documentCache.delete(document.uri.toString());
      const timer = pendingDecorate.get(document.uri.toString());
      if (timer) clearTimeout(timer);
      pendingDecorate.delete(document.uri.toString());
    }),
    vscode.workspace.onDidChangeConfiguration((event) => {
      if (!event.affectsConfiguration('kubaiIcons')) return;
      documentCache.clear();
      refreshAll();
    }),
  );

  refreshAll();
}

function deactivate() {
  for (const timer of pendingDecorate.values()) clearTimeout(timer);
  pendingDecorate.clear();
  documentCache.clear();
  runtimePromises.clear();
  runtimes.clear();
}

module.exports = { activate, deactivate };
