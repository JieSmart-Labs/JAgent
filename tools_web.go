package main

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

	"github.com/egoist/mygo/netproxy"
)

// The fetch tool reads one URL. It follows the system proxy, reduces HTML to
// readable text, and keeps the result inside the same budget as every other
// tool.

const fetchLimit = 1 << 20

// webHTTPClient carries fetch requests. Tests replace it with a local
// server's client.
var webHTTPClient = &http.Client{
	Transport: netproxy.Transport(),
	Timeout:   20 * time.Second,
}

func (a *app) fetchTool(ctx context.Context, call *toolCall) toolResult {
	var args struct {
		URL string `json:"url"`
	}
	if err := decodeToolArgs(call.Arguments, &args); err != nil {
		return toolResult{Text: err.Error(), IsError: true}
	}
	raw := strings.TrimSpace(args.URL)
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return toolResult{Text: "需要一个完整的 http:// 或 https:// URL。", IsError: true}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return toolResult{Text: fmt.Sprintf("请求 %s：%v", raw, err), IsError: true}
	}
	req.Header.Set("User-Agent", "JAgent/"+appVersion())
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.8,*/*;q=0.5")
	resp, err := webHTTPClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return toolResult{Text: "请求已取消。", IsError: true}
		}
		return toolResult{Text: fmt.Sprintf("请求 %s：%v", raw, err), IsError: true}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, fetchLimit+1))
	if err != nil {
		return toolResult{Text: fmt.Sprintf("读取 %s：%v", raw, err), IsError: true}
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
	return toolResult{Text: b.String()}
}

// fetchHost is the host an always-allow key covers.
func fetchHost(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return parsed.Host
}

func looksLikeHTML(text string) bool {
	head := strings.ToLower(text[:min(len(text), 512)])
	return strings.Contains(head, "<!doctype html") || strings.Contains(head, "<html")
}

var (
	htmlDropRe  = regexp.MustCompile(`(?is)<script\b.*?</script>|<style\b.*?</style>|<noscript\b.*?</noscript>|<svg\b.*?</svg>`)
	htmlBreakRe = regexp.MustCompile(`(?i)</p>|<br\s*/?>|</div>|</li>|</h[1-6]>|</tr>|</table>`)
	htmlTagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe     = regexp.MustCompile(`[ \t\f\v]+`)
	blankLineRe = regexp.MustCompile(`\n{3,}`)
)

// htmlToText keeps the words and drops the markup, which is all a model
// needs from a page.
func htmlToText(text string) string {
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

// appVersion is what the user agent and the MCP client report.
func appVersion() string { return "0.1.0" }
