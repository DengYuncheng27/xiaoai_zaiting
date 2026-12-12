# 代码来源

在听是独立项目，使用了 [TrackFerry](https://github.com/madrays/trackferry) 的 MIT 授权代码。来源是本地分支的版本 `3db2d6f`，包含 QH2P 适配和歌手别名修正。原始许可及版权声明见 [LICENSES/trackferry.txt](LICENSES/trackferry.txt)。

- `internal/auth`、`internal/logx`、`internal/intent`、`internal/names`、`internal/xiaomi` 及相应测试基于该版本。保留扫码、设备、播放和会话接口，精简了登录方式和依赖。
- `internal/online/netease*.go` 及文本解码、曲目字段沿用其中的网易云适配。由管理员维护家庭连接，限制返回内容，增加每日推荐和单曲详情。
- `internal/media/clip.go` 的 MP3 帧头解析参考了 TrackFerry 的 `internal/stream/resume.go`。家庭播放只使用网易云授权的完整 MP3。
- 小米调用相关的上游项目说明保留在对应文件内。随项目使用的二维码生成库 [go-qrcode](https://github.com/skip2/go-qrcode) 遵循其 [MIT 许可证](LICENSES/go-qrcode.txt)。
- 播放模式参考 TrackFerry 的 `web/src/playlist.ts`、`web/src/here.ts` 和 `internal/takeover/watch.go`，歌词与评论的公开资源路径参考 `internal/online/art.go`、`internal/api/fills.go` 和 `internal/comments/comments.go`。在听单独实现了播放队列、歌词解析、评论过滤及阅读界面。
- 播放器的单击切换和成功反馈参考了 TrackFerry 的 `web/src/components/Deck.tsx`、`Speaker.tsx` 和 `Toast.tsx`。在听使用自己的唱机、菜单、页面导航和阅读交互。详见[体验设计](docs/experience.md)。
- 文档截图来自在听的静音演示。示例封面由 `tools/art.mjs` 生成。演示歌词和评论是项目示例文本，不代表对应歌曲的原词或真实用户评论。未打包网易云客户端截图、曲目录音或实际评论。

应用与小米、网易云音乐无官方关联。登录、取歌、语音使用相关平台的网络服务，受个人账号权限及平台接口变动影响。
