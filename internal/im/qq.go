package im

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/netproxy"
	"github.com/gorilla/websocket"

	"jagent/internal/logx"
)

// QQ 机器人开放平台的接入参数。取值全部来自官方文档
// （bot.q.qq.com/wiki/develop/api-v2）：
//
//   - 换 access_token：POST /app/getAppAccessToken，body {appId, clientSecret}，
//     返回 {access_token, expires_in}；有效期内重复获取返回同一个值。
//   - 调 OpenAPI：请求头 Authorization: QQBot <access_token>。
//   - 拿网关：GET /gateway/bot，返回 {url, shards, session_start_limit}。
//   - 收消息：WebSocket 网关，Hello(op10) 给 heartbeat_interval，
//     Identify(op2) 带 token "QQBot <token>"、intents、shard；
//     群里被 @ 的事件是 GROUP_AT_MESSAGE_CREATE，单聊是 C2C_MESSAGE_CREATE，
//     两者都由 GROUP_AND_C2C_EVENT (1<<25) 订阅。
//   - 发消息：POST /v2/groups/{group_openid}/messages 与
//     POST /v2/users/{user_openid}/messages，body 为 msg_type=0 + content，
//     被动回复要带事件的 d.id 作 msg_id，并用 msg_seq 去重。
//
// 官方文档明确：业务错误放在响应体的 err_code 里，HTTP 码可能仍是 200，
// 所以判断失败只看 err_code，不看 HTTP 状态。
const (
	// qqAPIBase 是 OpenAPI 与 access_token 的统一地址。
	qqAPIBase = "https://api.bot.qq.com"
	// qqTokenPath 是换取 access_token 的接口。
	qqTokenPath = "/app/getAppAccessToken"
	// qqGatewayPath 是获取带分片 WSS 接入点的接口。
	qqGatewayPath = "/gateway/bot"
	// qqIntentGroupAndC2C 订阅群内 @ 机器人与单聊消息，官方文档里的
	// GROUP_AND_C2C_EVENT，1<<25。
	qqIntentGroupAndC2C = 1 << 25
	// qqShard 单连接不分片。协议要求 shard 恒为 [id, count]。
	qqShardID    = 0
	qqShardCount = 1
	// qqTextLimit 是单条文本的保守上限。官方文档只说超限返回
	// 40054007「消息长度超限」，没有给出确切字数，因此取偏小的值。
	qqTextLimit = 1500
	// qqMaxReplyChunks 是同一条被动消息最多能回几次。官方文档：单聊每条消息
	// 最多回复 4 次，群聊 5 次；取较小的 4，保证群聊与单聊都不会撞上限。
	qqMaxReplyChunks = 4
	// qqRESTTimeout 覆盖一次 REST 调用（换 token / 拿网关 / 发消息）。
	qqRESTTimeout = 30 * time.Second
	// qqHandshakeTimeout 是 WebSocket 握手的超时。
	qqHandshakeTimeout = 15 * time.Second
	// qqRetryDelay 是网关断线或 REST 抖动后的重连间隔。适配器自己退避，
	// 不向上抛，否则运行时会把整条通道判为失败并停止。
	qqRetryDelay = 5 * time.Second
	// qqTokenRefreshSkew 是提前刷新 access_token 的余量。官方说明上一枚
	// token 在临过期 60 秒内仍有效，这里按同一量级提前换。
	qqTokenRefreshSkew = 60 * time.Second
	// qqHeartbeatMargin 是读超时在心跳周期之外的余量。
	qqHeartbeatMargin = 10 * time.Second
	// qqDefaultHeartbeat 是 Hello 没给 interval 时的兜底周期，取官方示例值。
	qqDefaultHeartbeat = 45 * time.Second
	// qqChatPrefixGroup 与 qqChatPrefixUser 是 ChatID 的场景前缀，见
	// qqChatIDOf 与 parseQQChatID。
	qqChatPrefixGroup = "group:"
	qqChatPrefixUser  = "user:"
)

