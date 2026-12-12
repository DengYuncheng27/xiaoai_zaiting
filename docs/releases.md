# 并行开发与发布

Mac mini 长期运行体验版，允许多个功能一起试用。每项功能单独验收，验证稳定后再进入主干。部署到家里和向 GitHub 发布是两步独立操作。

| 位置 | 用途 |
| --- | --- |
| `stable` | 维护者本机的稳定主干。新功能从这里开始，代码只在按功能验收后合入。 |
| `codex/<功能>` | 单个功能的开发和修复，保留可独立合入的提交。 |
| `dev` | Mac mini 的长期体验分支。以 `status` 返回的运行提交核对实际版本。 |
| GitHub `main` | 对外发布的稳定源码。维护者通过独立的 `publish/main` 准备公开提交。 |

普通公开克隆可以直接用 `main` 作稳定主干，不需要复制维护者的私人分支结构。下文的命令以维护者本地的 `stable` 为例。

## 每个会话有自己的工作目录

同一功能继续用原工作目录。新功能从稳定主干新建独立分支和 worktree，避免多个会话在同一目录切换分支、暂存或覆盖文件。

```powershell
git status -sb
git worktree list
git log --oneline --decorate -5 stable
$checkout = Join-Path $HOME '.codex/worktrees/speaker-volume/zaiting'
git worktree add -b codex/speaker-volume $checkout stable
Set-Location $checkout
```

用实际功能名替换 `speaker-volume`。只提交自己的改动。若依赖另一个尚未验收的功能，记录依赖关系，一起放到体验版验证，等依赖稳定后再按顺序合入主干。修复仅在体验版出现的问题时，优先回原功能分支修复，保留可单独提取的提交。

## 集成和验证

功能分支本地验证、体验版组合验证和稳定主干独立回归都要覆盖本次改动。测试使用独立端口、临时数据和静音演示。常用命令如下。

```sh
git status -sb
git diff --check
go test ./...
go vet ./...
node --test tests/*.test.mjs providers/qq/server.test.cjs
sh tests/mac-release.sh
```

