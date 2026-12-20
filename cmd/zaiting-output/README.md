# 在听 · 电脑扬声器

[播放指南](../../docs/guide.md#全屋播放) · [家庭部署](../../docs/setup.md#可选的全屋播放) · [校时实验](../../extras/miplay/lab/README.md)

每台电脑运行一个接收程序。Windows 用 WASAPI 共享模式，Mac 用 Core Audio。程序监听系统的输出变化，只报告可用的播放端点。音频设备的原始标识留在电脑上，家庭服务收到的是独立的设备代号、名称和连接类型。接收端不读取麦克风。目标断开时不会把声音切到系统默认输出。音量调节仅改变本程序的增益。

电脑播放时，接收程序主动连接家庭服务已有的局域网 HTTP 端口，升级为双向认证的 TLS 1.3 连接。无需给电脑开放入站端口，也不需要 SSH、家庭账号或音乐平台登录信息。家庭服务给选中的设备发送同一首歌的 MP3 片段，接收端用本机 FFmpeg 解码到内存。歌曲链接、账号和设备配对密钥不会随音频发出。单段上限为 32 MiB 和 30 分钟，断开控制连接会停止电脑输出。

## 从网页添加

1. 家庭管理员在「设备管理 → 手动添加」选择电脑并生成配对配置。主机可选提供包含接收程序的配对包。请只通过可信局域网下载，解压到当前用户私有的目录，勿分享配置或压缩包。
2. 在同一目录准备 FFmpeg，或将它放入可执行文件搜索路径。Apple 芯片的 Mac 也会查找 `/opt/homebrew/bin/ffmpeg`。配对包没有附带 FFmpeg。
3. 运行 `zaiting-output.exe` 或 `./zaiting-output`，按提示允许本地网络访问。已配对的电脑在登录后保持接收程序运行。网页新发现的设备需要点「添加」才会作为播放设备出现。
4. 老版本用户在原 `receiver.json` 里补上 `"discover": true` 并替换两个程序。首次找到唯一匹配的旧设备时，接收端会在 `receiver.json.anchor` 保存它的标识摘要，保留原有房间和队列。新电脑默认使用 `"device":"auto"`。老版本的 `offsetMs` 会和网页校准值相加，建议在迁移时记录旧值并只用一种方法校准。

家庭服务在私有的 `outputs.json` 保存电脑配对，在 `output-settings.json` 保存已添加的输出和设置。关闭免登录后只有登录的成员可浏览和操作设备。开启免登录会允许局域网访客查看发现的设备、添加播放输出、试听、校准和改名。为全家移除或恢复设备、生成新电脑的配对凭据都要求管理员身份。默认设备、个人隐藏和家庭移除记录单独保存在私有的 `device-settings.json` 中。

## 构建

在项目根目录下构建。Go 版本见 `go.mod`。Windows 示例使用 LLVM-MinGW。Mac 需要命令行开发工具。在每台电脑上把对应的两个程序和 FFmpeg 放在同一私有目录，或在本机配置里给出 FFmpeg 的绝对路径。

```powershell
New-Item -ItemType Directory -Force .local/output | Out-Null
go build -trimpath -ldflags "-H=windowsgui" -o .local/output/zaiting-output.exe ./cmd/zaiting-output
clang++ -std=c++17 -O2 -static extras/miplay/output/output.cpp -o .local/output/output.exe -lole32 -luuid -lksuser
```

```sh
mkdir -p .local/output
go build -trimpath -o .local/output/zaiting-output ./cmd/zaiting-output
clang++ -std=c++17 -O2 extras/miplay/output/output.cpp -framework CoreAudio -framework CoreFoundation -o .local/output/output
```

如需网页提供配对包，把构建好的两个程序分别放到家庭服务私有数据目录的 `receivers/windows-amd64/` 或 `receivers/darwin-arm64/`。Windows 文件带 `.exe` 后缀，Mac 文件无后缀。只放对应系统的可执行文件，无需放入私有配置、日志或 FFmpeg。接收端升级后重新放入对应程序。

## 可选的网络音箱

在一台能访问音箱的接收电脑上启用即可。在接收程序所在目录放入本目录的 `lan.py`、`dlna.py` 和 `requirements.txt`。以下命令适用于 Mac 和 Python 3.12，Windows 可将虚拟环境的解释器路径换成 `py\Scripts\python.exe`。

```sh
python3.12 -m venv py
py/bin/python -m pip install -r requirements.txt
py/bin/python -m unittest -v test_airplay test_dlna
```

最后一条为可选的离线测试，需将 `test_airplay.py` 和 `test_dlna.py` 放到这个目录。在 `receiver.json` 增加 `"network":true` 和 `"discover":true` 后重启接收程序。允许本地网络访问。试用版支持同一局域网内能用 RAOP 音频串流的 AirPlay 设备，以及带 AVTransport 服务、可播放 MP3 的 DLNA 音箱。网络音箱仅支持单独播放，部分设备需要用音箱调音量。

- AirPlay 由 [pyatv](https://pyatv.dev/development/stream/) 发送。需要独立配对码、密码或特殊认证的设备可能无法使用。
- 小爱智能音箱 2 Pro（QH2P）使用 AirPlay 2 且声明支持 ALAC 时，接收程序自动发送 Apple 无损音频，避免原始 PCM 串流有进度却无声。其他型号沿用原来的音频格式。旧安装需更新接收电脑上的 `lan.py`，只更新家庭服务镜像不会更新接收程序。发送端会等到首个音频包发出才报告就绪，无法直接确认扬声器是否出声。
- 当 AirPlay 服务仍在广播但地址解析短暂超时时，接收程序会保留原连接并在约 5 秒内复查。妙播广播短暂缺失也会沿用同一台音箱已有的关联。音箱明确撤销服务、换地址或开启密码时会立即按新状态处理。
- DLNA 使用 SSDP 发现。只有选中音箱并播放时才临时打开 HTTP 音频端口。链接使用随机路径，限定该音箱的 IP，结束后关闭。防火墙要允许该接收器从家庭网络取流。禁用此选项后，电脑输出仍可独立使用。
- 如果一台小爱同时提供妙播和 AirPlay，程序会尝试按同一地址的设备广播关联两个入口。切换前请先暂停另一条路径。全屋播放选小爱原来的入口。

开发验证可在接收电脑的源码目录运行 `go test -count=1 -v -run '^TestWatchedReceiver$' ./cmd/zaiting-output`。指定 `ZAITING_TEST_RENDERER` 为本机辅助程序 `output` 的绝对路径，`ZAITING_TEST_OUTPUT=auto`，`ZAITING_TEST_AIRPLAY_MIRROR` 为目标小爱的房间 ID，另设 `ZAITING_TEST_AIRPLAY_LONG=1` 可连续验证五分钟。测试使用独立的回环服务，会占用指定音箱，按 8% 音量投放静音片段，检查同一播放会话能否跨过多轮设备发现刷新。需要能在命令行找到 FFmpeg。

## 手工安装旧式指定输出

1. 为每台接收程序各生成一个独立的 32 字节随机值，编码为 64 位十六进制，例如用 `openssl rand -hex 32`。下面的中文占位符必须换掉。只在自己的私有设备之间传送配置。限制配置文件的读取权限，避免将密钥放进网址、命令参数或源码。
2. 将以下清单保存在私有目录的 `outputs.json`。ID 以 `out-` 开头，后面是 1 到 32 个小写字母、数字或连字符。名称和初始音量可自行调整。设备 ID 关联各自的队列，修改名称时请保留 ID。只安装一台时可以删除另一项。

```json
[
  {"id":"out-desk","name":"桌面音响","kind":"windows","secret":"第一台的随机值","level":40},
  {"id":"out-mini","name":"书房电脑","kind":"mac","secret":"第二台的随机值","level":20}
]
```

3. 在默认 Compose 目录中运行 `docker compose exec -T app /zaiting -data /data -install-outputs < /私有目录/outputs.json`，然后重启 app。首次安装不会覆盖已有配置。自行管理时也可将这个文件放在家庭服务 `-data` 指定的私有目录。编辑或移除配对后重启服务。
4. 每台电脑分别创建与接收程序同目录的 `receiver.json`，只填入该设备的配对值。将 `USB Audio` 换成这台电脑上目标输出名称的唯一片段。`host` 填家庭服务 `-origin` 的主机和端口，不带协议和路径。程序直连家庭服务的 HTTP 端口，反向代理需要放行自定义 Upgrade。若在家庭服务所在的 Mac 上运行，可以额外设置 `"address":"127.0.0.1:18562"` 用于本机连接，`host` 仍与服务设置一致。

```json
{"id":"out-desk","secret":"第一台的随机值","host":"music.local:18562","device":"USB Audio","offsetMs":0}
```

```json
{"id":"out-mini","secret":"第二台的随机值","host":"music.local:18562","device":"built-in","ffmpeg":"/opt/homebrew/bin/ffmpeg","offsetMs":0}
```

5. 在接收程序目录中执行 `./zaiting-output -check`（Windows 用 `.\zaiting-output.exe -check`），验证设备选择和解码程序。正常运行时去掉 `-check`。可将程序设为当前用户的登录启动项，Windows 使用启动文件夹里的快捷方式，Mac 使用当前用户的 LaunchAgent。不要同时运行两份相同 ID 的程序。网页设备菜单显示在线后即可点歌。

## 同步与排查

- 混播需要带播放时间反馈的[妙播发送端](../../extras/miplay/README.md)。发送端按本次歌曲实际写入音箱的音频帧计算播放时间。接收程序持续比较每台声卡的时钟，微调采样速度。只有电脑时由家庭服务统一安排起播时间。
- 软件无法测出音箱内置处理、蓝牙缓冲和听音距离产生的额外延迟。打开网页的「延迟校准」一起听节拍，偏早则延后，偏晚则提前。每个输出可调 ±1000 毫秒，播放时也能生效。此项只调声音时间，与歌词偏移独立。
- 显示离线时先核对登录状态、输出名称、`host` 和配对值。显示在线但听不见时，检查该输出的系统静音、系统音量和「在听」音量。蓝牙设备重新连接后延迟可能变化，未做通用兼容性保证。
- 如需停用，先关闭并移除相应登录项，再从家庭服务的私有清单中移除对应配对，重启家庭服务。
