package app

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"jagent/internal/appearance"
	"jagent/internal/asr"
	"jagent/internal/im"
	"jagent/internal/plugins"
	"jagent/internal/tool"
	"jagent/internal/voice/sherpa"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
)

// 窗口按原设计 720×520 的 1.5 倍打开，侧栏是页面左侧的玻璃导轨。文件栏
// 现在是左树右内容的双栏，544 宽才够代码行舒展，窗口相应加宽。
const (
	WindowWidth     = 1360
	WindowHeight    = 780
	MinWindowWidth  = 1000
	MinWindowHeight = 630
	// 默认尺寸：侧栏与文件栏的宽度、终端面板的高度。用户拖动它们之间的
	// 玻璃带后由 app 中的字段接管，这些默认值留给双击复位。
	DefaultSidebarWidth   = 232
	DefaultExplorerWidth  = 544
	DefaultTerminalHeight = 250
	// 用户能把三块视图拖到的范围。
	SidebarMinWidth   = 180
	SidebarMaxWidth   = 360
	ExplorerMinWidth  = 320
	ExplorerMaxWidth  = 820
	TerminalMinHeight = 140
	// TerminalFirstMin 是终端打开时对话列至少保留的高度，PaneGap 是两列
	// 之间的间隔。
	TerminalFirstMin = 220
	PaneGap          = 12
	// 文件标签里左树列的宽度：默认、可拖动的范围。内容区至少留这么多，
	// 代码行才不会窄到只能读半句。默认值按「只看目录名就够」定，用户拖宽
	// 之后由 App.RailTree 接管。
	DefaultRailTreeWidth = 190
	RailTreeMinWidth     = 120
	RailTreeMaxWidth     = 420
	RailContentMinWidth  = 200
	// RailTopInset 让右栏顶部内容与右上角的开关按钮齐平：按钮在文件洞上边
	// （HoleEdge）再加 8、高 26，中心落在 HoleEdge+21；标签栏同样高 26、从
	// 这个内边距开始，中心也在同一高度。
	RailTopInset = HoleEdge + 8
	// RailTabRightInset 是标签栏右侧给开关按钮让出的宽度：按钮占窗边内
	// 8–34，栏自身有 12 的内边距，再留 32 让「＋」停在按钮左边。
	RailTabRightInset = 32
	// ResizeBand 是视图之间玻璃带的拖动厚度：整条带都能按下去拖动，
	// 两侧各探入一两个像素。
	ResizeBand = float32(7)
	// MinContentWidth 是聊天栏收窄的下限；再窄时右侧导轨让出空间，
	// 好让输入卡的工具行仍然放得下。
	MinContentWidth = 420
	// ContentBottomInset 是内容列离窗口底部的距离。终端洞只离窗口边
	// HoleEdge，因此终端面板的下沿比洞底高出一段。
	ContentBottomInset = float32(20)
	// HoleEdge 是玻璃上挖掉的洞离窗口边、以及洞与洞之间的玻璃带宽。
	// 洞的左右边贴着侧栏与文件浏览区的边缘，不额外留间隙。洞的圆角与
	// 窗口外框一致，避免窗角处两条弧度并排显得割裂。
	HoleEdge   = float32(5)
	HoleRadius = float32(12)
)

