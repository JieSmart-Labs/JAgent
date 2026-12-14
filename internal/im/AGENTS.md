# internal/im

消息通道包。把 Telegram、微信（iLink）、飞书、QQ 接成一套统一接口。

## 三层结构

| 文件 | 职责 |
|---|---|
| `adapter.go` | 契约：`Platform`/`Inbound`/`Outbound`/`Adapter`/`State`/`Status` |
| `telegram.go`、`weixin.go`、`feishu.go`、`qq.go` | 平台适配器：只管「收一条文本、发一条文本」 |
| `manager.go` | 通道运行时：启停、状态、游标持久化、收件转发 |

形状参考智谱官方开源的 ZCode（`packages/services/src/bots/`）。

## 边界

- 本包**不** import `internal/app` 与任何 `ui` 包，可以单独测试。
- 本包不读配置文件：`Config` 由调用方（`internal/app`）从 `config.json` 读好再传进来。
- 本包不决定「消息怎么变成回合」：`Manager` 只把 `Inbound` 交给 `onInbound` 回调，
  回合由 `internal/app/im.go` 负责。

## 加一个新平台

1. 在 `adapter.go` 的 `Platform` 常量与 `Label`/`Valid` 里加取值。
2. 新建 `internal/im/<platform>.go`，实现 `Adapter` 的三个方法。
3. 在 `manager.go` 的 `buildAdapter` 与 `loadCursor`/`persistCursor` 里加分支，
   在 `Config`/`Runnable` 与 `Cursors` 里补该平台的字段。
4. 在 `internal/config` 的 `IMChannel` 里补该平台需要的凭据字段（若与既有平台
   语义一致，复用同一字段并在注释里写明，例如 QQ 复用飞书的 AppID/Secret）。
5. 在 `internal/ui/settings/im.go` 的 `imPlatforms` 与编辑器里加字段。
6. 在 `internal/app/im_runtime.go` 的 `imConfigOf` 里把配置字段搬到 `im.Config`。

## 三条硬约束

1. **游标在处理之后推进**。Telegram 的 `offset` 是消费确认点，先推进会让处理失败的
   update 被永久跳过；微信的 `buf` 同理。
2. **客户端请求超时必须明显大于服务端长轮询等待**，且覆盖读响应体的时间。否则半开
   连接会一直占着循环。
3. **token 不能进错误文案**。Telegram 的 token 在 URL 路径里（`logx.SafeURL` 只清
   query，遮不住 path），因此所有错误只带方法名或路径，不拼完整 URL。

## 测试

- 用 `httptest` 起假平台服务，`BaseURL` 指过去，`Client` 用 `server.Client()`。
- 覆盖：消息转换、机器人自身消息过滤、游标推进、长文切分、空正文跳过、鉴权失败
  不重试、token 不出现在错误里。
- `Manager` 的测试用 `fakeAdapter` 与 `buildOverride` 钩子，不碰真实网络。

## 微信扫码登录

`weixin_login.go` 是 iLink 的扫码登录客户端，与收发适配器分开：

1. `Begin` 调 `GET /ilink/bot/get_bot_qrcode?bot_type=3`，拿到码串与**一个 URL**。
   注意服务端返回的 `qrcode_img_content` 是 `https://liteapp.weixin.qq.com/q/...`
   这种链接，不是图片，必须本地编码成二维码才能扫。
2. `Wait` 轮询 `GET /ilink/bot/get_qrcode_status?qrcode=<码串>`。状态接口会
   **挂起 30 秒以上**等手机确认，超时按「仍在等待」处理，不是失败。
3. 状态取值是**实测**的，不是文档：`wait` / `scanned` / `confirmed` / `expired`。
   `confirmed`（手机点确认后）**必须映射成成功**——曾把它错放进 scanned，导致
   用户点完确认后永远停在「已扫码」、token 拿不到。
4. 成功响应带 `bot_token` 与 `ilink_bot_id`。

真机验证：`go test -tags live -run TestLiveWeixinLogin -v ./internal/im/`，
打印扫码链接，人工扫码确认。默认 `go test` 不跑（`//go:build live`）。

## 飞书

`feishu.go` 用官方 Go SDK（`github.com/larksuite/oapi-sdk-go/v3`）：

