# MyGo 踩坑记录（提炼自上游 issues）

从 <https://github.com/egoist/mygo/issues> 提炼的真实问题，快照于
**2026-12-02**（对应 v0.10.x / v0.11.0 附近）。当时仓库共 687 条 issue
（99 open / 588 closed），这里筛出与使用者关系最大的约 30 条并细读了正文
与维护者回复。`#编号` 若是 issue，拼成
`https://github.com/egoist/mygo/issues/编号`；若是修复 PR，拼成
`https://github.com/egoist/mygo/pull/编号`。每条都标了状态：

- **已修复**：修复已合入 main，升级即可；旧版本仍会踩到。
- **仍存在**：issue 开放中，只能规避或等待。
- **平台限制**：设计如此，官方文档已说明。

上游修得很快，遇到问题先确认 `mygo` 版本、Go 版本和目标平台，再看
对应 issue 是否已关闭。

## 环境与工具链

### Linux 的 GTK 版本是硬约束，3.18 启动即 panic
**状态**：仍存在（#2575，open，2026-11-30）

**症状**：原生 UI 应用在 GTK 3.18 的系统（如 Kylin V10）启动即
`panic: mygo: missing symbol gdk_display_get_n_monitors`；GTK 3.22 能启动，
但第一次打开 flyout 时 panic（`gdk_window_move_to_rect` 是 GTK 3.24 才有的符号）。

**原因**：Linux 后端用 `mustBind` 绑定 GdkMonitor（3.22）、GdkSeat（3.20）
和 flyout 用的 3.24 符号，缺符号直接 panic。glibc 不是约束——`CGO_ENABLED=0`
的二进制没有 glibc 版本要求；GTK 才是。

**做法**：把 GTK 3.24+ 作为实际最低要求，并在目标发行版上验证 flyout；
原生 UI 不需要 WebKitGTK。

### Android 构建对 JDK 版本敏感
**状态**：已修复（#1984、#2064；#2066，2026-11-19 合入）

**症状**：机器上只有 JDK 21/25 时，`mygo build -platform android` 报
`Cannot find a Java installation ... matching: {languageVersion=17 ...}`，
或 Gradle 8.14.3 的 Kotlin 解析不了 JDK 25 的版本串。`mygo doctor` 却显示
JDK 正常（旧版接受 17+，构建却写死 17）。

**做法**：升级到含 #2066 的版本（支持 JDK 17–25）；旧版本需安装 JDK 17。
不要只信 `mygo doctor`。

### Windows 上 Android 构建缺 `gradlew.bat`
**状态**：已修复（#1983；#2065，2026-11-19 合入）

**症状**：v0.10.0 及更早在 Windows 构建 Android 时，
`fork/exec ...\.mygo\android\gradlew.bat: The system cannot find the file specified`。

**做法**：升级；旧版本可把 Gradle 8.14.3 的 stock `gradlew.bat` 复制进
`.mygo/android/`，后续构建不再报错。

### 通过 npm 安装的 bun 会让配置解析失败
**状态**：旧版本问题（#154，v0.3.3）

**症状**：`mygo dev` 报 `mygo: mygo.config.ts: unexpected end of JSON input`，
`mygo doctor` 一切正常；把 bun 改成官方脚本安装后恢复。

**做法**：用 bun 官方安装器，不要用 `npm i -g bun`。

### Go 1.27 上 `mygo vet` 报 missing compiled export
**状态**：仍存在（#2673，open，2026-12-02）

**症状**：`go tool mygo vet .` 直接报
`could not import github.com/egoist/mygo/ui (missing compiled export ...)`，
但 `go vet ./...` 通过、`go list -export` 也能拿到导出文件。

**原因**：Go 1.27 的 `go list -deps -json ./...` 在多包模式下会给依赖的
`ImportPath` 加 ` [main]` 后缀，vet 的导出表按原始路径查找，查不到。

**做法**：暂时用 `go vet ./...` 代替 `mygo vet`，或等修复。

## 窗口与原生 UI

### `WindowOptions` 里 X=0、Y=0 表示“居中”，不是左上角
**状态**：已修复（新增 `Position`，#2186，2026-11-25 合入）

