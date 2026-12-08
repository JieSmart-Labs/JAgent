---
name: mygo
description: >-
  Bundled MyGo (egoist/mygo) documentation — build desktop apps in Go with a native GPU-drawn UI (package ui) or web frontends in the system webview (WKWebView / WebKitGTK / WebView2). Use this whenever the user asks about MyGo: creating projects (mygo init, env checks, install vs online, templates), getting started, mygo.config.ts, the mygo CLI, windows/menus/documents/i18n/desktop APIs, Go-to-TypeScript service bindings, official plugins (fetch, WebSocket, SQLite, watch, updater, terminal, glass, game, loading, SF Symbols, automation, permission flow, render), native modules, iOS/Android, packaging/signing/distribution, auto-updates, or GitHub Actions. Also use it when evaluating or comparing Go desktop stacks (vs Flutter, Electron, Tauri) or when MyGo code/configuration is being written or debugged. The full upstream docs are downloaded verbatim under references/, alongside a curated pitfalls list distilled from upstream issues. Use it for troubleshooting MyGo errors and platform quirks too.
---

# MyGo documentation

This skill is a verbatim snapshot of the official MyGo docs:
<https://github.com/egoist/mygo/tree/main/docs> (branch `main`, downloaded
2026-12-02). 127 Markdown files keep their original structure, so relative
links between pages still work.

MyGo builds desktop apps in Go. Each window shows either:

- **A web page** in the OS webview (WKWebView on macOS, WebKitGTK on Linux,
  WebView2 on Windows), written in HTML/CSS/JS with any tooling. It calls Go
  through `mygo.Bind` plus a TypeScript client generated from the Go structs
  and method docs.
- **Native UI** drawn by MyGo on the GPU (Metal / Direct3D 11 / OpenGL),
  written in Go alone with package `ui` — no HTML, no JS, no webview. A view
  is a Go function of the app state, evaluated every frame.

One app can mix both kinds of windows; it is a single Go program of a few
megabytes. No cgo, so no C toolchain is needed to compile.

## How to use this skill

- `references/` mirrors the upstream `docs/` directory. Read only the page(s)
  a question needs; don't dump whole files into the answer.
- `references/README.md` is the official index if the map below doesn't cover
  the topic.
- **For troubleshooting** — an error message, a platform that misbehaves, a
  build that silently drops files — read `pitfalls.md` first. It is a dated,
  curated digest of upstream issues with symptom, cause, fix status and issue
  numbers, not part of the upstream docs.
- **`references/architecture.md` is ~544 KB.** Grep it first
  (`rg -n '^#+ |keyword' references/architecture.md`) and read only the
  matching sections.
- Docs reference upstream `examples/` and source files that are not bundled.
  If needed, fetch them from `raw.githubusercontent.com/egoist/mygo/main/...`.
- If the docs may be stale relative to upstream, say so. Refresh everything
  with `scripts/refresh.sh`, or fetch a single page from the raw URL above.
- Answer in the language the user wrote in (Chinese for this user).

## Creating a project: use the CLI

When the user wants a new MyGo app, create it with `mygo init` instead of
hand-writing the scaffold (module, config, icon, TypeScript client, and the
bundled `mygo-maintenance` skill). `mygo init` needs a new or empty directory.

1. **Ask once, before creating.** If not already clear, ask in one message:
   - the target directory, and the app name / Go module path if they should
     differ from the directory name;
   - the template: `web` (default) or `native`;
   - how to run the CLI: **online** (nothing installed) or **installed**.
   Explain the template choice in one line: `web` is a TypeScript + Vite
   frontend in the system webview (rich documents, existing web code, anything
   browser-only); `native` is Go-only UI drawn by MyGo (tools, settings,
   inspectors, instant startup, low memory, no Bun).
2. **Check the environment before creating.**
   - `go version` must be 1.27 or newer.
   - Run the doctor: `mygo doctor` if `mygo` is on `PATH`; otherwise
     `bunx mygo-cli doctor` (or `npx mygo-cli doctor`) when using the npm
     route; otherwise `go run github.com/egoist/mygo/cmd/mygo@latest doctor`.
   - `web` template: Bun installed; on Linux GTK 3 + WebKitGTK 4.1; on
     Windows the WebView2 Runtime (Windows 11 includes it).
   - `native` template: Go alone; no Bun or webview, GTK 3 only on Linux.
   - Report anything missing and wait for the user before creating if a
     required tool is absent.
3. **Run `init` in the chosen form.**
   ```sh
   # Online, nothing installed (always latest; downloads each run)
   go run github.com/egoist/mygo/cmd/mygo@latest init [-template native] [-name NAME] [-module PATH] DIR

   # Installed once, then reusable on PATH
   go install github.com/egoist/mygo/cmd/mygo@latest
   mygo init [-template native] [-name NAME] [-module PATH] DIR

   # Web projects only: the npm package, without Go installing anything
   bunx mygo-cli init DIR        # or: npx mygo-cli init DIR
   ```
   The `native` template writes the CLI into `go.mod` as a tool, so later
   commands are `go tool mygo dev|build` and `go get -tool
   github.com/egoist/mygo/cmd/mygo@latest` updates it. The `web` template
   installs dependencies with Bun and generates `src/mygo.ts`.
