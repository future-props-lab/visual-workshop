# Go 源码热开发

视觉工坊完成原账号的 `migrate-embedded` 后，继续沿用 `.runtime/local-source.json`
的 version 2 配置、原数据目录、账号和业务端口。热开发不会初始化替代账号，
也不会启动或探测独立 Core 服务。

在联合工作区使用现有入口：

```sh
node scripts/dev-workshops.mjs visual-workshop --desktop
```

前端地址为 `http://127.0.0.1:19760/__desktop/entry`。Vite 只提供源码页面和开发代理，
业务仍由原配置中的单个 Go 后端处理；原业务地址继续有效。代理仅接受自己的本机
Host 和 Origin，浏览器身份、CSRF、业务归属仍由应用验证。没有额外配对或授权步骤。
`--legacy-python` 显式选择保留的旧 Python 开发方式。

独立仓库可用以下前台入口；Core 源码和 Go 工具链可显式指定：

```sh
FPL_CORE_SOURCE_ROOT=/absolute/fpl-core FPL_GO_BINARY=/absolute/go npm run dev
# 打开已有 Electron 源码外壳：npm run dev:open
```

`--runtime <私有配置>`、`--core-root <Core源码>` 和 `--port <前端端口>` 可覆盖默认值。
配置仍必须是私有常规文件。前台入口退出只关闭开发前端；需要停止业务时，使用
应用正常 `stop`。联合工作区的 `stop` 则先让自己的桌面窗口保存关闭，再走应用
公开停止流程，不对业务进程发送终止信号。

React/CSS 使用 HMR，保持当前页面。需要整页刷新时先调用应用实际的保存与关闭
协议；存在冲突、正在恢复或缺少保存入口时保留页面并显示提示，不自动丢弃输入。

Go、SQL、Go 嵌入的 JSON 与登录页模板变化先捕获不可变源码副本，在独立 `go.work`
中编译；不修改联合工作区的 `go.work`。编译期间源码再次变化则等待新版本。
编译失败保留旧后端。候选成功后使用原二进制的公开 `stop`，等待窗口实际保存、
写入完成及本应用任务检查；拒绝时恢复旧后端并等待重试，不按超时清理会话。
停止确认后才原子切换私有配置中的二进制，并用完整预览环境正常启动。启动结果
不明时保留候选和原配置备份，观察同一次启动，不再并发切换其他候选。

后端更新期间不强制刷新页面。短暂断连返回 503，原身份 Cookie 与数据目录保持。
开发产物、源码副本、日志和上一份运行配置放 `.runtime/source-development/`，
不写入项目业务库、不提交个人数据。前端源码使用 600ms 文件轮询，兼容编辑器的
原子替换写入和不同进程修改文件；开发服务器关闭后停止监听。

验收包含真实独立 Go/Vite/Chrome：CSS 变更保持输入、未提交上传弹窗拒绝切换且
旧 boot 不变、实际提交保存后重载自己的后端、账号与内容保持、零模型调用。
截图与 trace 由 TestWithProof `development.hot` 保留，人工视觉审阅单独进行。