**症状**：想让窗口出现在工作区 (0,0)，结果总是居中；计算位置恰好落到
0,0 时尤其意外。

**原因**：`platformOptions` 用 `Center: o.X == 0 && o.Y == 0` 判断。

**做法**：新版用 `Position *Point`：nil 保持居中，非 nil 按给定坐标，
0,0 也照做（此时 `X`/`Y` 被忽略）。旧版 workaround：
`Hidden: true` → `SetPosition(0,0)` → `Show()`。

### `Element.Key` 必须在构造/Children 之前给
**状态**：规则仍成立（#1992；#1993 已合入，2026-11-18）

**症状**：`.Key(...)` 在 `Children(...)` 或状态读取之后调用时，内置控件
（Checkbox、TextInput 等）panic
`ui: Key on a Checkbox, whose state was initialized: use Context.Key before construction`；
自定义控件（`ButtonBase`、`Box`、`Row`、`Column`）曾静默丢点击、每帧关闭
`Local` closer、子元素 ID 冲突。

**做法**：把 key 作为构造参数传入——`ui.Button(c.Key("save"), "Save")`，
不要先构造再链式 `.Key()`。

### Windows 上 `Page.LoadHTML(html, "about:blank")` 是白屏
**状态**：旧版本（#1029，v0.7.4 复现，issue 已关闭）

**症状**：WebView2 里显式传 `"about:blank"` 作为 baseURL，页面空白；
macOS 同代码正常。传空字符串 baseURL 则正常渲染。

**做法**：baseURL 传 `""`；若必须用 `about:blank`，先在目标版本上验证。

### 焦点在 Selectable 文本上时，窗口级 Cmd+C 快捷键不触发
**状态**：已修复（#2244；#2245，2026-11-23 合入）

**症状**：`Selectable()` 容器获得焦点但无选区（只有光标）时，Cmd+C 和
Edit › Copy 被文本选择逻辑吞掉：复制没内容，窗口注册的
`c.Shortcut(ui.Cmd, ui.KeyC)` 也不触发。旧版本需换快捷键或先取消焦点。

### macOS Character Viewer 选 emoji 插不进去
**状态**：已修复（#2169；#2170，2026-11-21 合入）

**症状**：使用自定义 `TextInputClient` / `HandleTextInput`（richtext、editor、
自绘输入框）时，从系统 Emoji & Symbols 面板点选表情无反应；普通输入框正常。

**原因**：打开面板时窗口 resign key，`SurfaceBlur` 把 TextInput 置为 inactive，
AppKit 随后的 `insertText:` 找不到 client。

**做法**：升级。

### 窗口装饰的平台差异（Linux 标题栏、Windows 无边框最小尺寸）
**状态**：均已修复（#2189、#2154、#2573，2026-11-21 至 11-30 合入）

- Linux 隐藏标题栏：GTK 空标题会多预留空间，`TitleBar().Right` 为 90px
  按钮留出 207px，现已降到 138px（#2188/#2189）。
- KDE Plasma Wayland：`TitleBarHidden` 下 KWin 仍画自己的标题栏盖在页面上，
  `Theme.WindowButtons()` 返回空；已在 KWin 环境改为 GTK 按钮，不影响
  Sway/Mutter（#2153/#2154）。
- Windows：`Frameless + DisableShadow` 的窗口无法小于 136×39（panel 为 32×39
  且带圆角框），现已修复（#2571/#2573）。

**做法**：升级；旧版本避免这些组合或按平台留出额外空间。

### Windows WebView2 的表单历史默认关闭
**状态**：已修复（#2407，文档已写明）

**症状**：旧版本里 WebView2 会保存输入值并在下次聚焦时弹建议列表，
页面上的 `autocomplete="off"` 挡不住；macOS/Linux 的 webview 不保留表单历史。

**做法**：新版在 `setUp` 里关闭 `ICoreWebView2Settings4.IsGeneralAutofillEnabled`；
旧版本没有公开 API 可关，只能升级。WebView2 Runtime 早于 1.0.902.49 时该设置不可用。

