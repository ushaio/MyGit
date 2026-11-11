# MyGit

以 worktree 为中心的桌面 Git 客户端，使用 Go + [MyGo](https://github.com/egoist/mygo) **原生 UI**（`github.com/egoist/mygo/ui`）构建，不依赖 HTML/JS/WebView，也没有前端构建链。

本项目是 `mygit-wails3`（Wails v3 + React）的 MyGo 重构版本：后端 Git 能力与交互模型保持一致，界面全部用 MyGo 官方 `ui` 组件绘制。底座参考了同源的 [OneGit](https://github.com/oneo-me/onegit)（MIT）。

## 特性

- **多文件夹工作区**：把多个文件夹加入侧栏，自动发现其中的 Git 仓库，支持置顶、分组、选择图标、移除/恢复。
- **worktree 为中心**：一个仓库的多个 worktree 作为上下文切换单位；切换只改读取目标，不执行 `git checkout`。
- **完整 Git 视图**：暂存/未暂存改动、逐行 diff 与暂存、提交图、引用（分支/远端分支/标签）、stash、rebase（含交互式）、compare、blame、文件历史、历史搜索。
- **写操作**：提交、修改上次提交、提交并推送、fetch/pull/push、merge、rebase、cherry-pick/revert、reset、创建/删除分支与标签、远端管理、批量操作等；所有写操作都由显式点击触发。
- **内置终端**：基于 PTY 的多标签终端，可按仓库保存启动快捷方式。
- **AI 提交信息**：在提交框点击「AI 生成」，按已暂存改动调用 OpenAI 兼容端点生成 Conventional Commits 信息；设置中可配置地址、密钥、模型（可拉取模型列表）与提示词。
- **工作流**：GitHub Actions 面板，列出工作流与运行记录、查看任务与步骤日志、手动触发（读取 `workflow_dispatch` 参数）、重跑、取消、打开网页；GitHub 令牌保存在系统凭据库。Gitee/GitCode 为只读网页入口。
- **双语 + 主题**：中英双语（默认跟随系统/简体中文），明暗主题跟随系统并可切换。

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

## 数据目录

用户数据位于 `~/.mygit`（`config.yaml` 偏好、`state.yaml` 界面状态）。可通过 `MYGIT_DATA_DIR` 覆盖（见 `main.go`）。

### 从旧版（Wails）迁移

首次运行、且 `~/.mygit/config.yaml` 不存在时，会自动读取 `~/.mygit-wails3/workspace.json` 并转换（roots、分组、选中项、worktree、草稿、终端快捷命令、主题/语言、AI 设置，以及系统凭据库里的 GitHub 令牌）。

也可以手动执行，替换现有数据前会自动备份为 `*.bak-<时间戳>`：

```sh
go run ./cmd/importwails                                   # ~/.mygit-wails3 → ~/.mygit
go run ./cmd/importwails -from DIR -to DIR -force=false    # 自定义目录 / 不覆盖
```

强制重新导入：以 `MYGIT_IMPORT_WAILS3=1` 启动应用即可。

## 许可

MIT。见 [LICENSE](LICENSE) 与 [NOTICE](NOTICE)。
