package tools

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"jagent/internal/chat"
	"jagent/internal/tool"
	"jagent/internal/version"

	"github.com/egoist/mygo/netproxy"
)

// 网页工具读取一个 URL。它跟随系统代理，把 HTML 缩减为可读文本，并让结果
// 与其他工具共用同一份预算。

const fetchLimit = 1 << 20

// HTTPClient 承载网页请求。测试把它换成指向本地服务器的客户端。
var HTTPClient = &http.Client{
	Transport: netproxy.Transport(),
	Timeout:   20 * time.Second,
}

// Fetch 用默认 HTTP 客户端抓取网页并转成可读文本。
func Fetch(ctx context.Context, call *chat.ToolCall) tool.Result {
	return FetchWithClient(ctx, call, HTTPClient)
}

// FetchWithClient 用给定的 HTTP 客户端抓取；测试用它替换传输。
func FetchWithClient(ctx context.Context, call *chat.ToolCall, client *http.Client) tool.Result {
	var args struct {
		URL string `json:"url"`
	}
	if err := tool.DecodeArgs(call.Arguments, &args); err != nil {
		return tool.Result{Text: err.Error(), IsError: true}
	}
	raw := strings.TrimSpace(args.URL)
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return tool.Result{Text: "需要一个完整的 http:// 或 https:// URL。", IsError: true}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return tool.Result{Text: fmt.Sprintf("请求 %s：%v", raw, err), IsError: true}
	}
	req.Header.Set("User-Agent", "JAgent/"+version.Number)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.8,*/*;q=0.5")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return tool.Result{Text: "请求已取消。", IsError: true}
		}
		return tool.Result{Text: fmt.Sprintf("请求 %s：%v", raw, err), IsError: true}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, fetchLimit+1))
	if err != nil {
		return tool.Result{Text: fmt.Sprintf("读取 %s：%v", raw, err), IsError: true}
	}
	truncated := false
	if len(body) > fetchLimit {
		body = body[:fetchLimit]
		truncated = true
	}
	contentType := resp.Header.Get("Content-Type")
	text := string(body)
	if strings.Contains(strings.ToLower(contentType), "html") || looksLikeHTML(text) {
		text = htmlToText(text)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n状态：%s\n类型：%s\n\n", raw, resp.Status, contentType)
	b.WriteString(strings.TrimSpace(text))
	if truncated {
		b.WriteString("\n\n…（页面过大，已截断）")
	}
	return tool.Result{Text: b.String()}
}

func looksLikeHTML(text string) bool {
	head := strings.ToLower(text[:min(len(text), 512)])
	return strings.Contains(head, "<!doctype html") || strings.Contains(head, "<html")
}

var (
	htmlCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlDropRe    = regexp.MustCompile(`(?is)<script\b.*?</script>|<style\b.*?</style>|<noscript\b.*?</noscript>|<svg\b.*?</svg>`)
	htmlBreakRe   = regexp.MustCompile(`(?i)</p>|<br\s*/?>|</div>|</li>|</h[1-6]>|</tr>|</table>`)
	htmlTagRe     = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe       = regexp.MustCompile(`[ \t\f\v]+`)
	blankLineRe   = regexp.MustCompile(`\n{3,}`)
)

// htmlToText 保留文字、去掉标记：模型从页面里需要的就这些。
func htmlToText(text string) string {
	text = htmlCommentRe.ReplaceAllString(text, " ")
	text = htmlDropRe.ReplaceAllString(text, " ")
	text = htmlBreakRe.ReplaceAllString(text, "\n")
	text = htmlTagRe.ReplaceAllString(text, " ")
	text = html.UnescapeString(text)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = spaceRe.ReplaceAllString(text, " ")
	text = blankLineRe.ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}
