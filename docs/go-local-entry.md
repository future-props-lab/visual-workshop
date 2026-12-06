# Go 本地源码入口

`pnpm start`、`pnpm open`、`pnpm status`、`pnpm stop` 默认使用本应用的 Go 运行配置。默认文件为私有的 `.runtime/local-source.json`，也可显式指定：

```sh
pnpm start -- --runtime /绝对路径/runtime.json
pnpm open -- --runtime /绝对路径/runtime.json
pnpm status -- --runtime /绝对路径/runtime.json
pnpm stop -- --runtime /绝对路径/runtime.json
```

启动器只控制视觉工坊，传递配置中明确的 Python 图片引擎、媒体脚本与 FFmpeg 目录。本地进入沿用本机账号，进入本应用首页。缺少必需的图片或视频预览引擎时，Go 进程拒绝启动，避免原图能下载但预览全部报错仍宣称就绪。

version 2 配置对应嵌入公共 Core 库的单后端；version 1 仅保留已经显式绑定的外部 Core 迁入兼容根。旧账号、项目、素材和未完成任务必须经交接保留，不能用新初始化替代原数据。当前进程的配置不能通过再次 start 热替换；更新先经过原提供方的保存／任务屏障，不能强行清除未确认的会话或回执。

原 Python 启动器完整保留，只有显式历史兼容命令才使用：

```sh
pnpm start -- --legacy-python
pnpm stop -- --legacy-python
```

功能验收：`twp --project . run --criterion previews.runtime`。它读取忽略目录中已核验的真实失败原件，在新的隔离账号和项目中验证正常入口的预览及重启；不修改来源项目，不触发模型。
