# MyGit

以 worktree 为中心的桌面 Git 客户端，使用 Go + [MyGo](https://github.com/egoist/mygo) **原生 UI**（`github.com/egoist/mygo/ui`）构建，不依赖 HTML/JS/WebView，也没有前端构建链。

本项目是原桌面端的 MyGo 重构版本：后端 Git 能力与交互模型保持一致，界面全部用 MyGo 官方 `ui` 组件绘制。底座参考了同源的 [OneGit](https://github.com/oneo-me/onegit)（MIT）。

## 特性

- **多仓库工作区**：选择文件夹后，仅识别 Git 仓库目录，在弹窗中按可折叠的目录树列出仓库，悬停可看完整路径；新仓库默认全选，支持全选、取消全选、逐项勾选和文件夹批量勾选，文件夹复选框显示全选／半选／未选状态。确认后按仓库自己的路径导入侧栏，扫描文件夹不作为项目保存。支持置顶、分组、选择图标、移除与重新导入。
- **worktree 为中心**：一个仓库的多个 worktree 作为上下文切换单位；切换只改读取目标，不执行 `git checkout`。
- **完整 Git 视图**：暂存/未暂存改动、逐行 diff 与暂存、提交图、引用（分支/远端分支/标签）、stash、rebase（含交互式）、compare、blame、文件历史、历史搜索。
- **写操作**：提交、修改上次提交、提交并推送、fetch/pull/push、merge、rebase、cherry-pick/revert、reset、创建/删除分支与标签、远端管理、批量操作等；所有写操作都由显式点击触发。
- **内置终端**：基于 PTY 的多标签终端，可按仓库保存启动快捷方式。
- **AI 提交信息**：在提交框点击「AI 生成」，按已暂存改动调用 OpenAI 兼容端点生成 Conventional Commits 信息；设置中可配置地址、密钥、模型（可拉取模型列表）与提示词。
- **工作流**：GitHub Actions 面板，列出工作流与运行记录、查看任务与步骤日志、手动触发（读取 `workflow_dispatch` 参数）、重跑、取消、打开网页；GitHub 令牌保存在系统凭据库。Gitee/GitCode 为只读网页入口。
- **双语 + 主题**：中英双语（默认跟随系统/简体中文），明暗主题跟随系统并可切换。
- **关于与更新**：设置 → 关于显示版本和运行平台；手动检查新版本，下载后验证签名并安装，可选择立即重启或下次启动生效。

## 技术栈

| 层 | 技术 |
| --- | --- |
| 桌面框架 | MyGo（原生 UI，GPU 绘制：Metal / Direct3D 11 / OpenGL） |
| 语言 | Go 1.27 |
| UI 组件 | `github.com/egoist/mygo/ui`（仅官方 ui 包） |
| Git | 调用 `PATH` 上的 `git` 可执行文件 |

## 开发

需要 Go 1.27+。原生 UI 不需要 Bun、WebView 或 C 工具链。

```sh
go tool mygo dev      # 开发运行（改动 .go 自动重建重启）
go tool mygo build    # 打包到 dist/
go test ./...         # 单元测试（使用真实临时 Git 仓库）
```

`mygo.json` 配置应用名、标识、版本与打包目标；输出目录为 `dist/`。

## 签名更新与发布

更新来自 [ushaio/MyGit Releases](https://github.com/ushaio/MyGit/releases)。`mygo.json` 保存更新验证公钥；签名私钥保存在仓库之外，通过 `MYGO_UPDATER_PRIVATE_KEY` 环境变量交给构建。请备份私钥，后续版本必须使用同一密钥。开发构建和不可写的安装目录不能自行更新。

在 PowerShell 中构建签名更新包：

```powershell
$env:MYGO_UPDATER_PRIVATE_KEY = (Get-Content -Raw "$env:APPDATA\mygo\update-keys\mygit\mygo-update.key").Trim()
try { go tool mygo build } finally { Remove-Item Env:MYGO_UPDATER_PRIVATE_KEY }
```

构建会生成 Windows 安装程序、签名的完整更新归档和 `update-windows-amd64.json`（其他平台有对应清单）。应用只安装签名通过验证的更新。下载和安装期间不要移动应用目录；安装完成后重启会保存当前终端会话，运行中的终端会先提示确认。

发布时，先更新 `mygo.json` 的版本、`CHANGELOG.md` 与 [应用内发布说明](docs/release-notes.md)。把私钥内容保存为 GitHub 仓库 Secret `MYGO_UPDATER_PRIVATE_KEY`，再推送对应 `vX.Y.Z` 标签。`.github/workflows/release.yml` 会测试、构建 Windows/macOS/Linux 并上传到草稿 Release。检查各平台安装包、更新归档、清单及 `SHA256SUMS` 后再发布草稿。各平台串行上传，避免同时覆盖共享校验清单。

现有 `v0.4.1` 及更早发布没有 MyGo 更新清单，须先安装新的 MyGo 版本。macOS 和 Windows 的平台代码签名证书尚未配置；更新归档的 Ed25519 签名不等同于平台代码签名。

## 数据目录

用户数据位于 `~/.mygit`（`config.yaml` 偏好、`state.yaml` 界面状态）。可通过 `MYGIT_DATA_DIR` 覆盖（见 `main.go`）。

## 许可

MIT。见 [LICENSE](LICENSE) 与 [NOTICE](NOTICE)。