## Web 前端与协议

### 自定义 scheme 不能播放音视频（平台限制）
**状态**：平台限制（#161，文档已说明）

**症状**：`<video src="media://localhost/file.mp4">` 报
`MEDIA_ERR_SRC_NOT_SUPPORTED`（code=4），`mygo.Protocol` 的 handler 根本没被调用；
同一个文件走 `http://127.0.0.1:PORT` 正常。WebKitGTK 的播放器在另一个进程，
WKWebView 的 scheme handler 同样拦不到媒体请求。

**做法**：用回环 HTTP 服务器 + `mygo.FileServer` 提供媒体（见
`references/frontend.md` 自定义协议一节）。Windows 上注意
`http://<scheme>.localhost` 的额外限制。

### Protocol handler 里 `ContentLength` 为 0，ReverseProxy 会丢 body
**状态**：已修复（#2181，2026-11-21 合入）

**症状**：旧版本中 `mygo.Protocol.Handle` 收到的 POST 请求 body 可读，但
`r.ContentLength == 0`；`httputil.ReverseProxy` 据此转发空 body。

**做法**：升级；旧版本可手动把 `r.ContentLength` 设为 `-1`（未知长度）或先
`io.ReadAll` 再转发。

### Android 默认禁止明文 HTTP 到 localhost
**状态**：仍存在（#2165，open，2026-11-21）

**症状**：页面里 `<video src="http://localhost:PORT/...">` 在 Android 上
`ERR_CLEARTEXT_NOT_PERMITTED`；`mygo.json` 没有 network security 配置项，
插件也改不了 `<application>` 的该属性。macOS/Windows/Linux 正常。

**做法**：优先用 `mygo.Protocol.Handle` 提供媒体——同源、无端口和 token；
Android 上 `<video>` 的 Range 处理已由 #2166 修复。确实需要回环 HTTP 时，
目前没有官方开关，需关注 #2165。

## 打包、签名与更新

### 项目路径含空格会让 `mygo build` 静默漏掉原生模块
**状态**：仍存在（#2636，open，2026-12-01）

**症状**：项目路径含空格（如 `~/Desktop/My Projects/app`）时构建“成功”，
但 app bundle 里没有原生模块库，启动报
`native: ffi: libEngine.dylib is missing from the app: build it with mygo build`；
`mygo native check`、`go test`、`go run` 都正常，构建输出也没有任何提示。

**原因**：`go list` 输出按行分割时用了 `strings.Fields`，把路径里的空格也
当分隔符；影响 native modules，也可能影响 i18n 的 compiledDirs。

**做法**：修复前把项目放在不含空格的路径下。

### macOS 26.7.1 上 DMG 的 HFS+ 创建失败
**状态**：已修复（#1353，2026-11-06 合入）

**症状**：编译、签名都成功，最后 DMG 步骤失败：
`hdiutil: create failed - no mountable file systems`（或 `Device not configured`）；
同样命令换 `-fs APFS` 正常。

**做法**：新版先试 HFS+，失败自动回退 APFS；旧版升级或手动改参数。

### `Contents/Frameworks` 下的嵌套代码不会被签名
**状态**：仍存在（#2549，open，2026-11-29）

**症状**：app bundle 里嵌入 framework 或 dylib（如 Swift 原生模块）时，
`signNestedCode` 只遍历 `Contents/Resources`，`Contents/Frameworks` 里的代码
漏签，公证/启动可能失败。

**做法**：修复前在打包流程里自行从内到外签名；不要用 `--deep` 重签，
它会把主 app 的 entitlements 套到嵌套代码上。

### Mac App Store 目前不可用：后端含私有 API
**状态**：仍存在（#2216，open，2026-11-22）

**症状**：darwin 后端引用了一批 WebKit/AppKit 私有 selector（`_setUsesPageCache:`、
`_inspector`、`_setWindowOcclusionDetectionEnabled:` 等），即使功能未启用，
字符串仍会链进二进制；App Review 按 2.5.1 扫描会拒。

**做法**：官方尚无 appstore build tag；需要上架只能等支持或自行裁剪后端。

