# 在听 · 妙播发送端

[怎么使用全屋播放](../../docs/guide.md#全屋播放) · [家庭部署](../../docs/setup.md)

这是可选的主机程序。先完成普通家庭部署，确认已绑定至少一台支持妙播的小爱。发送端只接收在听已获准播放的 MP3 数据和设备标识，不需要登录小米或网易云。手机和电脑都可以用网页控制。

已用 Windows 和 Mac 主机测试 QH2P、OH2P 两台音箱混合播放。其他组合需要实际试听。一个组合可选择 1 至 8 台音箱。播放时取消勾选可移除个别音箱，保留的音箱沿用当前播放时钟。此功能需要同步更新主程序和发送端。[配对的电脑音响](../../cmd/zaiting-output/README.md)可以按同一时间播放。浏览器本机和只支持普通投放的设备无法直接加入。

### 单台音箱优先走局域网

主程序和发送端都更新并连接后，点歌时自动按设备选择。发送端在后台发现音箱，只匹配已绑定设备的标识，无需中枢网关。早期试用的 `sound2pro.json` 不再限制可选音箱。没有配置发送端、旧发送端不支持分房间播放、设备没有被发现时沿用小米播放。仅在明确无法开始投放时才自动改用小米播放。若指令结果不确定，不会向另一条线路重复发出播放请求。

每台音箱都有独立连接和进度，全屋播放单独维护同步时钟。单台使用 150 毫秒的播放缓冲，暂停闲置两分钟后释放连接。全屋维持原来的同步缓冲。短暂停留期间，发送端持续输出静音帧，收到继续播放指令后，从同一首歌的下一帧接着发送。断开网络、切换音源或长时间暂停后，可能需要重新连接。

## 1. 在主机启动发送端

通过[首次安装 Mac 登录启动项](../../docs/releases.md#首次安装-mac-登录启动项)启用后，可以直接用播放器，无需再手动启动或连接。已登录的 Mac 用户可在 Compose 目录运行 `docker compose exec -T app /zaiting -data /data -check -miplay-install` 检查可选音箱数。这一步没有试播。若选择手动配置，请继续下面的步骤。

在与音箱同一局域网的电脑上安装近期稳定版 Rust（含 Cargo）及可运行的 FFmpeg。发送端需要直接收发局域网数据，建议在主机上运行。以下命令均在项目根目录执行。先编译并确认 FFmpeg 可用。

```sh
cargo build --release --locked --manifest-path extras/miplay/Cargo.toml
ffmpeg -version
extras/miplay/target/release/zaiting-miplay --check
```

最后一行会在内存中生成静音 MP3，检查 FFmpeg 能否转为 AAC。它不会扫描或连接音箱。已有[通过验证的 Mac 候选版本](../../docs/releases.md#可选的全屋播放验证)时，可用对应候选目录下的 `zaiting-miplay` 执行自检和启动，Mac 无需再安装 Rust。

在 macOS 或 Linux 上，以下命令只在首次运行时创建随机密钥。启动后保留这个终端，或者交给已有的进程管理器运行。

```sh
umask 077
mkdir -p .local
test -s .local/miplay.key || openssl rand -hex 32 > .local/miplay.key
ZAITING_MIPLAY_TOKEN="$(cat .local/miplay.key)" extras/miplay/target/release/zaiting-miplay
```

在 Windows PowerShell 7 中可以这样启动。后续在配置步骤中用同一个密钥文件。

```powershell
New-Item -ItemType Directory -Force .local | Out-Null
if (!(Test-Path .local/miplay.key)) {
    $bytes = [System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32)
    [Convert]::ToHexString($bytes) | Set-Content .local/miplay.key -Encoding ascii
}
$env:ZAITING_MIPLAY_TOKEN = (Get-Content -Raw .local/miplay.key).Trim()
.\extras\miplay\target\release\zaiting-miplay.exe
```

发送端控制接口只监听 `127.0.0.1:18563`。密钥至少 32 个非空格的可打印 ASCII 字符。仅保存于可信主机，不要上传、截图或复制到浏览器里。多网卡时可设置 `ZAITING_MIPLAY_INTERFACE` 为连接音箱的网卡 IPv4 地址。端口冲突时用 `ZAITING_MIPLAY_PORT` 指定空闲端口，并同步修改下方地址。

## 2. 连接在听

在另一个终端操作。安装了新版在听的 Docker Desktop 主机可用 [host.docker.internal](https://docs.docker.com/desktop/features/networking/networking-how-tos/#connect-a-container-to-a-service-on-the-host) 尝试连接宿主机。配置命令读取标准输入，先检查发送端能否响应，成功才保存到私有卷内的 `miplay.json`。它不会播放音乐。**确认成功后再重启在听**，重启会暂停正在播放的歌曲。

```sh
docker compose exec -T app /zaiting -check -miplay http://host.docker.internal:18563 < .local/miplay.key
docker compose exec -T app /zaiting -data /data -miplay http://host.docker.internal:18563 < .local/miplay.key
docker compose restart app
```

第一行只检查连通性、显示发现的设备数量。第二行保存设置。在 PowerShell 中把前两行改为以下命令。

```powershell
Get-Content -Raw .local/miplay.key | docker compose exec -T app /zaiting -check -miplay http://host.docker.internal:18563
Get-Content -Raw .local/miplay.key | docker compose exec -T app /zaiting -data /data -miplay http://host.docker.internal:18563
```

若在听直接运行在主机，改用回环地址，`-data` 指向原来的私有目录，然后重启原来的家庭服务。部分容器网络无法访问宿主机的回环端口。遇到这种情况可选同机原生部署，避免把发送端控制端口向局域网或公网开放。

```sh
./zaiting -data ./data -miplay http://127.0.0.1:18563 < .local/miplay.key
```

打开播放器，点右上角设备名 →「全屋播放」。发送端会查找支持妙播的设备，在听只显示家庭里已绑定的音箱。先以较低音量试听，初次连接沿用各台当前音量。

## 故障与关闭

Mac 登录启动项依赖当前用户登录，注销后会退出。要停用自动启动，请在登录该用户的 Mac 上执行 `launchctl bootout "gui/$(id -u)/local.zaiting.miplay"`，然后将 `~/Library/LaunchAgents/local.zaiting.miplay.plist` 移出启动目录。保管好 `~/Zaiting/miplay/sender.key`，它只供主机发送端和在听服务连接使用。

- **看不到入口**　检查在听已重启、已关闭仅配对模式并绑定至少两台音箱。
- **找不到音箱**　确认音箱在线、网络允许 mDNS 和设备互访，检查网卡选取，再点「重试」。支持普通播放的音箱不一定广播妙播信息。
- **Mac 登录启动项查找失败**　若 Mac 首次弹出本地网络提示，请允许 `zaiting-miplay` 访问音箱所在的网络。也可在「系统设置 → 隐私与安全性 → 本地网络」中检查。[Apple 本地网络权限说明](https://developer.apple.com/documentation/technotes/tn3179-understanding-local-network-privacy)
- **无法全部连接**　检查主机与音箱能否互相访问，音箱是否正被其他设备投放。组合建立时缺少成员会取消这次切换。播放途中有成员断开时，其余在线成员可继续播放，发送端会尝试恢复连接。
- **转码失败**　确认发送端所在进程能找到 `ffmpeg`，并能从 MP3 转为 AAC-LC。发送端不保存音乐文件。切歌时需要等待新歌读取和缓冲。
- **关闭功能**　先在播放器结束全屋播放。执行 `docker compose exec -T app /zaiting -data /data -miplay off`，然后执行 `docker compose restart app`，最后关闭发送端。原生部署用对应的 `-data` 路径和 `-miplay off`。单台音箱的数据会保留。

## 测试与来源

开发者可用[电脑与小爱同步实验](lab/README.md)测试 Windows 声卡和 Mac 内置扬声器。实验独立运行。日常使用时可以直接在网页上将[配对的电脑输出](../../cmd/zaiting-output/README.md)和小爱加入同一个组合。

```sh
cargo fmt --check --manifest-path extras/miplay/Cargo.toml
cargo test --locked --manifest-path extras/miplay/Cargo.toml
cargo test --locked --manifest-path extras/miplay/Cargo.toml -- --include-ignored
```

测试不连接音箱。最后一条额外使用本机 FFmpeg 生成静音 MP3，验证转码与损坏输入处理，需要 `libmp3lame`。真实播放时一份 48 kHz 双声道 AAC 音频经同一媒体时钟分发。程序能观察连接状态和发送进度，无法测量房间里的实际到耳延迟。若在听意外中断，发送端在约 25 秒未收到有效状态请求后结束连接。

此目录的程序按 [AGPL-3.0-only](LICENSE) 提供。使用 [CozyTing 的核心库](https://github.com/JasirVoriya/cozyting/tree/63c757ce3b4846bf340eda4905403630e6ac35f4/core)，具体版本与依赖见 [Cargo.toml](Cargo.toml) 和 [Cargo.lock](Cargo.lock)。FFmpeg 由主机另行提供。
