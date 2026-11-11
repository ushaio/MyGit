# 更新日志

本项目所有值得注意的变更都会记录在此文件中。

格式遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [未发布]

### 新增

- 首个 MyGo 原生 UI 版本：以 `OneGit`（MIT）的 MyGo 实现为底座重构 `mygit-wails3`，界面全部改用 MyGo 官方 `ui` 包绘制，移除前端构建链与 WebView 依赖。
- 多文件夹工作区、仓库发现、置顶/分组/图标、worktree 切换。
- 完整 Git 视图：暂存与未暂存改动、行级 diff 与暂存、提交图与详情、引用（分支/远端分支/标签）、stash、rebase（含交互式）、compare、blame、文件历史、历史搜索。
- 内置多标签终端与每仓库启动快捷方式。
- **AI 提交信息**：提交框新增「AI 生成」按钮；设置新增 AI 分类（服务地址、API 密钥、模型列表拉取、提示词）。
- **工作流**：仓库标题栏新增「工作流」页；支持 GitHub Actions 工作流与运行记录、任务/步骤日志、手动触发（`workflow_dispatch` 参数表单）、重跑、取消、打开网页；GitHub 令牌存入系统凭据库；Gitee/GitCode 只读网页入口。
- 中英双语与明暗主题。
- **应用数据迁移**：首次运行时自动把旧版 `mygit-wails3` 的 `workspace.json` 转成 `~/.mygit/config.yaml` + `state.yaml`（roots、分组、选中项目/worktree、提交草稿、diff 换行、终端快捷命令、主题/语言、AI 设置），并迁移系统凭据库中的 GitHub 令牌。新增 `go run ./cmd/importwails` 命令行，替换前自动备份；`MYGIT_IMPORT_WAILS3=1` 可强制重新导入。

### 变更

- 应用名、标识、数据目录改为 MyGit / `io.github.ushaio.mygit` / `~/.mygit`。
- 外部 `onevra` 组件依赖改为内联的 `mygit/kit`（纯 `mygo/ui` 实现），依赖图仅保留 MyGo 官方包。
- **UI/UX 重做（Ink & Iris）**：冷纸底色 + 单一靛紫强调色，语义绿/红/琥珀只用于 Git 改动与 CI 状态；整体 4px 小圆角与 1px 细线取代原来的 8px 药丸；侧栏为略亮的轨道，选中项加细强调色左轨。
- 工具栏按钮与分段控件改为硬朗小圆角，与整体几何一致；Windows 关闭 Mica 半透明，改用实色配色以保证主题色准确。
- 空状态：未打开项目时显示用途说明与「添加文件夹」主操作；搜索快捷键标签随平台显示 `Ctrl F` / `⌘F`。
- 默认窗口尺寸提升为 1240×820（最小 960×640），侧栏默认 244；引用区默认加宽，完整显示「Current changes」。
- 提交框：AI 生成按钮移到「修改上次提交」同一行，提交按钮独占操作行，窄面板下不再被挤压。
- 工作流：状态文本随语言本地化，运行元信息分隔符改为 `/`。
- 设置菜单快捷键改用 `CmdOrCtrl+,`，在 Windows 上为 `Ctrl+,` 而非 macOS 的 `Cmd+,`。

### 修复

- 迁移的分组默认显式展开（`open: true`），不会在首次启动或旧实例保存后变成折叠；同时核实分组 id、成员归属（12 条）与顺序均正确迁移。

### 移除

- 移除 Wails v3 服务层与 React/TypeScript 前端。
