// Package recorder 用 ffmpeg 采集麦克风并写成 WAV，供外挂语音引擎做离线
// 识别。它是一层薄的进程封装：产出一个 16 kHz 单声道 16 位 WAV 文件，
// 不依赖 ffmpeg 的版本细节。
package recorder

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"jagent/internal/execenv"
)

// ErrNoFFmpeg 表示找不到 ffmpeg。
var ErrNoFFmpeg = errors.New("找不到 ffmpeg，请先安装：macOS 用 brew install ffmpeg，Windows 用 winget install Gyan.FFmpeg")

// ErrUnsupported 表示当前平台不做录音。
var ErrUnsupported = errors.New("当前平台不支持录音")

// ErrTooShort 表示录到的音频太短。
var ErrTooShort = errors.New("录音太短")

// Options 是录音参数。
type Options struct {
	// Device 是对 ffmpeg 的输入标识；macOS 是设备序号，Windows 是设备名。
	// 为空时用系统默认输入。
	Device string
	// MaxSeconds 是最长录音秒数，超过自动停；0 表示默认 120 秒。
	MaxSeconds int
}

// Session 是一次进行中的录音。
type Session struct {
	cmd  *exec.Cmd
	path string
}

// Start 开始录音。录音在后台进程里进行，调用方用 Stop 结束并拿到 WAV。
func Start(ctx context.Context, opts Options) (*Session, error) {
	bin := findFFmpeg()
	if bin == "" {
		return nil, ErrNoFFmpeg
	}
	args, err := inputArgs(opts)
	if err != nil {
		return nil, err
	}
	maxSeconds := opts.MaxSeconds
	if maxSeconds <= 0 {
		maxSeconds = 120
	}
	f, err := os.CreateTemp("", "jagent-voice-*.wav")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	f.Close()

	// 输出参数放在输入之后：ffmpeg 的参数对后面的输出生效。
	full := append(args, "-ac", "1", "-ar", "16000", "-t", fmt.Sprint(maxSeconds), "-y", path)
	cmd := exec.CommandContext(ctx, bin, full...)
	cmd.Env = execenv.EnvironWithPath()
	execenv.ConfigureProcess(cmd)
	cmd.Cancel = func() error { return execenv.KillProcessGroup(cmd) }
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		os.Remove(path)
		return nil, fmt.Errorf("启动 ffmpeg 失败：%w", err)
	}
	return &Session{cmd: cmd, path: path}, nil
}

// Path 是录音写出的 WAV 路径。
func (s *Session) Path() string { return s.path }

// Stop 结束录音并等 ffmpeg 收尾。它先让 ffmpeg 自己退出以写完整 WAV 头，
// 超时再强杀进程组，最后检查录音是否太短。
func (s *Session) Stop(startedAt time.Time) (string, error) {
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Signal(os.Interrupt)
	}
	done := make(chan error, 1)
	go func() { done <- s.cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		if s.cmd.Process != nil {
			_ = execenv.KillProcessGroup(s.cmd)
		}
		<-done
	}
	if time.Since(startedAt) < 300*time.Millisecond {
		os.Remove(s.path)
		return "", ErrTooShort
	}
	info, err := os.Stat(s.path)
	if err != nil || info.Size() <= 44 {
		os.Remove(s.path)
		return "", ErrTooShort
	}
	return s.path, nil
}

// Discard 停止并删掉录音文件，用于取消。
func (s *Session) Discard() {
	if s.cmd.Process != nil {
		_ = execenv.KillProcessGroup(s.cmd)
		_, _ = s.cmd.Process.Wait()
	}
	os.Remove(s.path)
}

// findFFmpeg 先按 PATH 找，再按 GUI 应用更薄的 PATH 找一次。
func findFFmpeg() string {
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	return execenv.LookFFmpeg()
}

// inputArgs 按平台生成输入参数；输出参数由 Start 追加。
func inputArgs(opts Options) ([]string, error) {
	common := []string{"-hide_banner", "-nostdin", "-loglevel", "error"}
	device := strings.TrimSpace(opts.Device)
	switch runtime.GOOS {
	case "darwin":
		// avfoundation 用「:序号」表示只录音频；空序号取默认输入。
		input := ":default"
		if device != "" {
			input = ":" + device
		}
		return append(common, "-f", "avfoundation", "-i", input), nil
	case "windows":
		// dshow 用 audio=设备名；空名取默认设备。
		return append(common, "-f", "dshow", "-i", "audio="+device), nil
	default:
		return nil, ErrUnsupported
	}
}

// AvIndexFromName 在 macOS 上把设备名换成 avfoundation 的音频序号。
//
// 系统识别用的是 CoreAudio 的设备 ID，ffmpeg 认的是 avfoundation 自己的
// 枚举序号，两者没有对应关系，只能按名字重新查一次。找不到时返回空串，
// 让 ffmpeg 用系统默认输入。
func AvIndexFromName(name string) string {
	if runtime.GOOS != "darwin" || strings.TrimSpace(name) == "" {
		return ""
	}
	bin := findFFmpeg()
	if bin == "" {
		return ""
	}
	// -list_devices 会把设备表打到 stderr 并以非零码退出，这是它的正常行为。
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-hide_banner", "-f", "avfoundation", "-list_devices", "true", "-i", "")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	_ = cmd.Run()
	return parseAvIndex(stderr.String(), name)
}

// parseAvIndex 从 avfoundation 的设备表里找出名字对应的音频序号。
//
// 设备表分「video devices」与「audio devices」两段，两段的序号各自从 0 数。
// 只有音频段里的序号能直接给 -i 用。
func parseAvIndex(list, name string) string {
	inAudio := false
	for _, line := range strings.Split(list, "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "avfoundation video devices") {
			inAudio = false
			continue
		}
		if strings.Contains(lower, "avfoundation audio devices") {
			inAudio = true
			continue
		}
		if !inAudio {
			continue
		}
		// 行形如：[AVFoundation indev @ 0x...] [1] MiRemoteV 2ch
		close := strings.Index(line, "]")
		if close < 0 || close+1 >= len(line) || line[close+1] != ' ' {
			continue
		}
		rest := strings.TrimSpace(line[close+1:])
		if !strings.HasPrefix(rest, "[") {
			continue
		}
		end := strings.Index(rest, "]")
		if end < 0 {
			continue
		}
		index := rest[1:end]
		deviceName := strings.TrimSpace(rest[end+1:])
		if strings.Contains(deviceName, name) || strings.Contains(name, deviceName) {
			return index
		}
	}
	return ""
}