// QQ 网关 opcode，取自官方「OpCode 含义」表。
const (
	qqOpDispatch       = 0
	qqOpHeartbeat      = 1
	qqOpIdentify       = 2
	qqOpResume         = 6
	qqOpReconnect      = 7
	qqOpInvalidSession = 9
	qqOpHello          = 10
	qqOpHeartbeatACK   = 11
)

// QQ 网关关闭码，取自官方 WebSocket 错误码表与官方 SDK botgo 的常量。
const (
	qqCloseAuthFail   = 4004 // 身份校验失败，需要换 token 重连
	qqCloseBotOffline = 4914 // 机器人已下架
	qqCloseBotBanned  = 4915 // 机器人被封禁
)

// qqTokenErrorCodes 是换 token 时「重试也不会成功」的业务错误码，取自官方
// 「获取访问凭证」页的错误码表。
var qqTokenErrorCodes = map[int]string{
	100007: "AppID 无效或机器人状态异常",
	100016: "AppID 或 ClientSecret 不正确",
	10004:  "AppID 对应的机器人不存在",
}

// QQAdapter 是 QQ 机器人开放平台的适配器。
//
// 与飞书一样是「官方长连接收、REST 发」，但它自己维护 WebSocket：握手、
// 心跳、断线重连与 resume 都在本文件里，不引入官方 SDK。
//
// 凭据只出现在请求头与 Identify 的 token 字段里，错误文案只带方法名。
type QQAdapter struct {
	// AppID 与 AppSecret 来自 QQ 开放平台管理端。
	AppID     string
	AppSecret string
	// AccountName 是通道显示名。
	AccountName string
	// SessionID 与 Seq 是网关的恢复游标：断线后带它们发 Resume，
	// 网关会补发漏掉的事件。持久化由运行时负责。
	SessionID string
	Seq       *int64
	// Client 是 REST 客户端；为零时按需构造带系统代理的客户端。
	Client *http.Client
	// BaseURL 覆盖 REST 根地址，测试用它指向 httptest；为空时用官方地址。
	BaseURL string
	// GatewayURL 覆盖 WebSocket 地址，测试用它指向本地测试服务器；
	// 为空时向 /gateway/bot 询问。
	GatewayURL string

	mu     sync.Mutex
	token  string
	expiry time.Time
}

// Platform 实现 Adapter。
func (a *QQAdapter) Platform() Platform { return PlatformQQ }

// Start 实现 Adapter：维持一条到 QQ 网关的 WebSocket，把消息推进 out，
// 直到 ctx 结束。断线、心跳超时、会话失效都由本方法自己重连。
func (a *QQAdapter) Start(ctx context.Context, out chan<- Inbound) error {
	if strings.TrimSpace(a.AppID) == "" || strings.TrimSpace(a.AppSecret) == "" {
		return errors.New("QQ 缺少 AppID 或 AppSecret")
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		err := a.runSession(ctx, out)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			var fatal *qqFatalError
			if errors.As(err, &fatal) {
				// 凭据错误、机器人被封禁这类问题重试永远不成功，交给运行时
				// 把通道标为失败，避免每 5 秒刷一次同样的错误。
				return err
			}
			logx.Warnf("im", "QQ %s 网关断开：%s", a.AccountName, logx.SafeError(err))
		}
		if !sleepContext(ctx, qqRetryDelay) {
			return nil
		}
	}
}