- 收消息：`ws.Client` 长连接 + `EventDispatcher.OnP2MessageReceiveV1`，SDK 自带
  `WithAutoReconnect`，不需要公网地址。
- 发消息：`Im.V1.Message.Create`，`receive_id_type` 按 id 前缀推断（`oc_` 是
  `chat_id`，其余 `open_id`）；`content` 字段是「JSON 字符串套 JSON」。
- 必须跳过 `sender_type != "user"` 的消息，否则机器人自己的回复会被当成用户输入，
  形成自问自答的死循环。
- 飞书应用侧要求在开放平台开启「长连接」事件订阅并订阅 `im.message.receive_v1`，
  否则连上了也收不到消息。

## QQ

`qq.go` 自己实现官方协议，不引 SDK（官方 botgo/botpy 的 WebSocket 维护停在
2024-12，协议本身在文档里仍在「WebSocket 方式」下有效）。全部字段名、路径与
错误码来自官方文档 `bot.q.qq.com/wiki/develop/api-v2`：

- 换凭证：`POST https://api.bot.qq.com/app/getAppAccessToken`，
  `{appId, clientSecret}` → `{access_token, expires_in}`。**业务错误 HTTP 200
  也在 `code` 里**（100007/100016/10004 等），按 `code` 判成败，这几类重试
  不可能成功，映射成 `qqFatalError` 让运行时停止重连。
- OpenAPI 鉴权头是 `Authorization: QQBot <access_token>`。
- 网关：`GET /gateway/bot` → `url`；WebSocket 首包 Hello(op10) 给
  `heartbeat_interval`，Identify(op2) 带 `token: "QQBot <token>"`、`intents`、
  `shard`。断线走 Resume(op6) 带 `session_id` 与 `seq`。
- 订阅 `GROUP_AND_C2C_EVENT`（`1<<25`）拿 `GROUP_AT_MESSAGE_CREATE` 与
  `C2C_MESSAGE_CREATE`。
- 发消息：`POST /v2/groups/{group_openid}/messages` 或
  `POST /v2/users/{user_openid}/messages`，`msg_type: 0` + `content`。被动回复
  带 `msg_id`，同一 `msg_id` 的多条回复必须用不同 `msg_seq`（判重 40054005）。
  被动回复还有次数上限（单聊 4 次、群聊 5 次），`qqMaxReplyChunks` 取 4，
  超出截断并标注「已截断」，不装作发全了。
- 群/单聊 openid 是两套命名空间，`ChatID` 因此带 `group:`/`user:` 前缀；发消息
  时按前缀选接口，没有前缀直接报错（`parseQQChatID`），不猜。
- 并发：gorilla 只允许一个读协程与一个并发写者。本文件用 `qqWSWriter` 把心跳与
  Identify/Resume 的写串行化；读只有 `runSession` 一处。
- 游标：`session_id` 与 `seq` 在消息交给上层之后才推进（`setSeq`），并由
  `manager.go` 落进 `Cursors.QQSessionID`/`QQSeq`。

## 飞书扫码创建应用

`feishu_login.go` 是设备码流程客户端，与微信扫码登录同一套形态：

1. `Begin` 发 `POST https://accounts.feishu.cn/oauth/v1/app/registration`，
   **Content-Type 必须是 `application/x-www-form-urlencoded`**，参数：
   `action=begin`、`archetype=PersonalAgent`、`auth_method=client_secret`、
   `request_user_info=open_id`。传 JSON 会得到误导性的
   「The app registration request auth method is unsupported.」。
2. 返回 `device_code`、`user_code`、`verification_uri_complete`（创建页地址）、
   `expires_in`（实测 3600 秒）、`interval`（实测 5 秒）。
3. `Wait` 用 `action=poll&device_code=...` 轮询。服务端用 `error` 字段表达状态：
   `authorization_pending`（等）、`slow_down`（放慢，+5 秒）、`access_denied`（取消）、
   `expired_token`（过期）。无 error 且有 `app_id`+`app_secret` 即成功。
4. 创建者 `open_id` 一并返回。

协议来源：飞书官方 Go SDK 的 `scene/registration` 包，已实测可用（2026-12-12）。
