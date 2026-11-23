# 视觉创作工坊

独立迁入 FPL 的现有工坊界面和业务服务，同时提供 DSH 插件与 Core 应用登记。关闭 DSH 后，工坊服务与任务继续运行。

包含图像/视频项目、自由画布、生成任务、设定卡库、分镜、三维预演、项目快照与素材管理。原编辑界面、CAS 版本校验、幂等回执和恢复逻辑随仓库迁入；公共模型通过 Core 0.3.1+ 使用。

## 独立运行

需要 Python 3.12+、uv、Node.js 22+、pnpm、FFmpeg（含 ffprobe）。首次启动为空配置，不读取旧 FPL 数据和账号。

```sh
git clone https://github.com/dsh-plugin-fpl/dsh-visual-workshop.git
cd dsh-visual-workshop
python3 scripts/setup.py
node scripts/application.mjs start
node scripts/application.mjs open
```

服务仅监听 `http://127.0.0.1:9360`。`open` 创建一次性登录票据并在浏览器打开，票据不输出到终端。`status` 查看就绪状态，`stop` 优雅停止本应用。状态、私密配置、日志、构建和环境位于 `.runtime/`。可用 `.runtime/venv/bin/python -m fpl_visual.cli --help` 查看自定义端口和状态目录入口。

## 安装为 DSH 插件

```sh
pnpm pack --pack-destination .runtime/packages
```

通过 DSH 正常插件管理安装 Core 0.3.1+ 和本插件 tarball。插件配置 `endpoint` 为 `http://127.0.0.1:9360`，`credentialFile` 为本仓库 `.runtime/application/plugin.json` 的绝对路径。该文件由初始化生成，仅所有者可读；不要粘贴到聊天或提交 Git。

插件只连接服务、登记应用和提供工具。服务未就绪时，Core 不展示可打开的运行入口。工具支持列出项目、查询公开操作及执行原应用操作；文件输入输出使用 Core 资源 ID。安装插件不会自行启动、停止或迁移业务服务。

## 连接公共能力与另一工坊

在 Core 集成中心创建专用配对凭据，保存为权限 `0600` 的 JSON 文件（含 `id`、`token`），然后运行：

```sh
.runtime/venv/bin/python -m fpl_visual.cli connect-core --pair-file /absolute/path/pair.json
```

也可传 `--launch-file` 使用 Core 正常启动器生成的受保护登录链接创建配对。供应商密钥留在 Core，本应用只保存可撤销的连接凭据。Core 无模型时，编辑和导出仍可用；生成明确反馈尚未配置。

视频片段交接需要两个独立服务互相配对。在视觉工坊运行 `pair-invitation --output /absolute/path/invitation.json`，两分钟内在剪辑工坊运行 `link-app --launch-file /absolute/path/invitation.json`。媒体通过受限 HTTP 复制为目标应用自己的资源，不共享数据库、文件路径或账号 ID。

生成提交回执丢失时，后台保留未知状态，不自动重提。核对 Core 原始任务后可运行 `reconcile --task-id ORIGINAL_VISUAL_ID --core-task-id ORIGINAL_CORE_ID`；服务逐项核验请求后恢复投影。

## 验证与发布

```sh
.runtime/venv/bin/python -m pytest -q tests
node --test tests/plugin.test.mjs
node scripts/build-web.mjs
python3 scripts/release-service.py
```

独立服务归档和 DSH tarball 分开输出到 `.runtime/packages/`。服务归档包含编译界面和完整源码；解包后运行 setup 建立本机环境。DSH tarball 只有连接层，不带业务数据库和 Python 环境。

[迁移范围](docs/migration.md)、[架构决策](docs/decisions.md)、[来源记录](docs/source-extraction.json)、[验证结果](docs/verification.md)。源码来源 SHA256 可追溯；私人的角色与品牌素材仅随本机交付，GitHub 使用仓库内通用图标。Noto 字体授权见 Python 渲染素材目录。

旧 FPL 数据导入与供应商真实付费生成需要另外执行显式数据迁移和带凭据验收；本次隔离验收不接触旧数据、不发送付费请求。FPL 已退役的自动审核入口保持退役状态，通用模型/Agent/集成管理由 Core 提供。