### Updater 的两个边界情况
**状态**：均已修复（#1529 → #1531，2026-11-09；#300 → #302，2026-10-13）

- **Windows 盘根目录**：app 位于 `D:\MyApp.exe`（或共享根）时，
  `Update.Install` 报 `mkdir temp .\.update-: pattern contains path separator`；
  `Updater.Enabled()` 仍为 true，只有安装失败。
- **首次 delta 更新**：带公证、从 `.dmg` 安装的 app，第一次增量更新因
  `Contents/CodeResources` 的 staple 差异失败并回退全量下载；后续更新正常。

**做法**：升级到含修复的版本；仍要关注首次更新是否走了全量。

## 移动端

### Android 主题切换在旧系统上无效 / 新系统上状态不一致
**状态**：#2345 已修复（#2347，2026-11-25）；#2359 仍存在（#2361 open）

- Android 11 及以下：`Theme.SetSource(ThemeDark/ThemeLight)` 无效果，
  `Source()` 却返回设置值，`IsDark()` 仍是系统值；minSdk 26，覆盖 Android 8–11。
  已修复。
- Android 12+：强制外观会跨退出、跨重启保留，但 `Theme.Source()` 下次启动返回
  `System`；界面上选 “System” 没反应，要先切别的再切回来。修复 PR #2361 仍未合入。

**做法**：升级；Android 12+ 的主题状态问题需关注 #2359 / #2361。

### iOS 模拟器在 Intel Mac 上装不上
**状态**：已修复（#2422；#2425，2026-11-27 合入；sqlite 插件仍有缺口）

**症状**：旧版 `mygo build -platform ios/simulator` 一律产出 arm64 app，
Intel Mac 的模拟器（x86_64）`xcrun simctl install` 拒绝安装；真机构建保持
arm64 是预期行为。

**做法**：升级后模拟器构建跟随宿主架构（Intel 用 x86_64，Apple Silicon 用
arm64，Rosetta 下也正确）。遗留缺口：sqlite 插件预编译的
`CSQLite.xcframework` 只有 arm64 simulator slice，用到 sqlite 的 app 在
Intel 模拟器仍无法链接，需要真机或 Apple Silicon。

### iOS 外接硬件键盘的坑
**状态**：均已修复（#2073 → #2074、#2075 → #2076，2026-11-19 合入）

- 真机上外接 Magic Keyboard 时，字母键无法输入到原生 UI 文本框（方向键、
  Enter、退格正常；屏幕键盘正常）。
- `ui.Cmd` 在 `GOOS=ios` 下等于 `Ctrl`（只有 `darwin` 才是 `Super`），
  而 iOS 宿主把 ⌘ 作为 Super 发送，导致 ⌘A/⌘C/⌘V 等快捷键全部失效；
  受影响的还有按词移动、选区扩展等一批 `runtime.GOOS == "darwin"` 判断。

**做法**：升级；自己写平台判断时记住 iOS 的 `GOOS` 是 `ios`，不是 `darwin`。

## 语义与文档

### `App.Locale` 在 0.5.0 后不再是“系统语言”
**状态**：语义已变更（#450，文档已补）

**症状**：旧版返回用户偏好的系统语言；0.5.0 起返回 app 支持语言中的最佳匹配
（`SetLanguages` → catalogs → 默认 `"en"`）。自己做翻译、没有 catalogs 的 app
升级后所有用户静默变英文。

**做法**：需要系统语言时用 `App.PreferredLanguages()`；`App.Locale()` 只表示
app 实际展示的语言。

## 遇到问题时的排查顺序

1. 确认 `mygo` 版本、Go 版本、目标平台；能升级先升级（多数条目已修复）。
2. Linux：确认 GTK 版本（建议 3.24+）；Android：确认 JDK 与 `gradlew.bat`。
3. 构建成功但运行缺文件：检查项目路径是否有空格、原生模块/资源是否打进包。
4. Webview 相关：确认是否走了自定义 scheme（媒体必须用回环 HTTP）。
5. 再按错误串在上游 issues 搜索；本文件标注的 issue 编号可直接打开。
