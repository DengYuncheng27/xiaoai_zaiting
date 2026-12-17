# 在听的开发与验证

## 日常开发

新功能从稳定主干单独开发，通过本地验证后进入 Mac mini 体验版。只有[按功能验收](releases.md#按功能验收)且在稳定主干上独立回归通过的功能才合入主干。分支、工作目录和部署流程见[并行开发与发布](releases.md)。

仓库是独立的 Go 模块。默认运行一个服务，包含 Go 嵌入的 HTML、CSS、JavaScript 和本地示例封面。无需单独托管前端。Go 版本要求见 `go.mod`。Node 用于测试、重建示例封面和重新打包逐字歌词组件。启用 QQ 音乐时还需运行[独立的 Node 组件](setup.md#启用-qq-音乐)。全屋组合中有小爱音箱时需另行运行[妙播发送端](../extras/miplay/README.md)。仅组合电脑输出时，安装[电脑接收程序](../cmd/zaiting-output/README.md)即可。

```sh
go run . -mode demo -listen 127.0.0.1:18562
```

访问本机的 `http://127.0.0.1:18562`。默认是静音演示，使用两间模拟房间和 20 首示例元数据。播放和进度会前进，浏览器和实体音箱都不会出声。演示不读家庭数据、不请求云端。预览时不要把端口绑定到对外接口。

在这台 Windows 工作区里可以运行以下命令，使用项目目录里的本地工具链。其他电脑可直接使用已安装的 Go。

```powershell
$env:Path = "$PWD\.local\go\bin;$env:Path"
$env:GOCACHE = "$PWD\.local\cache"
$env:GOMODCACHE = "$PWD\.local\modules"
$env:GOMAXPROCS = "2"
go run . -mode demo
```

## 改动从哪里开始

[体验设计和验收](experience.md)记录了各个页面从哪里进入、操作后显示什么、如何返回，以及哪些行为要跨设备验证。

| 要改的体验 | 代码入口 |
| --- | --- |
| 首页、播放按钮、选音箱与唱机 | `web/remote.js`、`web/player.css`、`web/turntable.css` |
| 返回、面板、选项菜单和提示 | `web/layers.js`、`web/ui.js`、`web/choices.js`、`web/choices.css` |
| 设备菜单、连接状态和个人常用 | `web/devices.js`、`web/device-menu.js`、`web/device-menu.css`、`tests/device-picker.mjs` |
| 进度预览、拖动、音量与键盘跳转 | `web/seek.js`、`web/volume.js`、`web/app.js` |
| 本机音频和队列 | `web/local.js`、`web/local-queue.js`、`internal/home/local.go`、`internal/media/browser.go` |
| 设备配对、自动发现和延迟校准 | `web/outputs.js`、`internal/home/outputs.go`、`internal/output`、`cmd/zaiting-output`、`internal/media/mixed.go` |
| 全屋播放、组合音量和发送端 | `web/group.js`、`internal/home/group.go`、`internal/home/sender.go`、`internal/media/miplay.go`、`extras/miplay` |
| 诊断与回看 | `internal/diagnostic`、`internal/player/diagnostic.go`、`web/trace.js`、`web/flow.js`、`web/diagnostics.js` |
| 歌词同步、翻译与评论 | `web/reading.js`、`web/lrc.js`、`web/singing.js`、`web/reading.css`、`internal/home/reading.go`、`internal/online/reading.go`、`internal/online/lyric_match.go` |
| 歌单顺序与循环模式 | `internal/player/mode.go`、`web/local-queue.js`、`web/modes.js` |
| 音乐库页面、分类浏览与返回位置 | `web/browse.js`、`web/browse.css` |
| 顶栏搜索与文字指令 | `web/search.js`、`web/search.css`、`web/browse.js` |
| 歌曲行和待播列表 | `web/library.js`、`web/queue.css` |
| 手机播放器与手势 | `web/mobile.js`、`web/mobile.css` |
| 私人电台与随便听听 | `web/radio.js`、`internal/music/mix.go`、`internal/player/mix.go` |
| 红心和添加到歌单 | `web/saves.js`、`internal/home/song_save.go`、`internal/online/neteasecollection.go`、`internal/qq/collection.go` |
| 连接、成员和语音开关 | `web/account.js`、`web/settings.js` |
| 一句话的含义 | `internal/player/command.go`、`internal/intent` |
| 单曲、插播和自动衔接 | `internal/player/queue.go`、`room.go`、`tick.go` |
| 搜索排序、歌手别名 | `internal/music/catalog.go`、`internal/names` |
| [多平台接入与测试](music-platforms.md) | `internal/music/providers.go`、`internal/home/platforms.go` |
| QQ 音乐授权和音源 | `internal/qq`、`providers/qq` |
| 网易云授权和音源 | `internal/online` |
| 小米登录、设备与控制 | `internal/xiaomi` |
| MP3 帧、取流确认和重试 | `internal/media` |
| 每台设备的语音读取与去重 | `internal/home/voice.go` |

发往音箱的网页请求和语音命令最终都交给同一个 Room。每台音箱单独串行处理动作，状态读取不等待云端。设备获取新地址并报告播放后，队列才提交变更。读取超时、设备切走或播放失败时，保留最后一次已确认的会话。重启默认暂停。

`Queue.Base` 保存完整的一轮，`Next` 是待播顺序。`Promoted` 仅记录本轮已提前的原清单歌曲 ID，`Anchor` 记住最近一个常规曲目的位置，在连续点歌超过 50 首时仍能切回顺序播放。预约按歌曲 ID 去重，切换模式、重启都保留。开始播放新清单会重置这些状态，开始下一轮时清除提前播放的标记。

全屋播放在内存中复制发起设备的队列，成员的语音和网页控制都指向同一个临时 Room。支持妙播的小爱需已绑定且被发送端发现。已配对的电脑可以选择在线的系统音频输出。AirPlay 和 DLNA 接收端仅支持单独播放。每首歌有独立的会话标识，旧请求无法停止新歌。发送端报告曲尾缓冲播放完毕后，才从共享队列选择下一首。开发时用 `go test ./internal/home ./internal/media ./internal/player ./internal/output ./cmd/zaiting-output` 和 `tests/smoke.mjs` 验证模拟组合，发送端单独测试，默认不连接真实音箱。

小爱轮询首次读取只记录最新时间。一次收到多条新指令时按识别时间整理连续的预约，过滤重复请求和过期记录。每台设备单独按序执行，找歌期间继续轮询。新到的暂停或停止会取消正在准备的语音点歌，并清空尚未执行的旧口令。同一批的调音量不会覆盖暂停。回归见 `internal/home/voice_test.go` 和 `internal/home/interaction_test.go`。

单台音箱首次报告暂停时冻结进度，再次确认后保留队列。调音量、预约和切换模式可能让小爱暂时打断音乐。只在同一次播放中、指令附近短暂等待音箱自己恢复，必要时从原曲的 MP3 帧续播一次。网页暂停、停止、换曲、切到其他音源和状态不明都会阻止自动恢复。全屋播放仍采用发送端时钟。回归见 `internal/player/interaction_test.go` 和 `internal/media/interaction_test.go`。

米家属性仅对已同步的 [QH2P](https://miot-spec.org/miot-spec-v2/instance?type=urn:miot-spec-v2:device:speaker:0000A015:xiaomi-qh2p:1) 和 [OH2P](https://home.miot-spec.com/spec/xiaomi.wifispeaker.oh2p) 启用。播放状态（3/1）要先在本次音频上报告过播放，才能用后来的暂停覆盖滞后的播放器状态。QH2P 的扬声器静音（2/2）在立即点歌时只读，用于诊断提醒。OH2P 仍可临时静音。私有目录的 `quiet-*.json` 只保存操作时间，文件名按账号和设备做摘要。服务重启时仅检查最近 15 分钟内未完成的恢复，避免改变用户后来的静音选择。回归见 `internal/xiaomi/panel_test.go`。

15 秒纠错窗口从临时点歌确认播放起算，以再次发出请求的时间判定。小爱会扣除已知轮询延迟。短期记录只保存在内存中，预约、跳转和恢复播放不会重新开启窗口。替换成功后才更新最近播放。重启后保留清单，结束纠错窗口。回归见 `internal/player/requests_test.go`、`tests/local-queue.test.mjs` 和 `tests/smoke.mjs`。

家庭登录决定访问与管理权限。网页用 `X-Zaiting-Profile` 选择服务器已登记的音乐身份，旧客户端未指定时继续用家庭连接。每个新增身份单独持有网易云客户端、播放授权缓存和收藏状态。小爱使用独立保存的语音默认身份。播放项的 `Owner` 决定最近播放和个人网页诊断归属。共享设备的语音、自动续播和音箱状态诊断对所有获准使用的人可见。只将识别为音乐操作的小爱指令放入内存诊断，网页请求不能伪造语音来源。曲库查询、音箱和本机取流都经过 `music.Services`。平台登录独立，队列保留每首歌的来源。客户端不提交音乐地址，临时流地址不进入队列文件。

管理员调用 `POST /api/guest-access` 提交布尔值 `enabled`。开关随成员文件原子保存，缺省关闭。只有完成初始化且开放播放的家庭才能免登录。访客使用保留的 `guest` 身份，不写入成员或登录列表。浏览器用单独的 HttpOnly Cookie 隔离本机临时音频。关闭时撤销访客音频地址，仍在准备的音频在发布前复查权限。用 `go test ./internal/home -run TestGuestAccess` 和 `tests/smoke.mjs` 中的双浏览器用例验证。

升级沿用 `cloud-<管理员 ID>.json`，忽略其他成员的旧文件。打开音箱配置时忽略旧 `default` 字段，下次保存或同步音箱会移除它。`POST /api/speaker` 只接受 `id` 和显式的布尔值 `voice`。更换或断开一个音乐平台，只会注销这个平台的本机临时地址。退出某个网页会话只注销该会话的地址。

本机是标签页内独立的 HTMLAudioElement，调用 `/api/local/interpret` 和 `/api/local/prepare`。临时音频流绑定成员和登录会话，支持 HEAD 和单段 Range。服务器最多保留 6 份浏览器音频，每个标签页换歌会替换上一次的缓冲，闲置 20 分钟释放。服务端只接受曲目 ID。网页刷新按标签页恢复队列，每首歌保留点播身份和账号绑定时间，不持久化播放地址。浏览器的自动播放和后台播放限制仍然生效。

## 逐字歌词的构建与验证

运行时直接使用 Go 嵌入的 `web/amll/` 文件，无需 Node 或外部脚本。若要重建，安装根目录 `package.json` 指定的开发依赖，执行 `npm run build:lyrics`。构建只导出 AMLL 的 DOM 歌词组件和布局选项，不包含 Pixi 背景渲染。更新版本时请检查构建脚本对上游代码的适配，保留源码、构建脚本和许可证。见[代码来源](../NOTICE.md#逐字歌词)。

平台歌词和 `/api/lyrics/words` 并行读取，彼此使用独立的并发限制和内存缓存。后者只向固定的 AMLL 公开仓库请求指定平台 ID 对应的 TTML，核对文件内曲目编号。浏览器再比对原词与时长。静音演示不连接社区。独立视图只通过本地消息通道接收歌词、播放时间和显示选项。键盘浏览、减少动态效果、标注不完整或组件加载失败时使用基础视图，保留可用的字词时间。两种视图共用播放器的时间和跳转动作。

在 `tests/word-view.mjs` 中用自写的歌词验证逐词动画、间奏、暂停、跳转、换行、评论返回和来源切换。浏览器测试只请求回环服务。实际音箱从接收音频到出声的延迟需要另外测量。

## 验证

```sh
go vet ./...
go test ./...
go test -race ./...
node --test tests/*.test.mjs providers/qq/server.test.cjs
```

竞态检测需要支持 CGO 的 Go 环境和 C 编译器。Windows 可把这一步放到 Mac 的 Linux 容器运行。默认测试仅使用模拟服务、临时目录和本地 HTTP 服务器，不连接家庭设备。

端到端界面测试需要 Node 22 或更新版本以及 Playwright。测试启动两个独立的回环服务，使用临时浏览器配置和临时用户目录。覆盖宽屏、横屏手机和竖屏平板上的歌词和评论布局，以及登录、重启后选中的房间、播放、跳转、插播、循环模式、补词、评论切换和成员管理。同时验证播放模式遇到慢响应或冲突时的反馈、浏览器逐层返回、阅读位置恢复、拖动时切换房间、减少动态效果以及切换评论时播放控件的位置。本机用无声 WAV 验证浏览器音频时钟、刷新恢复、自动续播、失败保留队列、跳过试听和诊断回看，同时确认没有向音箱发命令。测试截图只保存在被忽略的 `.local/screens`。

```sh
npm install
npx playwright install chromium --only-shell
mkdir -p .local
go build -o .local/zaiting .
node tests/smoke.mjs
```

若要同时覆盖 WebKit，执行 `npx playwright install webkit`，设置环境变量 `ZAITING_WEBKIT=1` 再运行 `node tests/smoke.mjs`。默认的 Chromium 和可选的 WebKit 都使用[同一组触屏测试](../tests/touch.mjs)。测试检查触摸跳转、调音量、取消手势、中文输入和逐层返回。关注实际发出的操作和次数，预览值变化不能证明音箱已收到指令。

Windows 的可执行文件路径为 `.local/zaiting.exe`。已有隔离测试用的 Chromium 时，可以设置 `CHROMIUM_PATH`。测试中不使用用户的浏览器数据。重建静音示例封面可执行 `node tools/art.mjs`。

额外的只读集成检查需要联网，不包含在默认测试中。

- `go test -tags=neteaseprobe -run '^TestPublicSongReading$' -count=1 ./internal/home` 检查公开歌词与两类评论，不依赖登录或家庭数据。
- 在已授权的 Mac mini 只读测试容器中运行 `ZAITING_PROBE_DIR=/data go test -tags=neteaseprobe -run '^TestNeteaseBrowserRanges$' -count=1 ./internal/home`。测试使用管理员网易云会话查歌、取流、验证会话隔离和分段读取，不初始化小米客户端，也不播放声音。
- 在同一只读环境运行 `ZAITING_PROBE_DIR=/data go test -tags=neteaseprobe -run '^TestNeteaseMix$' -count=1 -v ./internal/home`。静音生成三批「随便听听」，汇总各来源、熟歌与推荐、跨批重复和整曲权限，不显示歌名、地址或登录信息。

`internal/home/trial_test.go` 由额外的构建标签隔离。该测试会控制真实音箱，不在默认测试、服务或发布命令中执行。需要用户明确指定音箱并同意短暂出声。仅检查状态不会发送播放命令。试播会临时调低音量、短播、跳转并尽力恢复音量，可能中断其他应用的播放。不得在无人确认时批量运行。

## 公开源码前

项目首页简要展示核心体验。更新功能时，把口令和操作详情写在[点歌与播放指南](guide.md)，把安装、家庭设置和常见问题写在[部署指南](setup.md)。

首页、点歌指南和体验设计引用 `docs/images/readme/` 中的网页实图。在独立的本机测试环境里用公开曲目信息、真实专辑封面和模拟音箱截图，分别检查桌面和手机布局。确认封面已经加载，没有退回演示插画。不要在图片里公开账号、家庭设备、私人歌单、真实评论、二维码或地址。截图来源记在 [NOTICE](../NOTICE.md#界面截图) 中。

`node tests/smoke.mjs` 生成的演示截图用于回归测试，保留在 `.local/screens`，不要覆盖介绍用的实图。检查所有待发布文件和第三方授权声明，选择适用于自己代码的许可证。

对私人仓库使用干净的源码快照。确认没有账号、令牌、个人设备名、部署地址或实际媒体后，在新目录建立公开历史。不要直接推送含有家庭配置的开发历史或旧标签。`git archive --format=zip --prefix=zaiting/ -o zaiting-source.zip "HEAD^{tree}"` 会列入当前提交里的文件，仍需检查压缩包清单。

## 家庭发布

体验版更新见[部署体验版](releases.md#部署体验版)。下列步骤适用于单独维护源码目录的手工部署。

1. 先在本地跑测试，并在静音模式确认网页。只传源代码和构建依赖，不要打包 `.env`、`.local`、`data` 或任何真实会话。
2. 在 Mac mini 选择单独的源码目录，Compose 项目名为 `zaiting`。手工更新时保留该目录的 `.env` 和现有命名卷。若不能联网下载依赖，用 `go mod vendor` 生成依赖目录后随源码传输。
3. 先执行 `docker compose build`。构建成功后，如本次任务需要上线，执行 `docker compose up -d --no-build`。检查 `docker compose ps`、`/api/health` 和 `docker compose exec -T app /zaiting -data /data -check`。
4. 想暂时禁用全部真实控制，将 `.env` 的 `PAIR_ONLY` 设为 `true` 后重建容器即可。此模式仅用于连接账号和读取曲库，不删除数据，也不会停止其他应用正在播放的音乐。

发布会重启在听，恢复队列后等待用户继续。只要部署保持独立，原服务的容器、端口和数据都不会被这个 Compose 项目改动。
