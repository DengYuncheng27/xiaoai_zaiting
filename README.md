<h1 align="center">
  <img src="web/icon.svg" width="34" height="34" alt="" align="absmiddle">
  小爱在听
</h1>

<p align="center">
  <strong>让小爱音箱播放你的网易云音乐和 QQ 音乐</strong><br>
  装在 NAS、Mac mini 或常开电脑上。<br>
  开口点歌，手机选歌，关掉网页照样播。
</p>

<p align="center">
  <a href="docs/setup.md">用 Docker 部署</a> ·
  <a href="docs/setup.md#静音体验">静音体验</a> ·
  <a href="docs/guide.md">点歌口令</a>
</p>

![在听的桌面播放器，客厅正在播放陈绮贞的《旅行的意义》](docs/images/readme/playing.jpg)

## 小爱同学，下一首放成都

说「随便放点音乐」，小爱会优先放熟悉的歌，每十首穿插三首推荐。想听《成都》又舍不得切歌？说「下一首放成都」，小爱就会等这首播完。

> 《旅行的意义》 → **《成都》** → 继续原歌单

想听红心歌单，说「播放我喜欢的音乐」。睡前说「播完这首就停」，就不用再找手机了。

## 手机界面

家人用手机浏览器打开同一个网址，就能一起给客厅的音箱点歌、看同步歌词。各个房间可以独立播放，也能试试[全屋播放 Beta](docs/guide.md#全屋播放)，跨设备可能有延迟。选「此浏览器」就能在手机或电脑上听。

<p align="center">
<img src="docs/images/readme/mobile.jpg" alt="手机播放器" width="140">
<img src="docs/images/readme/music-library-phone.jpg" alt="音乐库和底部播放条" width="140">
<img src="docs/images/readme/queue-phone.jpg" alt="客厅音箱的播放队列" width="140">
<img src="docs/images/readme/lyrics-phone.jpg" alt="手机逐句歌词" width="140">
</p>

<p align="center">
  <a href="docs/guide.md#网页操作">音乐库</a> ·
  <a href="docs/guide.md#点歌之后听什么">播放队列</a> ·
  <a href="docs/guide.md#歌词和评论">歌词和评论</a>
</p>

## 家庭部署

- **[接入家里的小爱音箱](docs/setup.md)**　用 Docker Compose 启动服务，用音乐 App 和米家 App 扫码连接，新音箱默认开启「小爱点歌」，可逐台关闭。
- **[先在电脑上静音体验](docs/setup.md#静音体验)**　用 Go 运行，试试点歌和排队，无需账号或音箱。

点头像[创建音乐身份](docs/guide.md#切换音乐身份)，各自扫码连接网易云音乐。切换身份时音箱继续播放，设备旁的小头像显示当前歌曲是谁点的。家庭默认身份也可[启用 QQ 音乐](docs/setup.md#启用-qq-音乐)。请只在可信的家庭局域网使用，管理员可以[让家人免登录](docs/setup.md#让家人免登录)。

## 致谢

特别感谢 [madrays](https://github.com/madrays) 开源 [TrackFerry](https://github.com/madrays/trackferry)，为小爱点歌和网易云接入打下基础。也感谢 [XiaoMusic](https://github.com/hanxi/xiaomusic)、[songloft-plugin-miot](https://github.com/songloft-org/songloft-plugin-miot)、[MiService](https://github.com/Yonsm/MiService)、[qq-music-api](https://github.com/yakult-green-tea/qq-music-api) 和 [go-qrcode](https://github.com/skip2/go-qrcode) 的作者与贡献者。

小爱在听（XiaoAI Zaiting）是独立项目，与小米、网易云音乐及 QQ 音乐无官方关联。

[代码来源和许可](NOTICE.md) · [体验设计](docs/experience.md) · [开发与验证](docs/development.md)
