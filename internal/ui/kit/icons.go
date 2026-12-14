package kit

import (
	"github.com/JieSmart/mygo-kubai-icons/line"
)

// Icon 是 line 图标的句柄。别名让调用方不必直接依赖图标库的包名，
// 也把「图标是哪种风格」收在这一处。
type Icon = *line.Icon

// 图标来自 github.com/JieSmart/mygo-kubai-icons 的 line 模式：24 单位画布，
// 上游美术资源由 Kubai087 与 Kubai Icons 贡献者以 MIT 许可授权（见
// licenses/kubai-icons.txt）。图标、几何与悬停动效都由该库提供，这里只保留
// 项目用到的这一份名单，变量名即上游 id 的驼峰写法。
//
// 变量只是句柄：line 的构造函数每次都返回同一个 *Icon，所以调用点可以用 ==
// 判断当前是哪颗图标（composer 依此在运行中切换图标尺寸）。
var (
	IconPlus        = line.Plus()
	IconChevronDown = line.ChevronDown()
	// IconChevronLeft 与 IconChevronDown 是同一颗 chevron 的两个朝向导数。
	// 需要「返回」语义时用左向这颗，不要拿 ChevronDown 加 Rotate 凑角度：
	// 旋转会连命中区域一起转，悬停动效也会跟着歪。
	IconChevronLeft      = line.ChevronLeft()
	IconSend             = line.Send()
	IconCheck            = line.Check()
	IconX                = line.X()
	IconStop             = line.Stop()
	IconLoader           = line.Loader()
	IconMessageSquareDot = line.MessageSquareDot()
	IconFolder           = line.Folder()
	IconSparkles         = line.Sparkles()
	IconSettings         = line.Settings()
	IconHand             = line.Hand()
	IconShieldHalf       = line.ShieldHalf()
	IconCircleAlert      = line.CircleAlert()
	IconCircleCheck      = line.CircleCheck()
	IconCircleDotDashed  = line.CircleDotDashed()
	IconClockFading      = line.ClockFading()
	IconPaperclip        = line.Paperclip()
	IconTerminal         = line.Terminal()
	IconFeather          = line.Feather()
	IconBrain            = line.Brain()
	IconFileText         = line.FileText()
	IconBlocks           = line.Blocks()
	IconFile             = line.File()
	IconFileImage        = line.FileImage()
	IconLightbulb        = line.Lightbulb()
	IconListCheck        = line.ListCheck()
	IconSun              = line.Sun()
	IconPanelLeftClose   = line.PanelLeftClose()
	IconPanelLeftOpen    = line.PanelLeftOpen()
	IconPanelRightClose  = line.PanelRightClose()
	IconPanelRightOpen   = line.PanelRightOpen()
	IconCopy             = line.Copy()
	IconPencil           = line.Pencil()
	IconArchive          = line.Archive()
	IconTrash            = line.Trash()
	IconMic              = line.Mic()
	// IconPuzzle 用于插件分区：拼图块是插件最通用的视觉约定。
	IconPuzzle = line.Puzzle()
	// 电话图标用于语音通话：进入通话用 Phone，挂断用 PhoneHangUp，说话环
	// 用 AudioWaveform。
	IconPhone       = line.Phone()
	IconPhoneHangUp = line.PhoneHangUp()
	IconAudioWave   = line.AudioWaveform()
)

// PermissionIcon 返回审批模式 i 的图标。
func PermissionIcon(i int) Icon {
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
