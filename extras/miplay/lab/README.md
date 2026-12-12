# 两台小爱与电脑扬声器同步实验

这个开发实验让两台支持妙播的小爱、Windows 指定的声卡输出和 Mac 内置扬声器共用同一段音频。已用 QH2P、OH2P、Windows USB 音响和 Mac 内置扬声器 试听过。这里只生成短测试音，最长 85 秒。日常听歌请看[电脑扬声器接入说明](../../../cmd/zaiting-output/README.md)。

## 时间如何对齐

1. 在 Windows 生成 48 kHz 双声道测试音并用 FFmpeg 编成 AAC。妙播直接发送这些帧。两台电脑解码同一份 AAC 后取样，保留编码器引入的起始填充。只有分组提示音不同。
2. Mac 上的测试发送端读取两台小爱共用的时间偏移量和最后一帧实际写出的 PTS。每次用 PTS 减去该帧的理论时间，把发送端的时间修正带到电脑上。见 [cast.rs](cast.rs)。
3. 控制端分别测量每个进程的单调时钟，取往返时间最短的三次采样的中位偏移，运行时定期更新。Windows 用 [WASAPI 时钟](https://learn.microsoft.com/en-us/windows/win32/api/audioclient/nf-audioclient-iaudioclock-getposition)，Mac 用 [Core Audio 输出时间戳](https://developer.apple.com/documentation/coreaudio/audiodeviceioproc?language=objc) 与设备、音频流延迟推算缓冲区的呈现时间。
4. [render.hpp](../output/render.hpp) 根据时间误差微调采样步长，最大调整幅度为 0.4%。误差超过 15 毫秒时重新定位并报告一次跳变。新设备需要提供能关联本地单调时钟的输出时间，独立的固定延迟可用参数微调。

程序不会录音，无法从这些数值推断四台扬声器实际到耳的时间差。换成蓝牙、其他声卡或带数字处理的音箱时，需要重新验证设备内部的额外延迟。

## 准备与构建

从项目根目录执行。Windows 需要 Node.js、FFmpeg、OpenSSH 和 LLVM-MinGW。Mac 需要已登录的用户、命令行开发工具、可用的内置输出以及已配置并信任主机密钥的 SSH 连接。程序通过 SSH 临时编译并运行 Mac 输出端，退出时清理测试文件。音频只在内存中传递。测试不安装登录项，不更改默认输出或主音量。

```powershell
New-Item -ItemType Directory -Force .local/testing | Out-Null
clang++ -std=c++17 -O2 -static extras/miplay/output/output.cpp -o .local/testing/output.exe -lole32 -luuid -lksuser
$env:ZAITING_TEST_WIN = (Resolve-Path .local/testing/output.exe).Path
$env:ZAITING_TEST_OUTPUT = 'USB Audio'
$env:ZAITING_SSH = 'audio-mac'
node extras/miplay/lab/run.mjs --seconds=15
```

将输出名改成目标设备的唯一名称片段，SSH 别名换成自己的。找不到设备或者匹配到多台时会退出。上面的命令只测两台电脑，默认静音。

### 加入两台小爱

在能为目标 Mac 构建程序的 Rust 环境中执行以下命令。默认构建不会启用实验模式。

```sh
cargo build --locked --release --features desktop-lab --manifest-path extras/miplay/Cargo.toml
```

例如在 Apple 芯片 Mac 上构建时，将 `extras/miplay/target/release/zaiting-miplay` 放到 Windows 的 `.local/testing/mac-sender`。只使用可信构建。测试脚本校验传输内容，在同一台 Mac 临时执行这个发送端。四机模式需要能只读访问家庭状态的在听地址，且家庭列表里恰好有两台已绑定、空闲的小爱，没有现存组合。

**即使静音，连接妙播也可能切换音箱的音源。** 请先确认两台小爱没有通过其他方式播放。试验期间若网页开始播放或创建组合，脚本下次检查时会退出。控制进程失联后，电脑输出和妙播发送端有约 7 秒的保护超时。

```powershell
$env:ZAITING_TEST_SENDER = (Resolve-Path .local/testing/mac-sender).Path
$env:ZAITING_TEST_HOME = 'http://your-player.example:18562'
node extras/miplay/lab/run.mjs --four --seconds=23
```

需要试听时，确认音量合适再加 `--signal=cues --seconds=26`。先由 Mac、Windows、两台小爱依次发出两声，约第 6 秒起四台一起打拍。`--signal=beats` 跳过分组提示。只想试两台电脑时省略 `--four`，用 `--signal=beats`。

| 参数 | 作用 |
| --- | --- |
| `--win-ms`、`--mac-ms` | 默认 0。正值让对应电脑提前，负值让它延后，范围为正负 250 毫秒 |
| `--win-gain`、`--mac-gain` | 只调实验音频的线性增益，范围 0 到 1，默认分别为 0.72 和 0.2 |
| `--boost-db` | 全部测试音增加 0 至 4 分贝，默认 0 |

## 验证

一次四机复测用了 `--four --signal=cues --seconds=26 --win-gain=0.92 --mac-gain=0.24 --boost-db=3`。现场听到四台都出声，短拍基本重合。两条妙播连接各写入 1,292 帧，194 次采样的帧数差均为零。两台电脑都使用 48 kHz 输出，没有报告缓冲欠载或重新定位，未额外设置固定延迟。不同设备请先用默认音量和短时测试。另一次 80 秒的静音测试仅包含两台电脑。离线测试模拟 44.1、48、96 kHz 设备的正负 200 ppm 时钟漂移，每组模拟 10 分钟。

`peakUs` 是单台电脑渲染器相对计划的最大误差，`worstPhaseDifferenceUs` 是采样时两台电脑渲染误差之差的最大绝对值。两者以微秒计。`maxFrameDifference` 是两条妙播连接已写入帧数的最大观测差。`gaps`、`xruns`、`jumps` 分别表示缓冲时间戳不连续、欠载和重新定位次数。判断听感时还要听每一拍是否重合。

以下离线检查不连接任何音箱。Node 测试需要 FFmpeg。

```powershell
node --test extras/miplay/lab/clock.test.mjs
cargo test --locked --features desktop-lab --manifest-path extras/miplay/Cargo.toml
clang++ -std=c++17 -O2 -static extras/miplay/output/render_test.cpp -o .local/testing/render-test.exe
& .local/testing/render-test.exe
```
