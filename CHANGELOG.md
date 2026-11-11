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

### 变更

- 应用名、标识、数据目录改为 MyGit / `io.github.ushaio.mygit` / `~/.mygit`。
- 外部 `onevra` 组件依赖改为内联的 `mygit/kit`（纯 `mygo/ui` 实现），依赖图仅保留 MyGo 官方包。

### 修复

### 移除

- 移除 Wails v3 服务层与 React/TypeScript 前端。
