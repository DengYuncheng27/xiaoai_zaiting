# 音乐平台接入与测试

[用户指南](guide.md#切换平台) · [部署 QQ 音乐](setup.md#启用-qq-音乐) · [开发环境](development.md)

家庭默认身份沿用管理员连接的网易云和 QQ 音乐。新增身份各自绑定网易云。本人选歌时使用当前身份，续播时按队列项的点播身份和绑定时间获取音频。每台音箱的队列、浏览器的本机队列和家庭平台偏好相互独立。

## 从一句话到播放

1. `player.Interpret` 把命令转成 `Action`。明确说出平台时保留 `provider`。单曲、预约、歌单和播放控制仍使用同一套语义。
2. 小爱单曲请求走 `music.Services.VoiceSong`。先查口令中的平台，没点名时先查家庭默认平台。每个平台最多验证 3 条同版候选，搜索和权限检查每个平台累计最多 3.5 秒，单次查找总计最多 7 秒。无权、仅试听或缺少整曲时，按歌名、全部歌手（支持别名）、版本和时长核对其他发行条目。时长差不超过 3 秒，缺时长时要求同专辑。必要时用专辑或节目名称补查。元数据相符仍可能存在录音差异。
   新点的单曲没有指定版本且能确定歌手时，所有平台都找不到可用原版才尝试同歌名、同一组歌手的现场版。优先复用搜索结果，缺少候选时按曲库里的完整歌名、歌手和 Live 补查。每个平台在剩余时间内最多再验证 2 条现场版。已有歌曲编号的重试、歌单和续播不会切换到其他版本。
3. 语音预约、歌单及后续的每日推荐保留语音来源标记。每次推歌前校验实际音频，准备阶段失败可以尝试同版整曲。立即点歌时可临时静音，只有音频验证通过后才发暂停、停止和切歌指令。发出这些播放指令后不再因音乐权限切源。找不到整曲时，单曲请求记为「未接管」，语音列表继续尝试后续曲目，限制连续跳过次数和耗时。播放队列和最近播放只在确认成功后更新。网页直接点选、网页指定平台的文字点歌及非零进度续播都锁定原始平台。
4. `Room` 和 `LocalPlayer` 只保存带来源的曲目。`media.Open` 校验音频域名、重定向和 MP3 帧，随后用短期地址提供给音箱或登录浏览器。整曲地址只在内存中短暂复用，绑定歌曲和登录时间，最多 12 条、20 秒，使用一次即移除。平台会话、取流地址和歌词评论都不写入播放清单。
5. 公开歌词和评论按平台和曲目标识分别缓存。网页中的平台选择仅在当前页面会话有效。`POST /api/music/preferred` 才会修改家庭的设置。

## 接入一个新平台

- 在独立包实现 [music.Provider](../internal/music/providers.go) 的 `Name`、`Label`、`Account`、`Browse`、`Resolve`。在 [home.openMusic](../internal/home/platforms.go) 注册。没有连接时不发平台请求。返回的账号状态只包含显示信息和登录时间。换账号后更新登录时间。
- `Browse` 接收 `song`、`search`、`daily`、`liked`、`lists`、`playlist`、`named`、`artist`。返回平台内部编号，统一由路由层加前缀。家庭歌单只接受当前账号能读到的编号。缺少编号的条目计入 `omitted`，不要为它们猜测来源。
- 队列和网页用字符串作为标识。旧版网易云保留十进制编号，其他平台用 `平台:原编号`，例如 `qq:0039MnYb0qxYhV`。歌单同理。`SplitID` 拒绝空值、路径、URL、重复命名和非法字符。原始编号不符合这个格式时，由适配器做可逆映射。媒体文件编号和数字评论编号不能替代曲目主键。
- `Resolve` 只能返回当前账号获准播放的整曲 MP3。补充 [音频来源校验](../internal/online/cdn.go) 和封面 CSP，测试相似域名、用户信息、跨平台重定向、试听片段和格式错误。只提供专有播放器或受保护流的平台，需另行评估播放端能力。
- 扫码登录可实现 `home.link` 的四个方法。绑定接口为 `/api/music/start`、`check`、`cancel`、`unlink`，使用 `?provider=qq` 等参数。家庭默认身份仅允许管理员管理连接。新增身份可在播放器里直接管理网易云连接。禁止把登录凭据放在 URL、浏览器状态、诊断或日志里。新增平台可以实现 `music.Reader` 提供歌词和评论。
- 配置口语名称与平台标记时，检查 `internal/player/command.go`、`music.PlatformLabel`、`web/platforms.js` 和 `web/account.js`。平台切换按钮由服务器返回的已连接平台列表生成。
- 用模拟平台验证账号隔离、同名编号、失败回退、明确指定平台、旧队列恢复、跨平台插队和歌词缓存。用隔离浏览器验证切换与返回时仍显示正确的列表。

## QQ 组件

Docker 默认在同一项目的私有网络中访问 `http://zaiting-qq:3200`。组件没有主机端口，Node 进程以普通用户运行。主服务持有不透明的登录引用，组件保存设备状态、密钥与加密的平台会话。组件只接受列入清单的内部请求，不向浏览器开放通用 API。不要把组件直接暴露给局域网或公网。

本地开发可用一个单独的回环端口启动组件。在仓库根目录运行以下示例，使用 Node.js 22 或 24。

```sh
npm ci --prefix providers/qq --omit=dev --ignore-scripts
ZAITING_QQ_STATE="$PWD/.local/qq-state" PORT=3200 node providers/qq/server.cjs
```

另开终端运行家庭测试实例，使用独立的数据目录。演示模式始终不访问真实平台。

```sh
ZAITING_QQ_API=http://127.0.0.1:3200 go run . -mode home -pair-only=true \
  -listen 127.0.0.1:28563 -origin http://127.0.0.1:28563 -data .local/qq-home
```

## 静音验证

```sh
go test ./internal/qq ./internal/music ./internal/home ./internal/media ./internal/player
docker compose -f compose.yaml -f compose.qq.yaml exec -T app /zaiting -data /data -check -probe-audio
```

第二条需要已经授权的有效家庭连接。它在主机内读取平台数据，报告数量和验证结果，不向小米音箱下发指令。QQ 样本歌曲无整曲时，会再从每日推荐中尝试普通曲目。`qq_media_ready=true` 和 `qq_seek_alignment=true` 说明已取得可解析的 MP3 并能定位音频帧。同时连接两个平台时，`voice_studio_ready` 和 `voice_live_ready` 检查两个语音样本能否取得可定位到 2 分 11 秒的整曲。`alternate=true` 表示从另一平台取得，`unclaimed=true` 表示没有接管。样本的可用性随版权和账号变化。实际音箱出声需要单独验证。
