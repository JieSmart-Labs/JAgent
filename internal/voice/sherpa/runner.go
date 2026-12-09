package sherpa

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"jagent/internal/execenv"
)

// ErrNotInstalled 表示引擎或模型还没装好。
var ErrNotInstalled = errors.New("sherpa-onnx 引擎尚未安装")

// ErrNoSpeech 表示识别结果为空，通常是没说话或声音太小。
var ErrNoSpeech = errors.New("没有识别到语音")

// Result 是一次识别结果。
type Result struct {
	Text string
	// Language 是模型判定的语言标签，如 zh、en。
	Language string
	// DurationMs 是识别耗时。
	DurationMs int64
}

// options 决定识别语言与线程数。
type Options struct {
	// Language 是 SenseVoice 的语言：auto、zh、en、ja、ko、yue。
	Language string
	// Threads 是推理线程数，0 表示按 CPU 核数取一半，至少 1。
	Threads int
}

// Transcribe 用文件里的 WAV 做一次离线识别。它会启动 sherpa-onnx-offline
// 子进程，结束或 ctx 取消时杀掉整个进程组。
func Transcribe(ctx context.Context, wav string, opts Options) (Result, error) {
	st := Inspect()
	if !st.Ready() {
		return Result{}, ErrNotInstalled
	}
	bin := Binary()
	if _, err := os.Stat(bin); err != nil {
		return Result{}, fmt.Errorf("%w：找不到 %s", ErrNotInstalled, bin)
	}

	lang := strings.TrimSpace(opts.Language)
	if lang == "" {
		lang = "auto"
	}
	threads := opts.Threads
	if threads <= 0 {
		threads = max(1, runtime.NumCPU()/2)
	}
	modelDir := ModelDir()
	args := []string{
		"--tokens=" + filepath.Join(modelDir, "tokens.txt"),
		"--sense-voice-model=" + filepath.Join(modelDir, "model.int8.onnx"),
		"--sense-voice-language=" + lang,
		"--num-threads=" + fmt.Sprint(threads),
		"--debug=0",
		wav,
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = EngineDir()
	cmd.Env = execenv.EnvironWithPath()
	execenv.ConfigureProcess(cmd)
	cmd.Cancel = func() error { return execenv.KillProcessGroup(cmd) }
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	start := time.Now()
	err := cmd.Run()
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		// 子进程失败时它的 stderr 最有诊断价值，但只取末尾一行，避免把大
		// 段模型加载日志抛给用户。
		return Result{}, fmt.Errorf("sherpa-onnx 识别失败：%s", lastLine(stderr.String(), err))
	}
	res, perr := parseOutput(stdout.Bytes())
	if perr != nil {
		return Result{}, perr
	}
	if strings.TrimSpace(res.Text) == "" {
		return Result{}, ErrNoSpeech
	}
	res.DurationMs = elapsed
	return res, nil
}

// parseOutput 解析 sherpa-onnx-offline 打在 stdout 的 JSON。它每处理一个
// 文件打一行 JSON，取最后一行的 text 字段。
func parseOutput(out []byte) (Result, error) {
	var res Result
	found := false
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var payload struct {
			Text string `json:"text"`
			Lang string `json:"lang"`
		}
		if err := json.Unmarshal([]byte(line), &payload); err != nil {
			continue
		}
		res.Text = payload.Text
		res.Language = strings.Trim(payload.Lang, "<|>")
		found = true
	}
	if !found {
		return Result{}, errors.New("sherpa-onnx 没有返回可解析的结果")
	}
	return res, nil
}

// lastLine 取错误输出里最后一行非空文本，没有时用 err 的说明。
func lastLine(stderr string, err error) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" {
			return s
		}
	}
	return err.Error()
}
