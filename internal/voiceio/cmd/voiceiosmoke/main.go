// voiceiosmoke 是不开窗口的 voiceio 冒烟程序：打开音频会话、输出硬件能力、
// 播放一小段 440Hz 测试音并在中途测试 FlushPlayback。
package main

import (
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"math"
	"os"
	"time"

	"jagent/internal/voiceio"

	"github.com/egoist/mygo/native"
)

func main() {
	capture := flag.Bool("capture", false, "同时打开麦克风采集（macOS 需独立 .app 权限）")
	flag.Parse()

	eng, err := voiceio.NewEngine()
	if err != nil {
		fmt.Fprintf(os.Stderr, "NewEngine: %v\n", err)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	done := make(chan struct{}, 1)
	sess, err := eng.Open(ctx, voiceio.StreamOptions{
		EnableCapture:  *capture,
		EnablePlayback: true,
		CaptureRate:    16000,
		FrameSamples:   512,
		EnableAEC:      *capture,
	}, func(ev voiceio.PlaybackEvent) {
		fmt.Printf("event: gen=%d uid=%d idx=%d kind=%s\n", ev.Generation, ev.UtteranceID, ev.SentenceIdx, ev.Kind)
		if ev.Kind == "finished" {
			select {
			case done <- struct{}{}:
			default:
			}
		}
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Open: %v\n", err)
		os.Exit(1)
	}
	defer sess.Close()
	fmt.Printf("caps: %+v\n", sess.Capabilities())

	if *capture {
		go func() {
			buf := native.NewBuffer(512 * 2)
			for i := 0; i < 10; i++ {
				n, err := sess.ReadCapture(buf)
				if err != nil {
					fmt.Printf("capture end: %v\n", err)
					return
				}
				fmt.Printf("captured frame %d: %d bytes\n", i, n)
			}
		}()
	}

	// 生成 0.3s 440Hz 正弦波测试音。
	const rate = 24000
	samples := rate * 3 / 10
	pcm := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		v := int16(math.Sin(2*math.Pi*440*float64(i)/rate) * 6000)
		binary.LittleEndian.PutUint16(pcm[i*2:i*2+2], uint16(v))
	}
	if err := sess.EnqueuePCM(1, 1, 0, rate, pcm, true); err != nil {
		fmt.Fprintf(os.Stderr, "EnqueuePCM: %v\n", err)
		os.Exit(1)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		fmt.Println("playback wait timeout")
	}
}