// app 是窗口展示的状态。
type App struct {
	Win      *mygo.Window
	Doc      *richtext.Document
	Composer ui.Handle
	Now      time.Time

	// 回复流式输出期间，busy 与 stopping 决定发送按钮的状态；stop 会取消
	// 请求，stopping 一直保持到请求完全收尾。
	Busy     bool
	Stopping bool

	// 页面展示的会话、它的滚动列表以及它所在的数据库；chatError 让存储
	// 故障保持可见。
	Chat      *Conversation
	ChatList  ui.ListState
	ChatStore *ChatStore
	ChatError string
	Md        markdown.Options
	// mdTool 渲染工具调用的代码块：沿用对话的 Markdown 样式，使用卡片
	// 更小的字号，长行换行而不横向滚动。
	MdTool  markdown.Options
	MdReady bool
	MdDark  bool

	// stream 是提供商请求函数，测试会替换它；streamCancel 结束请求，
	// streamMsg 是请求填充的回复。chatEpoch 让被替换回合的流不再干扰
	// 新回合。
	Stream       StreamFunc
	StreamCancel context.CancelFunc
	StreamMsg    *ChatMessage
	ChatEpoch    int

	// suggestNext 开启后，每轮回复完成时用当前模型预测用户的下一句话。
	// suggestion 是当前会话可采纳的文本，suggestionPending 标记预测请求
	// 还在跑；suggestionChat 与 suggestionEpoch 绑定结果来自哪条会话与
	// 回合，切换会话或开始新回合后旧结果作废。Predict 供测试替换生成器。
	SuggestNext       bool
	Predict           PredictFunc
	suggestion        string
	suggestionChat    string
	suggestionEpoch   int
	suggestionSeq     int
	suggestionPending bool
	suggestionCancel  context.CancelFunc

	// editingKey 是草稿将要替换的用户消息；copiedKey 与 copiedAt 用于
	// 短暂显示复制成功的确认。
	EditingKey int
	CopiedKey  int
	CopiedAt   time.Time
	Clipboard  func(string)
	// PasteImage 读系统剪贴板：image 是 PNG 正文（没有图片时为空），text 是
	// 纯文本。图片只在剪贴板没有文字时才变成附件，免得盖掉正常的文字粘贴。
	// 测试替换它，不碰真实剪贴板。
	PasteImage func() (image []byte, text string)
	// MessageImages 缓存消息里图片解码后的位图，键是媒体类型加正文的哈希。
	// 视图每帧重建，不能每帧解码 base64；切会话时整表清掉。
	MessageImages map[string]ui.ImageSource

	// WorkLine 与 WorkLineAt 驱动发送后、首个片段到达前的工作文案轮播：
	// WorkLine 是当前句子下标，WorkLineAt 是它开始显示的时间。
	WorkLine   int
	WorkLineAt time.Time

	// ActivityOpen 指明输入卡上方哪一颗胶囊的面板打开着，同时只会有一个；
	// ToolCancels 按审批键记录在跑命令的取消函数，供胶囊里单独停止一条命令。
	ActivityOpen ActivityPane
	ToolCancels  map[string]context.CancelFunc

	// activityMemo 缓存 CurrentActivity 的会话级汇总；缓存键见 activity.go
	// 的 activitySignature。
	activityMemo activityMemo

	// Diffs 缓存工具调用的差异视图状态，按消息 Key、轮次与片段下标索引；
	// 切换会话或删除消息时清空。
	Diffs map[[3]int]*editor.DiffState

	// planMode 会给发送按钮染上琥珀色，并显示计划模式徽标。
	PlanMode bool

	// 工具运行所在的工作区，以及提示词从中读取的内容：发现的技能与
	// AGENTS.md。launchRoot 是应用的启动目录，也是未选择工作区时的
	// 默认值。SavedWorkspace 是偏好文件里保存过的工作区原文：空表示没
	// 保存过位置，启动时改用最后一条会话所在的项目。
	WorkspaceRoot  string
	LaunchRoot     string
	SavedWorkspace string
	HomeDir        string
	Skills         []Skill
	Instructions   []InstructionFile
	// Agents 是发现的子代理定义：内置的 explore 与 general，加上项目与
	// 用户目录里的自定义定义。
	Agents []Agent

	// Subagents 是在跑的子代理，按子会话 ID 索引；只在视图线程读写。
	// 界面据此显示名称、任务、步骤与等待中的审批。
	Subagents map[string]*Subagent
	// SubagentView 是正在查看的子代理会话 ID；非空时中间列显示子代理页
	// 而不是主对话。那一页的滚动状态按会话存在 ui/chat 包内：右栏可以同时
	// 开着多个子代理标签，一个字段放不下。
	SubagentView string
	// SubagentProvider 与 SubagentModel 是设置里为子代理单独选定的模型；
	// 两者都为空表示跟随当前模型。
	SubagentProvider string
	SubagentModel    string
	// SubagentModelLabel 是设置页下拉框当前显示的那一项，跨帧保留。
	SubagentModelLabel string

	// 配置列出的 MCP 服务器，以及连接它们的管理器。
	Mcp        *McpManager
	McpServers []McpServerConfig
	// IM 是消息通道管理器（Telegram/微信等）。配置里的通道在 Boot 后由
	// StartIM 启动，Shutdown 时关闭。
	IM *im.Manager
	// IMChannels 是配置里的通道列表，随 config.json 读写。
	IMChannels []IMChannel
	// imBridge 把通道收到的消息变成回合。只在主线程创建与使用。
	imBridge *imBridge
	// IMEditIndex 是设置页正在编辑的通道下标，-1 表示没有。
	IMEditIndex int
	// IMPlatformLabel 是设置页平台下拉框当前显示的文本，跨帧保留。
	IMPlatformLabel string
	// IMFeishuDomain 是飞书版本下拉框当前显示的文本，跨帧保留。
	IMFeishuDomain string
	// 微信扫码登录的界面状态。QR 是待渲染的二维码内容（URL），由视图
	// 现场编码成图片；不在这里存解码结果，避免每帧重建。
	WeixinLoginState   WeixinLoginState
	WeixinLoginMessage string
	WeixinLoginQR      string
	WeixinLoginIndex   int
	// IMQR 是二维码位图缓存的内容键与结果，由 IMQRBitmap 维护。
	// weixinLoginCancel 取消进行中的登录协程；weixinLoginSeq 是本次登录的
	// 序号，旧协程的迟到回调凭它作废，不会覆盖新一轮登录的界面状态。
	weixinLoginCancel context.CancelFunc
	weixinLoginSeq    uint64
	// 飞书扫码创建应用的状态，与微信登录同一套形态。
	FeishuLoginState   FeishuLoginState
	FeishuLoginMessage string
	FeishuLoginQR      string
	FeishuLoginIndex   int
	// feishuLoginCancel 取消进行中的创建协程；feishuLoginSeq 与微信同义。
	feishuLoginCancel context.CancelFunc
	feishuLoginSeq    uint64
	// imTurnCancels 记录在跑的 IM 回合的取消函数，按会话 id 索引。应用退出
	// 或切走通道时统一取消，避免进程收尾时还有协程在写库。写入方是各通道的
	// 回合协程，读取方是 Shutdown 所在的主线程，两者并发，故用 imTurnMu
	// 保护；这条路径不能改走 onMain，退出时主线程泵可能已经停了。
	imTurnCancels map[string]context.CancelFunc
	imTurnMu      sync.Mutex
	// toolReg 是模型可见工具的唯一来源：首次取工具表时登记内置工具，
	// toolRegOnce 串行化这次构造，后台回调与视图线程都可能先到。MCP 与
	// 插件工具由各自来源在工具列表变化时整批替换。
	toolReg     *tool.Registry
	toolRegOnce sync.Once
	// Plugins 是发现到的插件。McpServers 只存配置里的服务器；插件带来的
	// 服务器由 mergedMCPServers 在内存里并进来，不写回配置文件。
	Plugins []plugins.Plugin
	// PluginProcs 是已起的插件进程与工具通道，按发现顺序；只在主线程增删。
	PluginProcs []*pluginRuntime
	// PluginTrust 与 PluginDeclined 是用户对插件代码运行的态度，键为
	// 「插件名@版本」。信任的插件会起进程；拒绝的降级为仅声明式组件，
	// 两者都不再重复询问，升级版本后重新询问。
	PluginTrust    []string
	PluginDeclined []string
	// PluginDisabled 是用户停用的插件名。停用是整套不生效：技能、子代理、
	// MCP、代码进程、hook 与工具都不加载，但信任与授权记录保留，启用后不必
	// 重新授权。键是插件名而非「名字@版本」，升级后停用状态仍然有效。
	PluginDisabled []string
	// PluginSettingDraft 是设置页里插件文本类设置项的编辑缓冲区，键为
	// 「插件名/设置key」。视图每帧重建，输入框必须绑定一个稳定的字符串地址，
	// 不能指向临时变量，所以指针缓存在这里。开关与数字项不走缓冲区。
	PluginSettingDraft map[string]*string
	// PluginSettingPick 是设置页里插件模型下拉框的选中文字缓存，键为
	// 「插件名/设置key」。ui.Select 需要跨帧稳定的 *string 地址。
	PluginSettingPick map[string]*string
	// PluginSettingsExpanded 记录「设置 → 插件」列表里哪些插件卡片已展开
	// 自己的设置区域；未记录或为 false 时默认收起。
	PluginSettingsExpanded map[string]bool
	// PluginNotice 与 PluginNoticeBad 是插件设置页的操作反馈（如安装 .jat、
	// 打包导出成功或失败提示）。
	PluginNotice    string
	PluginNoticeBad bool
	// BuiltinPluginRoot 是内置插件同步到磁盘后的只读目录，由 Boot 里的
	// EnsureBuiltinPlugins 填写；未调用 Boot 的单元测试留空以保持零插件基线。
	BuiltinPluginRoot string
	// .jat 插件包的自动识别与安装询问队列。外部双击、Dock 拖放、命令行参数
	// 以及直接放进插件目录里的 .jat 文件都会先进入队列，等窗口就绪后逐个
	// 弹出确认框询问用户，绝不静默解压。
	pendingJatQueue      []pendingJatRequest
	jatDeclined          map[string]bool
	JatPromptOpen        bool
	JatPromptPath        string
	JatPromptName        string
	JatPromptVersion     string
	JatPromptDescription string
	JatPromptFiles       int
	JatPromptReplace     bool
	JatPromptHasExec     bool
	JatPromptFromDir     bool
	JatPromptErr         string
	// HookTimeout 覆盖单次 hook 的等待上限，零值用 5 秒。只给测试缩短，
	// 生产调用点不设置。整链另有总预算（见 hooks.go 的 hookTotalBudget），
	// 实际取两者较小值，因此缩短它也会缩短整条链。
	HookTimeout time.Duration
	// pluginHookMask 是当前进程表里声明过的 hook 事件位图，供 hookTargets
	// 做「有没有插件可能关心这个事件」的快速判断。只在主线程重建（见
	// refreshPluginHookMask），其它协程读到的可能是上一帧的快照。
	pluginHookMask atomic.Uint32
	// PluginGrants 与 PluginGrantDeclined 是用户对插件宿主通道（sessions.read、
	// sessions.write、notifications）的态度，键为「插件名@grant」。批准过的
	// 通道放行，拒绝过的保持关闭且不再询问。两者都随偏好落盘。
	PluginGrants        []string
	PluginGrantDeclined []string
	// pluginGrants 是 PluginGrants 的运行时形态，供通道请求快速判定；延迟
	// 构造，首次判定时用 PluginGrants 灌入。并发安全靠 Grants 自己的锁。
	pluginGrants *plugins.Grants
	// pluginGrantMu 保护 pluginGrants 的延迟构造与两份批准列表的读写：请求
	// 来自插件读取协程，偏好字段只在主线程改，读取前先过这把锁。
	pluginGrantMu sync.Mutex
	// grantAskOnce、grantAskSlots 实现授权询问的串行槽位：并发询问排队，
	// 一次只开一个框。槽位第一次使用时构造。
	grantAskOnce  sync.Once
	grantAskSlots chan struct{}
	// pluginNotifyLimiter 按插件记录通知发送时间；延迟构造。
	pluginNotifyLimiter *plugins.NotifyLimiter
	pluginNotifyMu      sync.Mutex
	// PluginGrantApprover 让测试代替界面回答通道授权框；非 nil 时优先于弹框。
	PluginGrantApprover func(plugin, grant string) bool
	// PluginNotifier 让测试替代真实系统通知；非 nil 时直接调用，不再要求
	// 窗口。生产路径为 nil，走 mygo 的通知。
	PluginNotifier func(plugin, id, title, body string) error
	// pluginMainTimeout 覆盖通道等待主线程的上限，只给测试模拟「主线程被
	// hook 占住」；零值用 pluginMainWait。
	pluginMainTimeout time.Duration
	// pluginMainSubmit 替代 Window.Update 投递到主线程，只给测试用；返回
	// false 表示投递失败（等价于主线程不可达）。
	pluginMainSubmit func(fn func()) bool
	// GrantOpen 是通道授权框的开关；GrantPlugin 与 GrantName 是正在询问的
	// 插件与 grant，GrantAnswer 是等待中的应答通道。只在主线程读写。
	GrantOpen   bool
	GrantPlugin string
	GrantName   string
	GrantAnswer chan bool
	// pluginToolsMu 保护 pluginToolCount：工具重建可能来自插件读取协程，
	// 统计值只供 /plugins 与设置页读。
	pluginToolsMu   sync.Mutex
	pluginToolCount int
	// pluginToolsGen 是工具表刷新的代数。每次 refreshPluginTools 递增，后台
	// 采集结果回主线程时若代数已变就丢弃，避免旧结果覆盖新结果。
	pluginToolsGen atomic.Uint64

	// MCP 设置页：当前打开的服务器、格式化/JSON 两个视图、传输方式、
	// 参数草稿、环境变量与 Headers 的键值行与 JSON 提示。
	McpEditor     int
	McpView       int
	McpTransport  int
	McpArgs       []string
	McpArgInput   string
	McpEnvRows    []McpPairRow
	McpHeaderRows []McpPairRow
	McpNextPairID int
	McpJSONText   string
	McpJSONNote   string
	McpJSONBad    bool

	// pendingApprovals 保存等待中的工具卡所用的应答通道，以消息、轮次
	// 与流内索引为键。toolAlways 是本会话的始终允许列表；toolApprover
	// 让测试代替界面作答。
	PendingApprovals map[string]chan ApprovalChoice
	ToolAlways       map[string]bool
	ToolApprover     func(*ToolCall, ToolSpec) bool
	PendingQuestions map[string]*PendingQuestion
	QuestionAsker    func(context.Context, []Question) (QuestionAnswer, error)

	// attachments 是下一条消息携带的文件。
	Attachments  []Attachment
	NextAttachID int

	// Permission 是输入卡当前选中的审批模式；它随会话保存，切换会话时
	// 从该会话恢复。
	Permission int
	Model      int
	Level      int
	// levelValue 是滑杆的值，最终会对齐到某个档位。
	LevelValue float64
	// cloudPhase 驱动强度滑杆的画布动画；effort 各字段是参考滑杆的视觉
	// 值及其果冻回弹效果。
	CloudPhase  float64
	EffortValue float64
	EffortPress float32
	EffortBody  float32
	EffortLean  float32
	EffortBoost float32
	// 档位间补间：起点、终点、开始时间以及是否正在运行。
	EffortFrom     float64
	EffortTarget   float64
	EffortTweenAt  time.Time
	EffortTweening bool
	// effortPressed 与 effortDragged 用于区分点击轨道和拖动。
	EffortPressed   bool
	EffortDragged   bool
	EffortPressFrom float64
	LastLevelValue  float64
	LastJellyAt     time.Time
	LastFrame       time.Time

	PlusOpen       bool
	PermissionOpen bool
	ModelOpen      bool
	ContextOpen    bool
	SettingsOpen   bool

	// 语音输入：引擎（nil 表示这个平台没有）、按钮状态、按住与否、是否锁定
	// 持续录音，以及最近一次提示。voiceCancel 放弃这次识别，只在应用退出或
	// 用户明确取消时用；停止录音走引擎的 Stop，才能拿回已识别的文本。
	Voice           VoiceRecognizer
	VoiceStatus     asr.Status
	VoiceLocale     string
	VoiceDevice     string
	VoiceDevices    []asr.Device
	VoiceDevicesErr string
	VoiceDeviceBusy bool
	// VoiceLocalePick 与 VoiceDevicePick 是设置页下拉框当前显示的文字：
	// ui.Select 绑定字符串，选项文字随设备列表刷新而变化。
	VoiceLocalePick string
	VoiceDevicePick string
	voicePhase      VoicePhase
	voiceDown       bool
	voiceLocked     bool
	voicePressAt    time.Time
	voiceStartedAt  time.Time
	voiceNote       string
	voiceCancel     context.CancelFunc
	// voiceSeq 在丢弃录音时自增：识别结果带着发起时的序号回来，序号对不上
	// 就不插入，这样切会话或新建对话后旧结果不会写进新草稿。
	voiceSeq uint64
	// VoiceEngine 是选中的引擎（系统内置或外挂的 sherpa-onnx）；外挂引擎的
	// 安装状态、下载进度与提示都在下面的字段里。
	VoiceEngine      EngineKind
	VoiceMirror      string
	SherpaStatus     sherpa.Status
	SherpaInstalling bool
	SherpaProgress   sherpa.Progress
	SherpaNote       string
	sherpaCancel     context.CancelFunc
	// voiceStop 是外挂引擎这次录音的停止信号，stopVoice 关闭它让录制协程收尾。
	voiceStop chan struct{}

	// 语音通话：Call 是听、判、聊、播的全双工循环，nil 表示没开；callRes 持有
	// 本次通话打开的 voiceio 与 sherpac 原生句柄，挂断时集中释放；CallPhase 与
	// CallPartial 是浮层要显示的状态与正在识别的文字，CallNote 是通话开启后在浮层
	// 显示的说明（AEC 降级、无播报器或运行出错）；启动拒绝原因写进 voiceNote。
	Call            *Call
	callRes         *callResources
	callStartSeq    uint64
	callStartCancel context.CancelFunc
	CallPhase       CallPhase
	CallPartial     string
	CallNote        string
	CallAECActive   bool
	// VoiceCallBackend / VoiceCallLocalVoice / VoiceCallVoice / VoiceCallGap /
	// VoiceCallProvider / VoiceCallModel / VoiceCallSpeakWork 是通话偏好。
	VoiceCallBackend    string
	VoiceCallLocalVoice string
	VoiceCallVoice      string
	VoiceCallGap        int
	VoiceCallProvider   string
	VoiceCallModel      string
	VoiceCallSpeakWork  bool
	// 设置页通话分区绑定的下拉与滑杆状态。
	VoiceCallBackendPick    string
	VoiceCallLocalVoicePick string
	VoiceCallVoicePick      string
	VoiceCallModelPick      string
	VoiceCallGapValue       float64
	// 本地通话全双工语音包（引擎 + SenseVoice + Silero VAD + Kokoro TTS）下载进度。
	CallBundleInstalling bool
	CallBundleProgress   sherpa.Progress
	CallBundleNote       string
	callBundleCancel     context.CancelFunc

	// appearance 是选中的主题（浅色或深色）；settingsFile 是跨启动保存
	// 偏好的文件。lastAppearance 与 themeFade 让场景在切换外观时交叉淡化。
	Appearance     int
	LastAppearance int
	ThemeFadeFrom  int
	ThemeFadeAt    time.Time
	SettingsFile   string

	// UIScale 是界面缩放，1 为设计尺寸；视图每帧按它调用 SetZoom，布局数值
	// 不因此改变。UIScaleChoice 是用户在设置里选过的档位，0 表示自动（按屏幕
	// 工作区推导），见 scale.go。UIScalePick 是设置页步进滑杆当前的档位索引
	// （0 为自动，1..len(uiScaleChoices) 对应各手动档位）；UIScaleDragging 记
	// 住指针还按在滑杆上，抬手那一帧才把档位应用到窗口。
	//
	// ScreenWork 是启动时读到的主显示器工作区。mygo.Screen 要有主循环才能
	// 回答，所以只在建窗时取一次存这里，改档位时不再问系统。
	UIScale         float32
	UIScaleChoice   float32
	UIScalePick     int
	UIScaleDragging bool
	ScreenWork      mygo.Rectangle

	// ~/.jagent/config.json 中的提供商配置：已加载的内容、保存位置，以及
	// 设置对话框模型区当前所处的位置（列表、某个提供商、它拉取的模型清单或
	// 其中某个模型）。
	ConfigFile         string
	ConfigError        string
	Providers          []ProviderConfig
	ConfigPage         int
	ConfigProvider     int
	ConfigModel        int
	ConfigCatalog      []CatalogModel
	ConfigCatalogQuery string
	ConfigProtocol     string
	ConfigReveal       bool

	// 模型编辑器的草稿：提供商与模型各一份，只有点「保存」才写回
	// Providers 并落盘。ConfigNewProvider 与 ConfigModelNew 标记尚未存在
	// 于配置里的新条目；ConfigCatalogBase 是打开拉取清单时的模型快照，
	// 放弃选择时按它恢复。
	ConfigDraft       ProviderConfig
	ConfigDraftModel  ModelConfig
	ConfigNewProvider bool
	ConfigModelNew    bool
	ConfigCatalogBase []ModelConfig

	// ConfigPromptOpen 在返回或关闭设置遇到未保存修改时显示保存询问；
	// ConfigPromptPending 记录答复之后要去的页面，ConfigPromptTarget 是
	// 切换提供商时的目标下标。
	ConfigPromptOpen    bool
	ConfigPromptPending int
	ConfigPromptTarget  int

	// 模型编辑器里的文本草稿；其中停着无法解析成数值的输入，应用只在
	// 解析成功时写回 ConfigDraftModel。
	ConfigContext string
	ConfigOutput  string
	ConfigEfforts string

	// configNotes 按写入任务记录拉取或测试的结果；configRunning 防止同一
	// 任务重复启动。
	ConfigNotes   map[string]ProviderNote
	ConfigRunning map[string]bool

	// section 是当前选中的侧栏条目；settingsTab 是对话框展示的设置分区。
	Section     int
	SettingsTab int
	// SettingsPlugin 非空时，设置对话框右侧改为展示该插件的独立设置页；
	// 切回内置分区、停用或卸载该插件时清空。
	SettingsPlugin string
	// sidebarW 与 explorerW 是用户拖动玻璃带后侧栏、右侧文件栏的宽度。
	// 它们只记录用户的意图，布局时仍会按窗口宽度收紧。
	SidebarW  float32
	ExplorerW float32
	// sidebarCollapsed 隐藏侧栏，空出的空间交给页面。
	SidebarCollapsed bool

	// 右侧导轨浏览会话所在目录：哪些文件夹已展开以及各自列出的内容；
	// 监听会在目录变化时让对应缓存作废。rightTabs 是右栏打开的标签，
	// rightActive 是选中的那个；没有标签时导轨收起。
	ExplorerOpen bool
	RailTabs     []RailTab
	RailActive   int
	RailNextKey  int
	// RailTree 是文件标签左树列的宽度，拖动分隔带后由它接管。
	RailTree float32
	// RailCrumbPick 是路径栏面包屑本帧选中的段下标，由 Breadcrumbs 写回：
	// 视图每帧先置 -1，用户点了中间某段就展开到那一层。
	RailCrumbPick       int
	ExplorerExpanded    map[string]bool
	ExplorerDirs        map[string]ExplorerListing
	ExplorerWatchCancel context.CancelFunc
	// MdRail 渲染右栏里的 Markdown 预览；CodeRail 是右栏代码视图的配色。
	// 两者都只在亮暗切换时重建一次。
	MdRail       markdown.Options
	MdRailOK     bool
	MdRailDark   bool
	CodeRail     *editor.Theme
	CodeRailDark bool
	// railOpenMu 保护下面三个缓存：RailOpenCache 按扩展名存打开方式清单，
	// RailIconPNG 按应用路径存图标 PNG（同一个应用能开多种扩展名，图标只取
	// 一次），RailIconCache 存解码后的按钮位图与菜单图标。前两个后台写，
	// 最后一个只在视图线程读写。图标启动时按常见开发工具预热，点开文件时
	// 不必再等一次系统查询。
	railOpenMu    sync.Mutex
	RailOpenCache map[string]*RailOpeners
	RailIconPNG   map[string][]byte
	RailIconCache map[string]RailOpenerIconImage

	// 终端在会话所在目录中运行：首次显示时启动，面板关闭后继续运行，
	// 目录变化时重启。底部面板持有一个会话，右栏每个终端标签各自一个。
	Term       TerminalSession
	TermOpen   bool
	TermHeight float32

	// 项目页与侧栏项目树共用的显式项目及其会话。
	Projects      []ProjectGroup
	ProjectsOpen  map[string]bool
	ProjectsDirty bool

	// gitBranchCache 按工作区路径缓存 git 目录与当前分支；落地页项目胶囊
	// 后面的分支名每帧都要问，不能每次都沿路径逐级 stat。
	gitBranchCache map[string]gitBranchEntry
	// ProjectMenuOpen 是落地页项目胶囊的下拉开关。
	ProjectMenuOpen bool

	// 不归属项目的会话列表；项目会话在 a.Projects 里按项目分组。
	ChatConversations []ConversationSummary
	// sessionRefs 是可被 # 引用的会话，sessionTitles 是它们的标题。两者都由
	// LoadProjects 重算：编辑器每帧都要标题来切分胶囊，按标题查会话时也不必
	// 再扫一遍列表。
	sessionRefs   []SessionRef
	sessionTitles []string
	// SidebarQuery 是侧栏搜索框里的文字，按标题过滤当前列表。它只影响显示，
	// 不改 a.ChatConversations 与 a.Projects 本身。
	SidebarQuery string

	// 设置「归档」分区：已归档会话与是否需要重读。
	ArchivedConversations []ConversationSummary
	ArchivedDirty         bool

	// 重命名会话与删除确认对话框的状态。renameFocus 让输入框在对话框
	// 出现后的下一帧获得焦点。
	RenameOpen  bool
	RenameID    string
	RenameText  string
	RenameFocus bool

	// 删除确认对话框的状态：目标类型、会话或项目 ID、MCP 服务器下标，
	// 以及显示用的名称。所有删除入口共用这一个弹框。
	ConfirmOpen  bool
	ConfirmKind  int
	ConfirmID    string
	ConfirmName  string
	ConfirmIndex int

	// TrustOpen 是插件代码执行确认框的开关；TrustPlugin 是正在询问的插件名。
	// 一次只问一个，答完由对话框再次读取 PendingTrustPlugin 继续下一个。
	TrustOpen   bool
	TrustPlugin string

	Completion Completion

	Files []string

	AutoFocused     bool
	ComposerFocused bool
	// focusComposer 让输入卡在下一帧获得焦点，即发送消息的点击处理完成
	// 之后。
	FocusComposer bool

	// Fault 是被 recover 的后台 panic 的摘要，由对话区的提示条展示；用户
	// 关掉提示条即清空。ViewFault 是视图回调自身崩溃的摘要：非空时根视图
	// 只画兜底页，不再执行正常布局，避免每帧重崩。
	Fault     string
	FaultAt   time.Time
	ViewFault string

	// CacheSilent 表示当前端点连续多次没回报缓存用量，用量卡据此说明
	// “当前端点未返回缓存用量”，而不是干巴巴地显示命中 0%。CacheProbeKey
	// 与 CacheMissStreak 是这套判断的累计状态，换端点或命中缓存时清零。
	CacheSilent     bool
	CacheProbeKey   string
	CacheMissStreak int
	// LastRequestInput 是最近一轮请求实际发送的输入 token（含缓存读写），
	// 上下文圆环按它占模型窗口的比例显示。
	LastRequestInput int
}

