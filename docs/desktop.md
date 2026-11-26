# 视觉工坊桌面候选

当前为 macOS Apple Silicon 的迁移候选。Core 在视觉产品 Python 后端进程内运行，桌面不需要另行启动 Core；旧 `serve` 和 DSH 接入仍保留过渡入口。

Dock 与窗口使用本应用 Logo；本机有品牌头像时优先使用，否则使用仓库自带的通用图标。

桌面启动后先打开本产品的 Core 首页（`/core/`），点击项目入口进入对应工坊。工坊的“返回首页”回到同一产品的 Core 首页；编辑器的“返回项目列表”仍保留原有含义。

## 开发与构建

独立克隆本仓库后即可安装。需要 Git、Python 3.11+（安装脚本）、Node.js 22.12+、pnpm、uv；后端 Python 由 uv 按项目要求准备。

```sh
pnpm run setup --desktop
pnpm --dir desktop start
```

`setup` 按 `fpl-core.lock.json` 下载固定提交到 `.runtime/core-sources/`，通过 `.runtime/core-source` 选择依赖；自动安装 Python 包、构建公共 UI 和产品界面。无需手动克隆或启动 Core。再次运行默认 setup 会回到固定版本，不会自动跟随 Core 的 main。

联合开发时显式选择本地 Core（保留 editable Python 引用）：

```sh
pnpm run setup --desktop --core-source ../fpl-core
```

本地 Core 的 Python 实现修改后重启产品；公共 UI 修改后重新运行此命令来构建并刷新产品依赖。选择只保存在忽略的 `.runtime` 中，不改提交内的依赖锁。切回固定版本使用 `pnpm run setup --desktop`。更换来源前先退出产品。

升级公共依赖时更新 `fpl-core.lock.json` 的完整提交 SHA；若包版本或依赖变化，同时更新 Python/npm 清单与锁文件，再重新运行 setup 和验收。

桌面默认使用独立用户数据目录；`FPL_DESKTOP_STATE_ROOT` 可指定隔离验收目录。首次从空状态初始化，已有外部 Core 的 `identity.json` 不会直接转为桌面账号，须先显式迁入新的桌面目录。

由公共构建器生成自包含应用：

```sh
python3 .runtime/core-source/scripts/package-desktop.py \
  --product . --module fpl_visual --application-id dsh-visual-workshop \
  --title 视觉创作工坊 --path /core/ --port 9366 --dmg
```

产物在 `.runtime/desktop/<desktop版本>/`。构建目录已存在时停止，不覆盖已验收候选。使用当前锁文件与公共 wheel；正式公开分发需另行签名、公证和核对第三方运行组件的许可材料。

## 旧状态迁移

先正常停止旧视觉服务和旧 Core，再执行以下命令；目标必须为全新目录，原件始终保留：

```sh
.runtime/venv/bin/python -m fpl_visual.desktop_migration \
  --source-state /absolute/old-visual \
  --source-core /absolute/old-core \
  --target /absolute/new-desktop-state
```

把 `FPL_DESKTOP_STATE_ROOT` 指向目标后启动桌面。迁移保存成对来源快照，保留账号、项目及资源 ID，重加密 Core 凭据，清除旧浏览器会话。未确认任务保留历史，不自动重执行付费请求。重复执行不覆盖已发布目标的新写入；转换中断从首次快照恢复。迁移回执与快照包含私人状态，只能由本机所有者读取。

## 实际验收与待办

0.2.0 候选通过真实 Electron 启动、自动产品会话、模型和集成页面、明暗主题与 860 像素窗口、包内 FFmpeg 编码与 ffprobe 检查、正常后端关闭。最终报告见联合工作区 TestWithProof 的 embedded-desktop 功能。截图报告留待人工审阅，未代替用户确认。Core 253 项、视觉 Python 44 项及前端 58 项回归通过；生成集成用例只模拟收费供应商，其他任务、资源与导入链路真实执行。

其余五工坊已接入库化与桌面，跨产品交接及 DSH 桌面端点组合仍待验收。活动任务退出提示已实现，人工交互分支未全面覆盖。安装包仅本地 ad-hoc 签名，未做公开分发、公证或覆盖用户原数据。
