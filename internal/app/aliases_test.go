package app_test

import (
	"context"

	"jagent/internal/app"
	"jagent/internal/ui/root"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 测试用短名：生产代码已把界面层移出 app 包，测试仍沿用小写领域名，
// 这里集中桥接一次，测试主体不必逐处改前缀。
type (
	App                 = app.App
	AppSettings         = app.AppSettings
	ChatMessage         = app.ChatMessage
	ChatPart            = app.ChatPart
	ChatRole            = app.ChatRole
	ChatStatus          = app.ChatStatus
	PartKind            = app.PartKind
	ToolStatus          = app.ToolStatus
	ToolCall            = app.ToolCall
	Conversation        = app.Conversation
	IMChannelConfig     = app.IMChannel
	Attachment          = app.Attachment
	AttachmentKind      = app.AttachmentKind
	Completion          = app.Completion
	TriggerKind         = app.TriggerKind
	CompletionItem      = app.CompletionItem
	Skill               = app.Skill
	InstructionFile     = app.InstructionFile
	Agent               = app.Agent
	Subagent            = app.Subagent
	SubagentStatus      = app.SubagentStatus
	StreamEvent         = app.StreamEvent
	StreamEventKind     = app.StreamEventKind
	StreamRequest       = app.StreamRequest
	StreamFunc          = app.StreamFunc
	ProviderConfig      = app.ProviderConfig
	ModelConfig         = app.ModelConfig
	MCPServerConfig     = app.McpServerConfig
	MCPManager          = app.McpManager
	MCPServerStatus     = app.McpServerStatus
	ToolSpec            = app.ToolSpec
	ToolResult          = app.ToolResult
	ToolRisk            = app.ToolRisk
	UsageInfo           = app.UsageInfo
	ProjectGroup        = app.ProjectGroup
	ChatStore           = app.ChatStore
	ConversationSummary = app.ConversationSummary
	LlmConfig           = app.LlmConfig
	llmConfig           = app.LlmConfig
	protocolInfo        = app.ProtocolInfo
	mcpState            = app.McpState
	ProtocolInfo        = app.ProtocolInfo
	McpState            = app.McpState
	CatalogModel        = app.CatalogModel
	ExplorerEntry       = app.ExplorerEntry
	ExplorerListing     = app.ExplorerListing
	McpJSONServer       = app.McpJSONServer
	McpPairRow          = app.McpPairRow
	ProviderNote        = app.ProviderNote
	TerminalSession     = app.TerminalSession
	ApprovalChoice      = app.ApprovalChoice

	chatMessage         = app.ChatMessage
	chatPart            = app.ChatPart
	chatRole            = app.ChatRole
	chatStatus          = app.ChatStatus
	partKind            = app.PartKind
	toolStatus          = app.ToolStatus
	toolCall            = app.ToolCall
	conversation        = app.Conversation
	attachment          = app.Attachment
	attachmentKind      = app.AttachmentKind
	completion          = app.Completion
	triggerKind         = app.TriggerKind
	completionItem      = app.CompletionItem
	skill               = app.Skill
	instructionFile     = app.InstructionFile
	streamEvent         = app.StreamEvent
	streamEventKind     = app.StreamEventKind
	streamRequest       = app.StreamRequest
	streamFunc          = app.StreamFunc
	providerConfig      = app.ProviderConfig
	modelConfig         = app.ModelConfig
	mcpServerConfig     = app.McpServerConfig
	mcpManager          = app.McpManager
	mcpServerStatus     = app.McpServerStatus
	toolSpec            = app.ToolSpec
	toolResult          = app.ToolResult
	toolRisk            = app.ToolRisk
	usageInfo           = app.UsageInfo
	projectGroup        = app.ProjectGroup
	chatStore           = app.ChatStore
	conversationSummary = app.ConversationSummary
	approvalChoice      = app.ApprovalChoice
	McpServerConfig     = app.McpServerConfig
	McpManager          = app.McpManager
	McpServerStatus     = app.McpServerStatus
)

// 窗口与布局常量沿用生产值，测试断言拖动上下限时与实现保持一致。
const (
	WindowWidth           = app.WindowWidth
	WindowHeight          = app.WindowHeight
	ConfigPageList        = app.ConfigPageList
	ConfigPageProvider    = app.ConfigPageProvider
	ConfigPageModel       = app.ConfigPageModel
	ConfigPageCatalog     = app.ConfigPageCatalog
	ConfigPromptCancel    = app.ConfigPromptCancel
	ConfigPromptDiscard   = app.ConfigPromptDiscard
	ConfigPromptSave      = app.ConfigPromptSave
	ConfigPendingList     = app.ConfigPendingList
	ConfigPendingClose    = app.ConfigPendingClose
	ConfirmModel          = app.ConfirmModel
	MinWindowWidth        = app.MinWindowWidth
	MinWindowHeight       = app.MinWindowHeight
	DefaultSidebarWidth   = app.DefaultSidebarWidth
	DefaultExplorerWidth  = app.DefaultExplorerWidth
	DefaultRailTreeWidth  = app.DefaultRailTreeWidth
	DefaultTerminalHeight = app.DefaultTerminalHeight
	SidebarMinWidth       = app.SidebarMinWidth
	SidebarMaxWidth       = app.SidebarMaxWidth
	SidebarChat           = app.SidebarChat
	SidebarProject        = app.SidebarProject
	SubagentFailed        = app.SubagentFailed
	SubagentRunning       = app.SubagentRunning
	ExplorerMinWidth      = app.ExplorerMinWidth
	ExplorerMaxWidth      = app.ExplorerMaxWidth
	RailTreeMinWidth      = app.RailTreeMinWidth
	RailTreeMaxWidth      = app.RailTreeMaxWidth
	RailContentMinWidth   = app.RailContentMinWidth
	TerminalMinHeight     = app.TerminalMinHeight
	TerminalFirstMin      = app.TerminalFirstMin
	PaneGap               = app.PaneGap
	ResizeBand            = app.ResizeBand
	MinContentWidth       = app.MinContentWidth
	ContentBottomInset    = app.ContentBottomInset
	HoleEdge              = app.HoleEdge
	HoleRadius            = app.HoleRadius
	MinUIScale            = app.MinUIScale
	MaxUIScale            = app.MaxUIScale
)

// 界面缩放与窗口尺寸推导沿用生产实现，测试断言的档位与屏幕适配规则和实际
// 运行时一致。
func DeriveUIScale(workWidth float32) float32 { return app.DeriveUIScale(workWidth) }

func ResolveUIScale(choice, workWidth float32) float32 {
	return app.ResolveUIScale(choice, workWidth)
}

func WindowSize(z float32, work mygo.Rectangle) (w, h, minW, minH int) {
	return app.WindowSize(z, work)
}

func UIScaleOptions() []string { return app.UIScaleOptions() }

func UIScaleLabel(z float32) string { return app.UIScaleLabel(z) }

func UIScaleOfIndex(index int) float32 { return app.UIScaleOfIndex(index) }

func UIScaleIndexOf(z float32) int { return app.UIScaleIndexOf(z) }

// 流事件常量沿用生产短名。
const (
	streamText          = app.StreamText
	streamThinking      = app.StreamThinking
	streamSignature     = app.StreamSignature
	streamRedacted      = app.StreamRedacted
	streamToolStart     = app.StreamToolStart
	streamToolArguments = app.StreamToolArguments
	streamRawItem       = app.StreamRawItem
	streamUsage         = app.StreamUsage
)

func streamProvider(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error {
	return app.StreamProvider(ctx, req, emit)
}

func toolArguments(call *ToolCall) string { return app.ToolArguments(call) }

func NewApp() *App { return app.NewApp() }

func LoadWorkspaceFiles(root string) []string { return app.LoadWorkspaceFiles(root) }

func ReadSettings(path string) AppSettings { return app.ReadSettings(path) }

func WriteSettings(path string, s AppSettings) { app.WriteSettings(path, s) }

func OpenChatStore(path string) (*ChatStore, error) { return app.OpenChatStore(path) }

func ChatDatabaseFile() string { return app.ChatDatabaseFile() }

func ChatWorkspace(id string) string { return app.ChatWorkspace(id) }

func NewConversation() *Conversation { return app.NewConversation() }

// PluginGrantTitle 与 PluginGrantMessage 是授权框文案，测试断言它们的诚实
// 口径；生产代码在 app 包，界面直接调用。
func PluginGrantTitle(plugin, grant string) string { return app.PluginGrantTitle(plugin, grant) }

func PluginGrantMessage(plugin, grant string) string { return app.PluginGrantMessage(plugin, grant) }

// view 让测试通过 root 的根视图渲染完整界面。
func view(a *App, c *ui.Context) { root.View(a, c) }

// 其余生产短名：常量与函数在测试里仍按原小写名调用。
const (
	approvalAllow             = app.ApprovalAllow
	chatAssistant             = app.ChatAssistant
	chatDone                  = app.ChatDone
	chatFailed                = app.ChatFailed
	chatLocal                 = app.ChatLocal
	chatStopped               = app.ChatStopped
	chatStreaming             = app.ChatStreaming
	chatUser                  = app.ChatUser
	mcpToolPrefix             = app.McpToolPrefix
	mcpUnconfigured           = app.McpUnconfigured
	partText                  = app.PartText
	partThinking              = app.PartThinking
	partTool                  = app.PartTool
	activityCommand           = app.ActivityCommand
	activityFile              = app.ActivityFile
	activitySubagent          = app.ActivitySubagent
	permissionAsk             = app.PermissionAsk
	permissionAuto            = app.PermissionAuto
	permissionFull            = app.PermissionFull
	protocolAnthropicMessages = app.ProtocolAnthropicMessages
	protocolOpenAIChat        = app.ProtocolOpenAIChat
	protocolOpenAIResponses   = app.ProtocolOpenAIResponses
	riskExec                  = app.RiskExec
	riskMCP                   = app.RiskMCP
	riskNetwork               = app.RiskNetwork
	riskRead                  = app.RiskRead
	riskReadOutside           = app.RiskReadOutside
	riskWrite                 = app.RiskWrite
	riskWriteOutside          = app.RiskWriteOutside
	settingsArchived          = app.SettingsArchived
	settingsMCP               = app.SettingsMCP
	settingsIM                = app.SettingsIM
	settingsPlugins           = app.SettingsPlugins
	settingsWorkspace         = app.SettingsWorkspace
	settingsSkills            = app.SettingsSkills
	toolAwaiting              = app.ToolAwaiting
	toolDone                  = app.ToolDone
	toolError                 = app.ToolError
	toolPending               = app.ToolPending
	toolRejected              = app.ToolRejected
	toolResultLimit           = app.ToolResultLimit
	toolRunning               = app.ToolRunning
)

var (
	RailTabChooser       = app.RailTabChooser
	RailTabFiles         = app.RailTabFiles
	RailTabTerminal      = app.RailTabTerminal
	RailFileSource       = app.RailFileSource
	RailFilePreview      = app.RailFilePreview
	RailFileDiff         = app.RailFileDiff
	SettingsAppearance   = app.SettingsAppearance
	mcpIdle              = app.McpIdle
	mcpConnecting        = app.McpConnecting
	mcpReady             = app.McpReady
	mcpFailed            = app.McpFailed
	approvalKey          = app.ApprovalKey
	defaultEfforts       = app.DefaultEfforts
	fetchProviderModels  = app.FetchProviderModels
	globRegexp           = app.GlobRegexp
	instructionPaths     = app.InstructionPaths
	llmConfigFile        = app.LlmConfigFile
	loadInstructionsFrom = app.LoadInstructionsFrom
	loadSkillsFrom       = app.LoadSkillsFrom
	mcpJSONText          = app.McpJSONText
	needsApproval        = app.NeedsApproval
	newMCPManager        = app.NewMCPManager
	parseCommand         = app.ParseCommand
	parseEfforts         = app.ParseEfforts
	parseMCPJSON         = app.ParseMCPJSON
	parseModelList       = app.ParseModelList
	parseSkill           = app.ParseSkill
	parseTokenCount      = app.ParseTokenCount
	providerRequest      = app.ProviderRequest
	readLLMConfig        = app.ReadLLMConfig
	skillRoots           = app.SkillRoots
	splitFrontmatter     = app.SplitFrontmatter
	testProviderModel    = app.TestProviderModel
	toolApprovalKey      = app.ToolApprovalKey
	truncateToolText     = app.TruncateToolText
	writeLLMConfig       = app.WriteLLMConfig
	modelList            = app.ModelList
	webHTTPClient        = app.WebHTTPClient
)

// 子代理相关：运行器与定义的访问集中在 app 包，测试经这些薄封装调用，
// 免得把内部细节挂到生产 API 上。
func defaultAgentOf(a *App) Agent { return a.DefaultAgent() }

func agentByNameOf(a *App, name string) (Agent, bool) { return a.AgentByName(name) }

func subagentSpecsOf(a *App, def Agent, planMode bool) []ToolSpec {
	return a.SubagentSpecs(def, planMode)
}