// Send 实现 Adapter：按 ChatID 的场景前缀选群聊或单聊接口发文本。
//
// 被动回复要带触发消息的 id 作 msg_id；同一条 msg_id 的多次回复必须用不同
// msg_seq，否则平台判为重复（40054005）。这里拿分片序号当 msg_seq。
func (a *QQAdapter) Send(ctx context.Context, msg Outbound) error {
	if strings.TrimSpace(a.AppID) == "" || strings.TrimSpace(a.AppSecret) == "" {
		return errors.New("QQ 缺少 AppID 或 AppSecret")
	}
	text := strings.TrimRight(msg.Text, "\n")
	if strings.TrimSpace(text) == "" {
		return nil
	}
	kind, id, err := parseQQChatID(msg.ChatID)
	if err != nil {
		return err
	}
	path := qqUserMessagePath(id)
	if kind == qqChatKindGroup {
		path = qqGroupMessagePath(id)
	}
	chunks := splitByRunes(text, qqTextLimit)
	// 被动回复有次数上限（单聊 4、群聊 5），超出的分片发出去也会被平台拒绝，
	// 因此截断并明确标注——与 im.reply 的截断口径一致，不让用户以为内容完整。
	if msg.ReplyTo != "" && len(chunks) > qqMaxReplyChunks {
		chunks = append(chunks[:qqMaxReplyChunks-1], "…（回复过长，已截断）")
	}
	for i, chunk := range chunks {
		body := map[string]any{
			"msg_type": 0,
			"content":  chunk,
		}
		if msg.ReplyTo != "" {
			body["msg_id"] = msg.ReplyTo
			// msg_seq 从 1 开始；分片之间必须不同，否则第二条被判重。
			body["msg_seq"] = i + 1
		}
		if err := a.post(ctx, path, body); err != nil {
			return err
		}
	}
	return nil
}

// qqChatKind 是 ChatID 的场景，决定发消息走群聊还是单聊接口。
type qqChatKind int

const (
	qqChatKindUser qqChatKind = iota
	qqChatKindGroup
)

// qqChatIDOf 拼出带场景前缀的 ChatID。群聊与单聊的 openid 是两套命名空间，
// 只用 id 无法判断该走哪个发消息接口，因此把场景编进 ChatID。
func qqChatIDOf(kind qqChatKind, id string) string {
	if kind == qqChatKindGroup {
		return qqChatPrefixGroup + id
	}
	return qqChatPrefixUser + id
}

// parseQQChatID 拆开 ChatID 的场景前缀。没有受支持的前缀时报错，不猜：
// 猜错会往错误的接口发，宁可让运行时把失败原因显示出来。
func parseQQChatID(chatID string) (qqChatKind, string, error) {
	switch {
	case strings.HasPrefix(chatID, qqChatPrefixGroup):
		id := strings.TrimPrefix(chatID, qqChatPrefixGroup)
		if id == "" {
			return 0, "", errors.New("QQ 群聊 ChatID 为空")
		}
		return qqChatKindGroup, id, nil
	case strings.HasPrefix(chatID, qqChatPrefixUser):
		id := strings.TrimPrefix(chatID, qqChatPrefixUser)
		if id == "" {
			return 0, "", errors.New("QQ 单聊 ChatID 为空")
		}
		return qqChatKindUser, id, nil
	}
	return 0, "", fmt.Errorf("QQ ChatID 缺少场景前缀：%q", chatID)
}

// qqGroupMessagePath 返回群聊发消息路径。
func qqGroupMessagePath(groupOpenID string) string {
	return "/v2/groups/" + groupOpenID + "/messages"
}

// qqUserMessagePath 返回单聊发消息路径。
func qqUserMessagePath(userOpenID string) string {
	return "/v2/users/" + userOpenID + "/messages"
}

// qqWSPayload 是网关上下行统一的信封。d 的类型随 op 变化：Hello 是对象、
// 心跳回包是数字、心跳发送是序号或 null，因此保留成原始 JSON 由各处自己解。
type qqWSPayload struct {
	ID string          `json:"id,omitempty"`
	Op int             `json:"op"`
	D  json.RawMessage `json:"d,omitempty"`
	S  *int64          `json:"s,omitempty"`
	T  string          `json:"t,omitempty"`
}

// qqHelloData 是 op 10 Hello 的内容。
type qqHelloData struct {
	HeartbeatInterval int `json:"heartbeat_interval"`
}

// qqReadyData 是鉴权成功后的 READY 事件内容。
type qqReadyData struct {
	SessionID string `json:"session_id"`
}

// qqMessageData 是 C2C_MESSAGE_CREATE 与 GROUP_AT_MESSAGE_CREATE 的 d。
type qqMessageData struct {
	ID          string         `json:"id"`
	Content     string         `json:"content"`
	GroupOpenID string         `json:"group_openid"`
	ChannelID   string         `json:"channel_id"`
	Timestamp   string         `json:"timestamp"`
	MessageType int            `json:"message_type"`
	Author      *qqAuthor      `json:"author"`
	Attachments []qqAttachment `json:"attachments"`
}

