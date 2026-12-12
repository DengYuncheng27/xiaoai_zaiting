# 并行开发与发布

## 每个会话有自己的工作目录

用一个集成分支汇总功能，每个会话从同一个已验证的提交新建分支和 worktree。分支保存不同的提交，worktree 让各自正在编辑的文件、暂存区和测试输出也分开。两个窗口在一个目录里切分支会影响彼此。

```powershell
git worktree list
git log --oneline --decorate -5 codex/integration
$checkout = Join-Path $HOME '.codex/worktrees/speaker-volume/zaiting'
git worktree add -b codex/speaker-volume $checkout codex/integration
Set-Location $checkout
```

示例里的 `speaker-volume` 换成当前任务名。已有专用工作目录就复用它。新克隆的仓库如果只有主分支，从已验证的主分支建立集成分支即可。功能会话只在自己的目录修改、测试、提交。不要复制另一个会话的在改文件、真实家庭数据或整份构建缓存。

## 集成和验证

由一个会话在 `codex/integration` 所在目录逐个合并。合并前可以用 `git merge-tree --write-tree HEAD codex/speaker-volume` 预查冲突。检查功能之间是否互相影响，即使没有文本冲突也要跑回归。

```sh
git status -sb
git merge --no-ff codex/speaker-volume
git diff --check HEAD^1 HEAD
go test ./...
go vet ./...
node --test tests/*.test.mjs
sh tests/mac-release.sh
```

网页改动还应构建程序并跑 [浏览器回归](development.md#验证)。本地手工体验选一个空闲端口，例如 `go run . -mode demo -listen 127.0.0.1:28563`。静音演示不会连接家庭服务。浏览器回归会另外启动一个临时空家庭，覆盖免登录开关。

## 发布源码

从 GitHub 克隆的仓库可以按常规分支和拉取请求流程发布。若本机还保留独立的私人开发历史，先按 [公开源码前的检查](development.md#公开源码前) 审核本次文件变化。把审核过的代码作为新提交接到最新的公开 `main` 上，保留远端已有改动。不要直接将私人历史合到公开分支，也不要批量推送全部分支和标签。推送后核对远端提交和文件。发布源码不会切换家里的服务。

## Mac mini 的现有家庭服务

工具针对已按本项目 Compose 部署的 `~/Zaiting/src`，需要原有的 `.env`、`zaiting:home`、`zaiting_private` 和已启用播放的家庭模式。首次安装仍按 [README](../README.md#家庭部署) 操作。使用 Node、Git、Go、tar 和系统 OpenSSH。SSH 别名和认证由本机管理，首次连接先确认主机指纹。示例中的 `home-mac` 替换为已配置的 SSH 别名或 `用户名@地址`，也可以用本机的 `ZAITING_SSH` 环境变量。

| 命令 | 对服务的影响 |
| --- | --- |
| `node tools/mac.mjs pack` | 仅本机。打包已提交的构建文件，补齐 Go 依赖并运行测试，输出大小和校验值后清理临时文件。 |
| `node tools/mac.mjs status home-mac` | 只读核对当前运行镜像、数据卷和健康状态。 |
| `node tools/mac.mjs stage home-mac` | 传输并校验构建包。构建候选镜像，使用仅监听回环的临时演示容器验证，随后移除演示容器。不会挂家庭数据卷或切换线上镜像。 |
| `node tools/mac.mjs activate home-mac` | 只启用当前提交对应、已准备好的候选镜像。重建 app 容器会中断播放。 |
| `node tools/mac.mjs rollback home-mac` | 切回最近一次成功切换前的程序镜像。数据卷和其中的设置不会回退。 |

准备版本和正式切换可以间隔任意时间。两个会话同时操作时，Mac 上的目录锁只允许一个进入。准备后如果别的版本先发布，切换会被拒绝，先把新改动合回再重新准备。更改了 Compose 配置则单独检查部署方式。检测到启动失败、健康检查失败或家庭回到初始化页面时，脚本会尝试恢复原镜像。连接中断时先用 `status` 核实运行状态。如果锁残留，先核实没有发布在运行。

工具只更新运行镜像，保持 Mac 上原有的源码目录、Compose 文件、私有配置和卷不变。当前程序版本以 `status` 的镜像和 Git 提交为准。不要在旧源码目录直接运行 `docker compose up --build`，那会重新编译旧版本。部署包只取 Git 提交里的构建输入，排除 .git、本地设置、家庭数据和截图。首次上传 GitHub 另见 [公开源码前的检查](development.md#公开源码前)。