网页改动还应构建程序并跑[浏览器回归](development.md#验证)。手工体验可用 `go run . -mode demo -listen 127.0.0.1:28563`。静音演示不会连接家庭服务。准备上机前记录通过测试的功能提交号，后续验收使用这个确切版本。

## 部署体验版

1. 用 [`status`](#打包与切换) 读取 Mac mini 的运行提交，与 `git rev-parse dev` 对照。若其他会话已上线更新，先核对两者的历史。运行提交包含当前 `dev` 时可以快进对齐。若发生过回退或历史分叉，先核实差异，避免覆盖已上线的功能或重新带入故障版本。
2. 从最新 `dev` 建临时候选分支，只合入通过本地测试的功能提交。冲突在候选分支处理，不将其他试用功能合回原功能分支。每次重试使用新的候选分支名，保留原提交可追溯。
3. 在候选分支上做组合回归。使用 `stage` 打包并静音验证，确认仍以当前运行版本为基础，再用 `activate` 切换。支持 `ZAITING_STAGE_BASE` 的脚本可将它设为本次 `status` 返回的完整运行提交号，同时检查本地和主机上的版本。多个会话可以同时开发，发布按顺序进行。若运行版本已变化，基于新的运行版本重新合并和验证。
4. 再用 `status` 确认服务健康且运行提交与候选提交一致，才把本地 `dev` 快进到该提交。仅做 `stage` 时保留候选分支，不移动 `dev`。失败时检查实际运行版本，必要时按[回退说明](#打包与切换)恢复。

下面以音量功能为例。命令在自己的干净工作目录执行，切换分支前先保存已验证的提交号。每步成功后再继续。

```powershell
$feature = git rev-parse codex/speaker-volume
git switch -c codex/preview-volume dev
git merge --no-ff --no-edit $feature
git diff --check dev HEAD
```

完成组合测试、切换和版本核对后，在自己的工作目录短暂切换到 `dev` 进行快进。如果别的会话正在使用该分支，先核对它的进度，避免并发改写。

```powershell
git switch dev
git merge --ff-only codex/preview-volume
git switch codex/speaker-volume
```

## 按功能验收

- 记录试用的功能提交、对应的体验版提交、已验证的场景和结果。播放、进度或多音箱改动要覆盖相应的实际使用场景。仅构建成功、健康检查通过或暂时没人反馈，都不足以证明功能稳定。
- 发现问题时继续在原功能分支修复，重新走体验流程。需要先撤出某项功能时，在体验候选中单独撤销对应改动，复测其他功能，保留其他会话的成果。
- 验收通过后，从最新 `stable` 新建独立候选，只合入通过验收的确切功能提交和已验证的依赖。检查差异，重跑相关测试，确认脱离其他体验功能也能正常工作。若旧功能分支混有其他试用代码，先在干净分支挑出目标改动并重新验证。

```powershell
# $feature 是已验收的完整提交号，不能用仍在变化的分支最新提交替代。
git switch -c codex/verify-volume stable
git merge --no-ff --no-edit $feature
git diff --stat stable HEAD
git diff --check stable HEAD
```

稳定候选通过独立回归后才执行下列步骤。若快进失败，说明主干已变动，基于新主干重新验证。不要将 `dev` 整体合入稳定主干。

```powershell
git switch stable
git merge --ff-only codex/verify-volume
git switch codex/speaker-volume
```

例如音量功能已验收，歌词功能仍在观察，两者都可以留在 Mac mini。此时稳定候选只包含音量改动。稳定主干更新后，Mac mini 仍运行体验版。

## 发布源码

按稳定版本发布，不按时间或部署次数自动推送。公开克隆可以按常规分支和拉取请求流程发布。维护者从最新的公开 `main` 出发，在 `publish/main` 上应用已验收的稳定改动，保留远端更新，按[公开源码前的检查](development.md#公开源码前)核对差异、隐私、第三方许可和测试结果。只推送审核后的公开提交，不推送私人分支、体验版历史或全部标签。发布后核对远端提交和文件。

## 可选的 QQ 音乐组件

`tools/mac.mjs` 不更新 QQ 音乐组件。启用 QQ 音乐时，另按[部署指南](setup.md#启用-qq-音乐)维护组件。已安装的主服务只需在同一 Compose 项目启动 `zaiting-qq`，例如 `docker compose -f compose.yaml -f compose.qq.yaml up -d --build --no-deps zaiting-qq`。用主服务的基础配置更新时，不加 `--remove-orphans`，否则 Compose 会移除独立的 QQ 组件。切换主服务前后均检查已连接平台，不用真实设备试播。

## Mac mini 的现有家庭服务

### 打包与切换

`stage` 从当前 Git 提交提取构建所需文件，在本机补齐依赖并运行测试，将构建材料打成 `.tar.gz`，通过 SSH 传到 Mac mini。Mac 核对 SHA-256 后构建镜像并静音验证。运行 `activate` 才会切换到新镜像。整个过程使用 Mac 原有的配置和数据卷，无需从 GitHub 拉取代码。

工具针对已按本项目 Compose 部署的 `~/Zaiting/src`，需要原有的 `.env`、`zaiting:home`、`zaiting_private` 和已启用播放的家庭模式。首次安装请按[家庭部署指南](setup.md)操作。使用 Node、Git、Go、tar 和系统 OpenSSH。SSH 别名和认证由本机管理，首次连接先确认主机指纹。示例中的 `home-mac` 替换为已配置的 SSH 别名或 `用户名@地址`，也可以用本机的 `ZAITING_SSH` 环境变量。

| 命令 | 对服务的影响 |
| --- | --- |
| `node tools/mac.mjs pack` | 仅本机。打包已提交的构建文件，补齐 Go 依赖并运行测试，输出大小和校验值后清理临时文件。 |
| `node tools/mac.mjs status home-mac` | 只读核对当前运行镜像、数据卷、健康状态，以及主机路径中是否有可选的妙播发送端、FFmpeg 和 Cargo。不扫描音箱，也不读取发送端密钥。 |
| `node tools/mac.mjs stage home-mac` | 传输并校验构建包。构建候选镜像，使用仅监听回环的临时演示容器验证，随后移除演示容器。不会挂家庭数据卷或切换线上镜像。 |
| `node tools/mac.mjs activate home-mac` | 只启用当前提交对应、已准备好的候选镜像。重建 app 容器会中断播放。 |
| `node tools/mac.mjs rollback home-mac` | 切回最近一次成功切换前的程序镜像。数据卷和其中的设置不会回退。 |

准备版本和正式切换可以间隔任意时间。两个会话同时操作时，Mac 上的目录锁只允许一个进入。准备后如果别的版本先发布，切换会被拒绝，先把新改动合回再重新准备。更改了 Compose 配置则单独检查部署方式。检测到启动失败、健康检查失败或家庭回到初始化页面时，脚本会尝试恢复原镜像。连接中断时先用 `status` 核实运行状态。如果锁残留，先核实没有发布在运行。

### 可选的全屋播放验证

要在 Apple 芯片 Mac 上一起验证[妙播发送端](../extras/miplay/README.md)，打包端需要可编译 `aarch64-apple-darwin` 的 Rust 工具链，主机需安装 FFmpeg。设置 `ZAITING_STAGE_MIPLAY=1` 后执行 `pack` 或 `stage`，脚本会从同一次 Git 提交编译主程序和发送端。未设置时沿用普通镜像流程。

可以把 `status` 显示的线上完整提交号填入 `ZAITING_STAGE_BASE`。准备前脚本会验证候选包含该提交，主机也会核对运行版本仍然匹配。全屋播放验证会最多检查三次，至少一次同时发现两台支持妙播的设备才通过。这里没有访问家庭账号，是否已绑定仍需在播放器里确认。

`stage` 先做静音转码自检，再用随机回环端口和一次性密钥启动临时发送端。独立只读容器运行 `-check -miplay`，仅打印发现的妙播设备数量。这个数量不代表绑定状态或试播结果。验证结束后停止临时进程并删除密钥。通过验证的程序和对应源码在主机的 `~/Zaiting/miplay-staged/<完整提交号>/`，不会写入运行中的数据卷，也不会自动启用。可选的发送端需要另行启动和连接。

### 首次安装 Mac 登录启动项

确认要切换播放器、启用全屋播放，且 Mac 已登录桌面后，可仅为本次 `activate` 设置 `ZAITING_INSTALL_MIPLAY=1`。需要已通过全屋播放验证的同一提交。脚本会核对发送端校验值，在 `~/Zaiting/miplay/` 安装程序、生成私有密钥，并配置[用户登录启动项](https://developer.apple.com/library/archive/documentation/MacOSX/Conceptual/BPSystemStartup/Chapters/CreatingLaunchdJobs.html) `local.zaiting.miplay`。首次安装会先验证至少两台已绑定的音箱，再在私有卷中创建 `miplay.json`。已有配置、目录或同名启动项会保留，并停止这次安装。切换后由新容器再次核对已绑定音箱。失败时脚本尝试恢复原镜像并清理本次安装。

### 更新已安装的妙播发送端

需要更换发送端时，先按上面的全屋播放流程执行 `stage`，再为本次 `activate` 设置 `ZAITING_UPDATE_MIPLAY=1`。这个选项只适用于本工具安装的登录启动项，不能与首次安装选项一起使用。切换会中断全屋播放。脚本核对旧程序与原提交的候选副本，备份旧程序并沿用密钥和登录启动项。Mac 可能再次请求本地网络权限。新程序需先通过与现有配置的连接检查，再切换播放器。如果失败，脚本会尝试恢复旧程序。完成后使用 `status` 分别核对播放器和发送端版本。

普通更新不用设置上述变量。普通切换和手动回退只更新运行镜像，保留独立的发送端、Mac 上原有的源码目录、Compose 文件、私有配置和卷。当前程序版本以 `status` 的镜像和 Git 提交为准。不要在旧源码目录直接运行 `docker compose up --build`，那会重新编译旧版本。部署包只取 Git 提交里的构建输入，排除 .git、本地设置、家庭数据和截图。首次上传 GitHub 另见 [公开源码前的检查](development.md#公开源码前)。