// qqAuthor 是消息发送者。群聊给 member_openid，单聊给 user_openid。
type qqAuthor struct {
	ID             string `json:"id"`
	UserOpenID     string `json:"user_openid"`
	MemberOpenID   string `json:"member_openid"`
	UnionOpenID    string `json:"union_openid"`
	Username       string `json:"username"`
	MemberNickname string `json:"member_nickname"`
	Bot            bool   `json:"bot"`
}

// qqAttachment 是消息附件，非文本消息据此给出占位说明。
type qqAttachment struct {
	URL         string `json:"url"`
	FileName    string `json:"filename"`
	ContentType string `json:"content_type"`
}

// qqFatalError 表示重试也不可能成功的错误（凭据错误、机器人被封禁）。
type qqFatalError struct {
	Reason string
}

// Error 实现 error。
func (e *qqFatalError) Error() string { return e.Reason }

// runSession 跑一轮连接：拿网关、握手、鉴权、收消息，直到连接断开。
//
// 返回 nil 表示需要重连（会话失效、服务端要求重连、正常关闭），返回错误
// 表示这一轮失败；*qqFatalError 会让 Start 直接退出。
func (a *QQAdapter) runSession(ctx context.Context, out chan<- Inbound) error {
	gatewayURL := a.GatewayURL
	if gatewayURL == "" {
		url, err := a.fetchGateway(ctx)
		if err != nil {
			return err
		}
		gatewayURL = url
	}
	dialer := a.wsDialer()
	conn, resp, err := dialer.DialContext(ctx, gatewayURL, nil)
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			// 网关拒绝 token：清掉缓存，下一轮换新的。
			a.clearToken()
		}
		return fmt.Errorf("QQ 网关连接失败：%w", err)
	}
	defer conn.Close()

	// 首包必须是 Hello，它给心跳周期。
	conn.SetReadDeadline(time.Now().Add(qqDefaultHeartbeat + qqHeartbeatMargin))
	hello, err := readQQPayload(conn)
	if err != nil {
		return fmt.Errorf("QQ 网关读取 Hello 失败：%w", err)
	}
	if hello.Op != qqOpHello {
		return fmt.Errorf("QQ 网关首个消息不是 Hello（op=%d）", hello.Op)
	}
	var helloData qqHelloData
	if len(hello.D) > 0 {
		_ = json.Unmarshal(hello.D, &helloData)
	}
	interval := time.Duration(helloData.HeartbeatInterval) * time.Millisecond
	if interval <= 0 {
		interval = qqDefaultHeartbeat
	}
	// 心跳要等 Hello 拿到周期后才能开始；连接关闭后随之取消。
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	// gorilla 的连接只允许一个并发写者：心跳与 Identify/Resume 都要写，
	// 因此用同一个写锁串行化。读只有本协程一处。
	writer := &qqWSWriter{conn: conn}
	// ctx 结束时关掉连接，让阻塞在 ReadMessage 上的本协程立刻返回。
	stopCloser := context.AfterFunc(sessionCtx, func() {
		_ = conn.Close()
	})
	defer stopCloser()

	if err := a.authenticate(ctx, writer); err != nil {
		return err
	}
	// 官方流程是先 Identify 再按周期心跳，因此鉴权成功后才起心跳协程。
	go a.heartbeatLoop(sessionCtx, writer, interval)
	// 鉴权后心跳周期已知，读超时按它放宽：超过一个周期没有心跳回包就认为
	// 连接已死，比无限等一个半开连接好。
	conn.SetReadDeadline(time.Now().Add(interval + qqHeartbeatMargin))

	for {
		if ctx.Err() != nil {
			return nil
		}
		payload, err := readQQPayload(conn)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var closeErr *websocket.CloseError
			if errors.As(err, &closeErr) {
				switch closeErr.Code {
				case qqCloseBotOffline, qqCloseBotBanned:
					return &qqFatalError{Reason: fmt.Sprintf("QQ 机器人不可用（关闭码 %d），请检查开放平台上的机器人状态", closeErr.Code)}
				case qqCloseAuthFail:
					// token 失效：清缓存，重连时换新的。
					a.clearToken()
					return fmt.Errorf("QQ 网关鉴权失败（关闭码 %d）", closeErr.Code)
				}
			}
			return fmt.Errorf("QQ 网关读取失败：%w", err)
		}
		// 每次收到数据都续读超时：心跳回包或事件都算活着。
		conn.SetReadDeadline(time.Now().Add(interval + qqHeartbeatMargin))

		switch payload.Op {
		case qqOpDispatch:
			handled := a.dispatch(ctx, payload, out)
			// 游标必须在消息交给上层之后才推进：先推进后处理会让处理失败
			// 的事件在 resume 时被永久跳过。
			if handled && payload.S != nil {
				a.setSeq(*payload.S)
			}
		case qqOpHeartbeatACK:
			// 什么都不用做，读超时已经续上。
		case qqOpReconnect:
			// 服务端要求重连，保留 session 与 seq，下一轮走 Resume。
			return nil
		case qqOpInvalidSession:
			// 会话失效：清掉恢复游标，下一轮重新 Identify。
			a.resetSession()
			return nil
		}
	}
}

