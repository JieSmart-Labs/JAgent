package kit

import (
	"embed"
	"fmt"

	"github.com/egoist/mygo/ui"
)

// iconFiles 保存图标集的静止 SVG，一图一文件，目录内文件名即图标名。
//
// 用 go:embed 编进二进制而不是运行时读 PathResources：图标是编译期常量，
// 视图测试不启动窗口也要能解析它们。
//
//go:embed icons/*.svg
var iconFiles embed.FS

// mustIcon 读取并解析一个图标文件。文件名写错属于编程错误，与文件缺失
// 一样在包初始化时炸掉，不要静默退回空图标。
func mustIcon(name string) *ui.SVG {
	data, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(fmt.Sprintf("kit: 读取图标 %s 失败: %v", name, err))
	}
	return ui.MustParseSVG(data)
}

// 这些图标采用 Kubai Icons 的 line 风格（github.com/kubai087/kubai-icons），
// 由 Kubai087 与 Kubai Icons 贡献者以 MIT 许可授权；见 licenses/kubai-icons.txt。
// 每个 SVG 为 24 单位见方、1.2 描边并使用 currentColor，因此 TextColor 可以
// 像普通 Text 元素一样给它着色。
var (
	IconPlus            = mustIcon("plus")
	IconChevronDown     = mustIcon("chevron-down")
	IconSend            = mustIcon("send")
	IconCheck           = mustIcon("check")
	IconX               = mustIcon("x")
	IconStop            = mustIcon("stop")
	IconLoader          = mustIcon("loader")
	IconMessage         = mustIcon("message")
	IconFolder          = mustIcon("folder")
	IconSparkles        = mustIcon("sparkles")
	IconGear            = mustIcon("gear")
	IconHand            = mustIcon("hand")
	IconShieldHalf      = mustIcon("shield-half")
	IconCircleAlert     = mustIcon("circle-alert")
	IconPaperclip       = mustIcon("paperclip")
	IconTerminal        = mustIcon("terminal")
	IconFeather         = mustIcon("feather")
	IconBrain           = mustIcon("brain")
	IconFileLines       = mustIcon("file-lines")
	IconBlocks          = mustIcon("blocks")
	IconFile            = mustIcon("file")
	IconFileImage       = mustIcon("file-image")
	IconBulb            = mustIcon("bulb")
	IconListCheck       = mustIcon("list-check")
	IconSun             = mustIcon("sun")
	IconPanelLeftClose  = mustIcon("panel-left-close")
	IconPanelLeftOpen   = mustIcon("panel-left-open")
	IconPanelRightClose = mustIcon("panel-right-close")
	IconPanelRightOpen  = mustIcon("panel-right-open")
	IconCopy            = mustIcon("copy")
	IconPencil          = mustIcon("pencil")
	IconArchive         = mustIcon("archive")
	IconTrash           = mustIcon("trash")
	IconMicrophone      = mustIcon("microphone")
)

// PermissionIcon 返回审批模式 i 的图标。
func PermissionIcon(i int) *ui.SVG {
	switch i {
	case 0:
		return IconHand
	case 1:
		return IconShieldHalf
	case 2:
		return IconCircleAlert
	default:
		return IconHand
	}
}
