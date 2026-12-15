package speech

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"jagent/internal/execenv"
)

// SayAvailable 报告当前平台是否可用系统 say 语音合成（仅 macOS）。
func SayAvailable() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	_, err := exec.LookPath("say")
	return err == nil
}

// SaySynthesizer 是 macOS 系统 say 的降级合成器实现：把文本合成到临时 WAV，
// 解析出原始小端 16-bit PCM 后立刻删除临时文件，通过统一回调送入 AudioSink。
type SaySynthesizer struct {
	Voice string
	bin   string
}

// NewSaySynthesizer 构造一个基于 macOS say 的降级合成器。
func NewSaySynthesizer(voice string) (*SaySynthesizer, error) {
	if runtime.GOOS != "darwin" {
		return nil, ErrUnsupported
	}
	bin, err := exec.LookPath("say")
	if err != nil {
		return nil, ErrNoVoice
	}
	return &SaySynthesizer{Voice: strings.TrimSpace(voice), bin: bin}, nil
}

// Synthesize 调用系统 say 生成 22050Hz 单声道 16-bit PCM 并回调 onChunk。
func (s *SaySynthesizer) Synthesize(ctx context.Context, text string, onChunk func(sampleRate int, pcm16 []byte) bool) error {
	if s.bin == "" {
		return ErrNoVoice
	}
	f, err := os.CreateTemp("", "jagent-say-*.wav")
	if err != nil {
		return err
	}
	path := f.Name()
	f.Close()
	defer os.Remove(path)

	args := []string{"-o", path, "--file-format=WAVE", "--data-format=LEI16@22050"}
	if s.Voice != "" {
		args = append([]string{"-v", s.Voice}, args...)
	}
	cmd := exec.CommandContext(ctx, s.bin, args...)
	cmd.Env = execenv.EnvironWithPath()
	execenv.ConfigureProcess(cmd)
	cmd.Cancel = func() error { return execenv.KillProcessGroup(cmd) }
	cmd.Stdin = strings.NewReader(text)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return context.Canceled
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("语音合成失败：%s", msg)
		}
		return fmt.Errorf("语音合成失败：%w", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	rate, pcm, err := extractWAVPCM16(raw)
	if err != nil {
		return err
	}
	if len(pcm) == 0 {
		return errors.New("语音合成没有产出音频")
	}
	if ctx.Err() != nil {
		return context.Canceled
	}
	onChunk(rate, pcm)
	return nil
}

// extractWAVPCM16 从标准 RIFF/WAVE 字节切片中定位 fmt 与 data 子块，返回采样率与
// 原始小端 PCM 字节。不硬编码 44 字节偏移，兼容 macOS say 附加的 FLLR 等扩展块。
func extractWAVPCM16(raw []byte) (int, []byte, error) {
	if len(raw) < 12 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return 0, nil, errors.New("无效的 WAVE 音频头")
	}
	sampleRate := 22050
	off := 12
	for off+8 <= len(raw) {
		id := string(raw[off : off+4])
		size := int(binary.LittleEndian.Uint32(raw[off+4 : off+8]))
		dataStart := off + 8
		if size < 0 || dataStart+size > len(raw) {
			return 0, nil, errors.New("WAVE 块长度越界")
		}
		switch id {
		case "fmt ":
			if size >= 16 {
				sampleRate = int(binary.LittleEndian.Uint32(raw[dataStart+4 : dataStart+8]))
			}
		case "data":
			return sampleRate, raw[dataStart : dataStart+size], nil
		}
		// RIFF 块长度按偶数字节对齐。
		off = dataStart + size
		if size%2 == 1 {
			off++
		}
	}
	return 0, nil, errors.New("WAVE 文件缺少 data 音频块")
}