// authenticate 发 Identify 或 Resume。有可用会话时优先 Resume，网关会补发
// 漏掉的事件；否则发 Identify 建新会话。
func (a *QQAdapter) authenticate(ctx context.Context, writer *qqWSWriter) error {
	token, err := a.ensureToken(ctx)
	if err != nil {
		return err
	}
	if sessionID, seq := a.cursor(); sessionID != "" {
		payload := map[string]any{
			"op": qqOpResume,
			"d": map[string]any{
				"token":      "QQBot " + token,
				"session_id": sessionID,
				"seq":        seq,
			},
		}
		logx.Verbosef("im", "QQ %s Resume session=%q seq=%d", a.AccountName, sessionID, seq)
		return writer.Write(payload)
	}
	payload := map[string]any{
		"op": qqOpIdentify,
		"d": map[string]any{
			"token":   "QQBot " + token,
			"intents": qqIntentGroupAndC2C,
			"shard":   []int{qqShardID, qqShardCount},
			"properties": map[string]string{
				"$os":      "linux",
				"$browser": "jagent",
				"$device":  "jagent",
			},
		},
	}
	logx.Verbosef("im", "QQ %s Identify intents=%d", a.AccountName, qqIntentGroupAndC2C)
	return writer.Write(payload)
}

// dispatch 处理一条 Dispatch 事件。返回 true 表示这条事件已被处理（或确实
// 被有意丢弃），可以推进游标；返回 false 表示消息还没交给上层（ctx 结束），
// 此时不能推进。
func (a *QQAdapter) dispatch(ctx context.Context, payload qqWSPayload, out chan<- Inbound) bool {
	switch payload.T {
	case "READY":
		var ready qqReadyData
		if len(payload.D) > 0 {
			_ = json.Unmarshal(payload.D, &ready)
		}
		a.setSession(ready.SessionID)
		logx.Noticef("im", "QQ %s 已连接 session=%q", a.AccountName, ready.SessionID)
		return true
	case "RESUMED":
		sessionID, _ := a.cursor()
		logx.Noticef("im", "QQ %s 已恢复会话 session=%q", a.AccountName, sessionID)
		return true
	case "C2C_MESSAGE_CREATE", "GROUP_AT_MESSAGE_CREATE":
		var data qqMessageData
		if len(payload.D) > 0 {
			if err := json.Unmarshal(payload.D, &data); err != nil {
				logx.Warnf("im", "QQ %s 消息解析失败：%s", a.AccountName, logx.SafeError(err))
				// 解析失败的事件推进游标：它永远解析不出来，卡在这里只会
				// 让后续事件也处理不了。
				return true
			}
		}
		msg := convertQQMessage(payload.T, &data, a.AccountName)
		if msg == nil {
			return true
		}
		select {
		case out <- *msg:
			return true
		case <-ctx.Done():
			return false
		}
	}
	// 订阅了 1<<25 也可能收到同一 intent 下的其他事件，不关心但要推进游标。
	return true
}