// NewApp 构造应用状态：装载设置、配置、会话与界面缓存。
func NewApp() *App {
	a := &App{
		Doc:              richtext.NewDocument(richtext.NewText("")),
		Level:            1,
		LevelValue:       1,
		EffortValue:      1,
		EffortFrom:       1,
		EffortTarget:     1,
		EffortPress:      1,
		EffortBoost:      1,
		Appearance:       appearance.Dark,
		LastAppearance:   appearance.Dark,
		UIScale:          1,
		ConfigProvider:   -1,
		ConfigModel:      -1,
		IMEditIndex:      -1,
		ConfigNotes:      map[string]ProviderNote{},
		ConfigRunning:    map[string]bool{},
		Chat:             NewConversation(),
		Stream:           StreamProvider,
		SuggestNext:      true,
		Predict:          CollectSuggestion,
		Clipboard:        mygo.Clipboard.WriteText,
		PasteImage:       pasteImageFromSystem,
		PendingApprovals: map[string]chan ApprovalChoice{},
		PendingQuestions: map[string]*PendingQuestion{},
		ToolAlways:       map[string]bool{},
		ToolCancels:      map[string]context.CancelFunc{},
		Subagents:        map[string]*Subagent{},
		McpEditor:        -1,
		ExplorerExpanded: map[string]bool{},
		ExplorerDirs:     map[string]ExplorerListing{},
		ProjectsOpen:     map[string]bool{},
		gitBranchCache:   map[string]gitBranchEntry{},
		ArchivedDirty:    true,
		SidebarW:         DefaultSidebarWidth,
		ExplorerW:        DefaultExplorerWidth,
		RailTree:         DefaultRailTreeWidth,
		TermHeight:       DefaultTerminalHeight,
		RailOpenCache:    map[string]*RailOpeners{},
		RailIconCache:    map[string]RailOpenerIconImage{},
		MessageImages:    map[string]ui.ImageSource{},
		RailIconPNG:      map[string][]byte{},
		Term:             TerminalSession{name: "bottom"},
	}
	if wd, err := os.Getwd(); err == nil {
		a.LaunchRoot = wd
		a.WorkspaceRoot = wd
		a.Files = LoadWorkspaceFiles(wd)
	}
	if home, err := os.UserHomeDir(); err == nil {
		a.HomeDir = home
	}
	// 插件先于技能与子代理发现：两者都会把插件目录追加到自己的扫描列表
	// 末尾，顺序反过来就会漏掉插件带来的组件。
	a.LoadPlugins()
	a.LoadSkills()
	a.LoadAgentDefs()
	a.loadInstructions()
	a.Mcp = NewMCPManager(a.WorkspaceRoot, a.mcpChanged)
	return a
}

// mcpChanged 在服务器状态或工具列表变化后请求重绘。
func (a *App) mcpChanged() {
	if a.Win != nil {
		a.Win.Update(func() {})
	}
}
