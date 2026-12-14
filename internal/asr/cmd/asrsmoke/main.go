// Command asrsmoke 是语音输入的手工验证工具：列出输入设备、报告引擎状态，
// 加 -record 时录一段音并把识别结果打出来。它不启动窗口，用来确认原生侧
// 真的能工作。
//
//	go run ./internal/asr/cmd/asrsmoke
//
// 录音要跑在应用包内：包外运行时这个可执行文件没有 Info.plist 里的用途说明，
// macOS 会在打开麦克风时直接结束进程。真实验证请启动应用后点输入卡的麦克风。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"jagent/internal/asr"

	"github.com/egoist/mygo/native"
)

func main() {
	record := flag.Bool("record", false, "录一段音并识别")
	seconds := flag.Int("seconds", 4, "录音秒数")
	locale := flag.String("locale", "", "BCP 47 语言，空表示跟随系统")
	flag.Parse()

	// Flush 让原生侧投递的通知在进程退出前跑完。
	defer native.Flush()

	rec, err := asr.NewRecognizer()
	if err != nil {
		fmt.Println("引擎不可用：", err)
		os.Exit(1)
	}
	devices, err := rec.Devices()
	fmt.Printf("设备：%+v（err=%v）\n", devices, err)
	st, err := rec.Status(context.Background(), *locale)
	fmt.Printf("状态：%+v（err=%v）\n", st, err)

	if !*record {
		return
	}

	// 到时间就调用 Stop，让引擎结束录音并交回已识别的文本。
	timer := time.AfterFunc(time.Duration(*seconds)*time.Second, func() { _ = rec.Stop() })
	defer timer.Stop()
	fmt.Printf("开始录音 %d 秒…\n", *seconds)
	start := time.Now()
	res, err := rec.Transcribe(context.Background(), asr.Options{Locale: *locale}, func(text string) {
		// 冒烟时把中间结果打出来，方便观察流式是否工作。
		fmt.Fprintf(os.Stderr, "partial: %s\n", text)
	})
	if err != nil && !errors.Is(err, asr.ErrNoSpeech) {
		fmt.Println("识别失败：", err)
		os.Exit(1)
	}
	fmt.Printf("用时 %v，文本：%q\n", time.Since(start).Round(time.Millisecond), res.Text)
}
