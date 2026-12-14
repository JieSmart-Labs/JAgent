//go:build live

package im

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestLiveWeixinLogin 走一次真实的微信 iLink 扫码登录。
//
// 需要人工扫码，因此只在 -tags live 下运行：
//
//	go test -tags live -run TestLiveWeixinLogin -v ./internal/im/
//
// 打印出扫码链接后，用手机微信打开该链接（或把它转成二维码扫），在手机上
// 确认。成功后打印 token 长度与 bot id，用于确认整条登录链路真的通。
func TestLiveWeixinLogin(t *testing.T) {
	login := &WeixinLogin{}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	code, err := login.Begin(ctx)
	if err != nil {
		t.Fatalf("取二维码失败：%v", err)
	}
	t.Logf("=== 扫码链接（用微信打开或转二维码）===")
	t.Logf("%s", code.Image)
	t.Logf("期限至 %s", code.ExpiresAt.Format("15:04:05"))

	result := login.Wait(ctx, code.Code, func(r LoginResult) {
		t.Logf("[%s] state=%s msg=%q", time.Now().Format("15:04:05"), r.State, r.Message)
	})
	fmt.Printf("RESULT state=%s token_len=%d botid=%q msg=%q\n",
		result.State, len(result.Token), result.BotID, result.Message)
	if result.State != QRSuccess {
		t.Fatalf("登录未成功：state=%s msg=%s", result.State, result.Message)
	}
	if result.Token == "" {
		t.Fatal("登录成功但 token 为空")
	}
}