4. **After creation**, confirm the generated tree, then start development:
   - `web`: `cd DIR && bun run dev`
   - `native`: `cd DIR && go tool mygo dev`
   - `mygo install-skills` refreshes the bundled agent skills in an existing
     project (it overwrites their bundled files, including local edits).

## Where to look

| Question | Read |
|---|---|
| Troubleshooting: known pitfalls, platform limits, puzzling errors | `pitfalls.md` first, then the topic page |
| Install tools, create/first app, dev loop, project layout | "Creating a project" above; `references/getting-started.md`, `references/cli.md` |
| `mygo.config.ts` / `mygo.json` options | `references/configuration.md` |
| Window creation, events, navigation, downloads, permissions, printing | `references/windows.md` |
| App lifecycle, quitting, single instance, deep links, recent files, cookies/sessions, Linux webview drawing | `references/app.md` |
| Native UI: views, layout, input, navigation, accessibility | `references/ui/README.md` then the relevant `references/ui/*.md` |
| Native UI styling, motion, rendering, performance, RTL | `references/ui/styling.md`, `ui/motion.md`, `ui/rendering.md`, `ui/performance.md`, `ui/right-to-left.md` |
| A specific native control (button, table, dialog, tree, markdown, ...) | `references/ui/<control>.md`; full list in `ui/README.md` |
| Frontend loading, dev vs builds, custom protocols, title bars, dropped files | `references/frontend.md` |
| Calling Go from the frontend, services, channels, typed events, generated TS client | `references/bindings.md` |
| Plugins: what they are, official set, writing one | `references/plugins.md` |
| Fetch / WebSocket / SQLite / file watching | `references/plugins/fetch.md`, `plugins/websocket.md`, `plugins/sqlite.md`, `plugins/watch.md` |
| Auto-updates (Sparkle-style window, signed updates, S3/GitHub/server) | `references/updates.md`, `references/plugins/updater.md` |
| Terminal view, Liquid Glass, game loop, loading indicators, SF Symbols, video render, permissions | `references/plugins/terminal.md`, `plugins/glass.md`, `plugins/game.md`, `plugins/loading.md`, `plugins/sfsymbols.md`, `plugins/render.md`, `plugins/permissionflow.md` |
| Driving/testing a running app from another process | `references/plugins/automation.md`, `references/ui/testing.md` |
| Menus, tray, keyboard shortcuts, Dock menu | `references/menus.md` |
| Document-based apps (one window per file, autosave, crash recovery) | `references/documents.md` |
| i18n, ICU catalogs, typed message functions, pseudo locales | `references/i18n.md` |
| Dialogs, notifications, clipboard, shell, displays, dark mode, power, secrets, global shortcuts | `references/native.md` |
| Clipboard and drag data formats | `references/data-transfer.md` |
| Audio: sound effects, streamed music, mixing | `references/audio.md` |
| Spotlight/Raycast-style launcher apps | `references/launchers.md` |
| Go interfaces implemented in Swift/Kotlin/Rust/Zig (experimental) | `references/native-modules.md` |
| iOS/Android: setup, simulators, device APIs, publishing | `references/mobile/README.md`, `mobile/building.md`, `mobile/interface.md`, `mobile/plugins.md` |
| Packaging, signing, installers, disk images (macOS/Windows/Linux) | `references/distribution.md` |
| CI that builds/signs/notarizes/publishes on tag | `references/github-actions.md` |
| Internals, platform differences, contributor guide | `references/architecture.md` (grep first) |
| CLI commands and flags | `references/cli.md` |

## Native UI components

`references/ui/` has ~90 pages. Guides: `views.md`, `layout.md`, `input.md`,
`navigation.md`, `accessibility.md`, `styling.md`, `motion.md`, `transitions.md`,
`rendering.md`, `performance.md`, `drawing.md`, `shaders.md`, `custom-widgets.md`,
`testing.md`, `migration.md`.

Common controls: `button.md`, `text-input.md`, `input.md`, `select.md`,
`combobox.md`, `checkbox.md`, `switch.md`, `radio.md`, `slider.md`,
`range-slider.md`, `segmented.md`, `table.md`, `tree.md`, `list.md`,
`grid-view.md`, `dialog.md`, `alert-dialog.md`, `popover.md`, `tooltip.md`,
`context-menu.md`, `toast.md`, `sidebar.md`, `split.md`, `tabs.md`,
`markdown.md`, `code-editor.md`, `rich-text-editor.md`, `web-view.md`,
`video.md`, `image.md`, `icon.md`, `chart.md`, `command-palette.md`.

## Key facts

- Requirements: Go 1.27+; Bun only for projects with a web frontend.
- Platforms: macOS 12+; Linux x64/arm64 (GTK 3, plus WebKitGTK 4.1 only for
  web pages); Windows 10/11 x64/arm64 (WebView2 runtime only for web pages).
- `mygo.WebViewAvailable()` reports whether the machine has a webview, even
  before `App.Run`, so an app can fall back to native UI windows.
- A native-UI-only app needs neither WebKitGTK nor WebView2.
- Tray icons on Linux also need `libayatana-appindicator3`.
- `mygo doctor` checks the development machine.

## Refreshing the snapshot

`scripts/refresh.sh` re-downloads the upstream `docs/` tarball and replaces
`references/` wholesale (stale pages are removed). `pitfalls.md` lives outside
`references/` and is preserved. Run the script only when the user wants current
docs; otherwise treat the snapshot as authoritative and flag possible drift.
