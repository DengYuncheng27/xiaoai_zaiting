# 代码来源

在听是独立项目，使用了 [TrackFerry](https://github.com/madrays/trackferry) 的 MIT 授权代码。来源是本地分支的版本 `3db2d6f`，包含 QH2P 适配和歌手别名修正。原始许可及版权声明见 [LICENSES/trackferry.txt](LICENSES/trackferry.txt)。

- `internal/auth`、`internal/logx`、`internal/intent`、`internal/names`、`internal/xiaomi` 及相应测试基于该版本。保留扫码、设备、播放和会话接口，精简了登录方式和依赖。
- `internal/online/netease*.go` 及文本解码、曲目字段沿用其中的网易云适配。由管理员维护家庭连接，限制返回内容，增加每日推荐和单曲详情。
- `internal/media/clip.go` 的 MP3 帧头解析参考了 TrackFerry 的 `internal/stream/resume.go`。家庭播放只使用网易云授权的完整 MP3。
- 沿用的小米模块在[扫码和认证](internal/xiaomi/client.go)及[音箱播放控制](internal/xiaomi/player.go)中注明了 [XiaoMusic](https://github.com/hanxi/xiaomusic) 和 [songloft-plugin-miot](https://github.com/songloft-org/songloft-plugin-miot) 的参考实现。[唤醒音箱](internal/xiaomi/wake.go)时的请求签名参考了 [MiService](https://github.com/Yonsm/MiService)。
- 随项目使用的二维码生成库 [go-qrcode](https://github.com/skip2/go-qrcode) 遵循其 [MIT 许可证](LICENSES/go-qrcode.txt)。
- 播放模式参考 TrackFerry 的 `web/src/playlist.ts`、`web/src/here.ts` 和 `internal/takeover/watch.go`，歌词与评论的公开资源路径参考 `internal/online/art.go`、`internal/api/fills.go` 和 `internal/comments/comments.go`。在听单独实现了播放队列、歌词解析、评论过滤及阅读界面。
- 播放器的单击切换和成功反馈参考了 TrackFerry 的 `web/src/components/Deck.tsx`、`Speaker.tsx` 和 `Toast.tsx`。在听使用自己的唱机、菜单、页面导航和阅读交互。详见[体验设计](docs/experience.md)。

## 可选的妙播发送端

独立发送端 [extras/miplay](extras/miplay/README.md) 使用 [JasirVoriya 的 CozyTing](https://github.com/JasirVoriya/cozyting/tree/63c757ce3b4846bf340eda4905403630e6ac35f4/core) 中的 `cozyting-core` 进行妙播发现、连接和多音箱定时发送。发送端代码采用 [AGPL-3.0-only](extras/miplay/LICENSE)。它在主机上单独运行，调用用户安装的 [FFmpeg](https://ffmpeg.org/) 转码。默认的 Go 镜像不包含该发送端和 FFmpeg。

## 可选的网络音箱和校准音

[电脑接收程序](cmd/zaiting-output/README.md#可选的网络音箱)的 AirPlay 功能使用另行安装的 [pyatv](https://github.com/postlund/pyatv)。可选的 Python 依赖见 [requirements.txt](cmd/zaiting-output/requirements.txt)，仓库不附带这些依赖的安装包。

[延迟校准的短拍](internal/media/beat.mp3)用两个衰减的正弦波合成，不含录音或音乐采样。可在空目录中用带有 libmp3lame 的 FFmpeg 生成。

```sh
ffmpeg -nostdin -loglevel error -f lavfi -i "aevalsrc=0.24*exp(-32*t)*(sin(2*PI*960*t)+0.35*sin(2*PI*1440*t)):s=48000:d=0.16" -af "afade=t=in:d=0.002,adelay=175,apad" -frames:a 24 -ar 48000 -ac 2 -c:a libmp3lame -b:a 96k -reservoir 0 -write_xing 0 -id3v2_version 0 -map_metadata -1 beat.mp3
```

## 界面截图

项目首页、点歌指南和体验设计中的图片截自「在听」的桌面及手机网页。截图时使用隔离的模拟音箱和公开曲目，未连接真实家庭账号或音箱。主图展示陈绮贞的[《旅行的意义》](https://music.163.com/song?id=209228)，歌词页展示王菲演唱的[《但愿人长久》](https://music.163.com/song?id=299714)，词出自苏轼《水调歌头·明月几时有》。曲目信息和封面由网易云音乐提供，封面版权归各自权利人所有。仓库没有打包独立的专辑封面文件、曲目录音或真实用户评论。

离线静音演示使用 `tools/art.mjs` 生成的示例封面。演示歌词和评论使用项目自写的示例文字。

应用与小米、网易云音乐无官方关联。登录、取歌、语音使用相关平台的网络服务，受个人账号权限及平台接口变动影响。
