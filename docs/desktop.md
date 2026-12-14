# 桌面与本地运行

本工坊运行一个 Go 业务进程，进程内装配自己的 Core。默认端口 9361；账号、密钥、模型、任务和文件属于本工坊的数据根。公共桌面壳来自 Core 的 `packages/js/runtime/desktop`。

在 `web/` 下单独运行 `pnpm exec vite --host 127.0.0.1` 时，`/v1` 默认代理到本工坊的 `http://127.0.0.1:9361`。显式指定的开发代理目标仍优先。单独运行 Vite 不会启动 Go 服务，也不会代办登录。验证账号和写入时，请从本工坊 Go 服务提供的同源页面进入，使用实际配置的端口。

```sh
pnpm run setup --desktop --core-source ../fpl-core
pnpm build:web
go build -o .runtime/bin/fpl-visual ./cmd/fpl-visual
.runtime/bin/fpl-visual init --data-root /absolute/new-workspace --port 9361
.runtime/bin/fpl-visual start --data-root /absolute/new-workspace --port 9361 --web-root /absolute/web
.runtime/bin/fpl-visual status --data-root /absolute/new-workspace
.runtime/bin/fpl-visual stop --data-root /absolute/new-workspace
```

`init` 只面向明确的新目录。普通启动只打开已有库，不升级、不接管来源、不重提未知远端任务。媒体与 Agent 执行需要明确声明的引擎环境；正式程序安装会准备私有引擎与媒体工具。源码入口读取本仓库 `.runtime/local-source.json` 的私有 version 2 配置。

`pnpm start`、`pnpm open`、`pnpm status`、`pnpm stop` 使用当前 Go 源码启动器。桌面保存、窗口与后端所有权、未知任务恢复遵循 [Core 桌面生命周期说明](https://github.com/future-props-lab/fpl-core/blob/main/docs/desktop-lifecycle.md)。插件启用只注册，业务请求可按明确配置启动；停用插件只解绑。

既有外部 Core 根应通过提供方显式停止、保全和 `migrate-embedded` 迁入，不可用新 `init` 覆盖。停止状态下的业务与 Agent 配置转换使用 `upgrade`。具体数据边界见 Core 的 `docs/embedded-go.md`。
