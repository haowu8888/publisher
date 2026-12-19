---
description: Publisher 项目改完代码后的标准收尾流程：本机重建重启、提交推送、Flow 流水线部署并盯到成功
---

# Publisher 收尾交付规则

每次在 `publisher` 仓库完成功能开发、bug 修复或优化并验证测试通过后，按以下顺序自动完成全部收尾，无需再问用户：

## 1. 本机重新构建并重启应用
1. 检查 `%AppData%\Publisher\data.json` 里有没有 `pending` 或 `running` 状态的任务；若有进行中任务则等待或先告知用户，不要强杀。
2. 停掉旧的 `Publisher.exe`（没有进行中任务时：`Stop-Process -Name Publisher -Force` 或 `.dev/stop.ps1`）。
3. 重新构建：`bun run build -- -platform windows/amd64`（需 `BypassSandbox: true`，产物在 `build/windows-amd64/Publisher.exe`）。
4. **必须通过 Windows 交互式计划任务 `PublisherDev` 重启**（`schtasks /Run /TN PublisherDev`），不要在终端命令里直接 `cmd /c .dev\launch.cmd`——否则命令退出时子进程会被一并杀掉。启动后隔几秒再查一次 `Get-Process Publisher` 确认进程持续存活。

## 2. 提交并推送代码
1. 检查 `git status` 和 `git diff`，避免误提交临时文件或密钥。
2. 执行 `git add`、`git commit`、`git push` 推送到 `origin main`。

## 3. Flow 流水线部署并持续跟踪到成功
1. 使用 `agent-browser-cli` 操作用户已登录的日常 Chrome 中的 Flow 页面（`https://flow.haowu.fun/#/pipelines`），找到 `publisher` 流水线并触发运行。
2. **必须持续跟踪运行状态直到最终结束**：
   - 若因网络抖动（如 GitHub 拉取超时）失败，点击重试；
   - 若因代码或构建报错失败，查看原始日志定位问题、修复后重新提交推送并重跑；
   - 直到 Flow 构建并上传 Cloudreve 成功后，再汇报版本号与结果。