// heartbeatLoop 按周期发心跳，d 是最近收到的事件序号；还没收到过时为 null。
func (a *QQAdapter) heartbeatLoop(ctx context.Context, writer *qqWSWriter, interval time.Duration) {
	if interval <= 0 {
		interval = qqDefaultHeartbeat
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// 没有游标时 d 显式写 null，这是官方要求的首次连接形状。
			var d any
			if seq, ok := a.seq(); ok {
				d = seq
			}
			if err := writer.Write(map[string]any{"op": qqOpHeartbeat, "d": d}); err != nil {
				return
			}
		}
	}
}

// qqWSWriter 串行化对同一条 WebSocket 的写：心跳协程与鉴权在同一个连接上
// 都要写，gorilla 只允许一个并发写者。
type qqWSWriter struct {
	mu   sync.Mutex
	conn *websocket.Conn
}

// Write 写一帧 JSON。
func (w *qqWSWriter) Write(payload any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.conn.WriteJSON(payload)
}

// readQQPayload 读一帧并解出信封。
func readQQPayload(conn *websocket.Conn) (qqWSPayload, error) {
	var payload qqWSPayload
	_, data, err := conn.ReadMessage()
	if err != nil {
		return payload, err
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return payload, err
	}
	return payload, nil
}

// setSession 记录 READY 给的会话 id。
func (a *QQAdapter) setSession(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.SessionID = id
}

// setSeq 推进事件游标。
func (a *QQAdapter) setSeq(seq int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Seq = &seq
}

// resetSession 清掉恢复游标。
func (a *QQAdapter) resetSession() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.SessionID = ""
	a.Seq = nil
}

// cursor 返回恢复游标快照，供运行时写盘与 Resume 使用。Seq 为零值时用 0。
func (a *QQAdapter) cursor() (string, int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var seq int64
	if a.Seq != nil {
		seq = *a.Seq
	}
	return a.SessionID, seq
}

// setCursor 装回持久化的恢复游标，供运行时启动时调用。
func (a *QQAdapter) setCursor(sessionID string, seq *int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.SessionID = sessionID
	a.Seq = seq
}

// seq 返回是否已有事件游标及其值。首次连接时没有游标，心跳要发 null。
func (a *QQAdapter) seq() (int64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Seq == nil {
		return 0, false
	}
	return *a.Seq, true
}

// fetchGateway 调 /gateway/bot 拿 WebSocket 地址。
func (a *QQAdapter) fetchGateway(ctx context.Context) (string, error) {
	token, err := a.ensureToken(ctx)
	if err != nil {
		return "", err
	}
	reqCtx, cancel := context.WithTimeout(ctx, qqRESTTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, a.apiBase()+qqGatewayPath, nil)
	if err != nil {
		return "", fmt.Errorf("QQ gateway 请求构造失败：%w", err)
	}
	req.Header.Set("Authorization", "QQBot "+token)
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("QQ gateway 请求失败：%w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("QQ gateway 响应读取失败：%w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		a.clearToken()
		return "", errors.New("QQ gateway 鉴权失败：Authorization 被拒绝")
	}
	if resp.StatusCode >= 400 {
		return "", &qqAPIError{Method: "gateway", Status: resp.StatusCode, Message: qqErrMessage(data)}
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("QQ gateway 响应不是合法 JSON：%w", err)
	}
	if strings.TrimSpace(out.URL) == "" {
		return "", errors.New("QQ gateway 响应缺少 url")
	}
	logx.Verbosef("im", "QQ %s 网关地址 %s", a.AccountName, logx.SafeURL(out.URL))
	return out.URL, nil
}

// ensureToken 返回可用的 access_token，必要时换一枚新的。
//
// 官方说明有效期内重复获取返回同一个值，且临过期 60 秒内会给出新值，
// 因此按 expires_in 提前 qqTokenRefreshSkew 刷新即可。
func (a *QQAdapter) ensureToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	if a.token != "" && time.Now().Before(a.expiry) {
		token := a.token
		a.mu.Unlock()
		return token, nil
	}
	a.mu.Unlock()

	reqCtx, cancel := context.WithTimeout(ctx, qqRESTTimeout)
	defer cancel()
	raw, err := json.Marshal(map[string]string{
		"appId":        a.AppID,
		"clientSecret": a.AppSecret,
	})
	if err != nil {
		return "", fmt.Errorf("QQ token 参数编码失败：%w", err)
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, a.apiBase()+qqTokenPath, bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("QQ token 请求构造失败：%w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("QQ token 请求失败：%w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("QQ token 响应读取失败：%w", err)
	}
	var body struct {
		AccessToken string          `json:"access_token"`
		ExpiresIn   json.RawMessage `json:"expires_in"`
		Code        int             `json:"code"`
		Message     string          `json:"message"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return "", fmt.Errorf("QQ token 响应不是合法 JSON：%w", err)
	}
	// 业务错误即使 HTTP 200 也要看 code，这是官方明确要求的判断方式。
	if body.Code != 0 {
		reason, known := qqTokenErrorCodes[body.Code]
		if !known {
			reason = strings.TrimSpace(body.Message)
			if reason == "" {
				reason = "code=" + strconv.Itoa(body.Code)
			}
		}
		return "", &qqFatalError{Reason: fmt.Sprintf("QQ 换取 access_token 失败：%s（code=%d）", reason, body.Code)}
	}
	if strings.TrimSpace(body.AccessToken) == "" {
		return "", errors.New("QQ token 响应缺少 access_token")
	}
	ttl := qqTokenTTL(body.ExpiresIn)
	expiry := time.Now().Add(ttl - qqTokenRefreshSkew)
	a.mu.Lock()
	a.token = body.AccessToken
	a.expiry = expiry
	a.mu.Unlock()
	logx.Verbosef("im", "QQ %s 已换取 access_token ttl=%s", a.AccountName, ttl)
	return body.AccessToken, nil
}

// clearToken 丢掉缓存的 token，下次 ensureToken 会重新换。
func (a *QQAdapter) clearToken() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.token = ""
	a.expiry = time.Time{}
}

// qqTokenTTL 解析 expires_in。官方示例把它写成字符串 "7200"，但字段语义是
// 数字，两种都接受。
func qqTokenTTL(raw json.RawMessage) time.Duration {
	if len(raw) == 0 {
		return 2 * time.Hour
	}
	var asString string
	if err := json.Unmarshal(raw, &asString); err == nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(asString), 10, 64); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	var asNumber float64
	if err := json.Unmarshal(raw, &asNumber); err == nil && asNumber > 0 {
		return time.Duration(asNumber) * time.Second
	}
	return 2 * time.Hour
}

// post 调一个 OpenAPI 接口。method 只用于错误文案，不含凭据。
func (a *QQAdapter) post(ctx context.Context, path string, body map[string]any) error {
	token, err := a.ensureToken(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("QQ %s 参数编码失败：%w", path, err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, qqRESTTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, a.apiBase()+path, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("QQ %s 请求构造失败：%w", path, err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", "QQBot "+token)
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("QQ %s 请求失败：%w", path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("QQ %s 响应读取失败：%w", path, err)
	}
	var env struct {
		ErrCode int    `json:"err_code"`
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(data, &env)
	if resp.StatusCode == http.StatusUnauthorized {
		a.clearToken()
	}
	if resp.StatusCode >= 400 || env.ErrCode != 0 || env.Code != 0 {
		code := env.ErrCode
		if code == 0 {
			code = env.Code
		}
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = "HTTP " + strconv.Itoa(resp.StatusCode)
		}
		return &qqAPIError{Method: path, Status: resp.StatusCode, Code: code, Message: msg}
	}
	return nil
}

// qqErrMessage 从错误响应里取一段可读文案，不含凭据。
func qqErrMessage(data []byte) string {
	var env struct {
		ErrCode int    `json:"err_code"`
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return "HTTP 响应不可解析"
	}
	msg := strings.TrimSpace(env.Message)
	if msg == "" {
		code := env.ErrCode
		if code == 0 {
			code = env.Code
		}
		if code != 0 {
			return "err_code=" + strconv.Itoa(code)
		}
		return "HTTP 响应未给出原因"
	}
	return msg
}

// qqAPIError 是 OpenAPI 返回的业务错误。
type qqAPIError struct {
	Method  string
	Status  int
	Code    int
	Message string
}

// Error 实现 error。只带方法名与平台给的原因，不带 token。
func (e *qqAPIError) Error() string {
	if e.Code != 0 {
		return fmt.Sprintf("QQ %s 失败（err_code=%d）：%s", e.Method, e.Code, e.Message)
	}
	return fmt.Sprintf("QQ %s 失败（HTTP %d）：%s", e.Method, e.Status, e.Message)
}

// apiBase 返回 REST 根地址。
func (a *QQAdapter) apiBase() string {
	if a.BaseURL != "" {
		return a.BaseURL
	}
	return qqAPIBase
}

// httpClient 返回 REST 客户端，走系统代理。
func (a *QQAdapter) httpClient() *http.Client {
	if a.Client != nil {
		return a.Client
	}
	return &http.Client{Transport: netproxy.Transport(), Timeout: qqRESTTimeout}
}

// wsDialer 返回 WebSocket 拨号器，同样走系统代理。
func (a *QQAdapter) wsDialer() *websocket.Dialer {
	return &websocket.Dialer{
		Proxy:            netproxy.Proxy,
		HandshakeTimeout: qqHandshakeTimeout,
	}
}

// convertQQMessage 把一条 QQ 消息事件规整成 Inbound。
//
// eventType 决定 ChatID 的场景前缀：群聊事件用 group_openid 走群接口，单聊
// 事件用发送者的 openid 走单聊接口。机器人自己的消息跳过。
func convertQQMessage(eventType string, data *qqMessageData, account string) *Inbound {
	if data == nil {
		return nil
	}
	author := data.Author
	if author != nil && author.Bot {
		return nil
	}
	group := eventType == "GROUP_AT_MESSAGE_CREATE"
	chatID := ""
	userID := ""
	userName := ""
	if author != nil {
		// 群聊里群成员身份是 member_openid，单聊里是 user_openid。
		userID = strings.TrimSpace(author.MemberOpenID)
		if userID == "" {
			userID = strings.TrimSpace(author.UserOpenID)
		}
		if userID == "" {
			userID = strings.TrimSpace(author.ID)
		}
		userName = strings.TrimSpace(author.MemberNickname)
		if userName == "" {
			userName = strings.TrimSpace(author.Username)
		}
	}
	if group {
		if strings.TrimSpace(data.GroupOpenID) == "" {
			return nil
		}
		chatID = qqChatIDOf(qqChatKindGroup, strings.TrimSpace(data.GroupOpenID))
	} else {
		if userID == "" {
			return nil
		}
		chatID = qqChatIDOf(qqChatKindUser, userID)
	}
	text := strings.TrimSpace(data.Content)
	if text == "" {
		text = qqPlaceholder(data)
	}
	return &Inbound{
		Platform:  PlatformQQ,
		Account:   account,
		ChatID:    chatID,
		UserID:    userID,
		UserName:  userName,
		Text:      text,
		MessageID: strings.TrimSpace(data.ID),
		At:        qqParseTime(data.Timestamp),
	}
}

// qqPlaceholder 给非文本消息一句说明，与另外三个平台一致。
func qqPlaceholder(data *qqMessageData) string {
	for _, att := range data.Attachments {
		switch {
		case strings.HasPrefix(att.ContentType, "image/"):
			return "[图片]"
		case strings.HasPrefix(att.ContentType, "video/"):
			return "[视频]"
		case att.ContentType == "voice":
			return "[语音]"
		case att.ContentType == "file":
			return "[文件]"
		}
	}
	if len(data.Attachments) > 0 {
		return "[附件]"
	}
	if data.MessageType != 0 {
		return "[非文本消息]"
	}
	return "[非文本消息]"
}

// qqParseTime 解析 RFC3339 时间戳；解析不了就用当前时间。
func qqParseTime(raw string) time.Time {
	if strings.TrimSpace(raw) == "" {
		return time.Now()
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t
	}
	return time.Now()
}
