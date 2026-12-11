# DSH 接入

本插件注册 `visual-workshop` 的公开工具与应用入口，使用公共 Core 连接器传输。业务与内嵌 Core 都在本工坊自己的 Go 进程中执行。

连接运行中的应用时配置本机 endpoint 与由该应用显式签发的 credentialFile。明确按需托管时设置 `manageService: true`、`goExecutable`、`goDataRoot`、`goWebRoot`，选择既有且归属匹配的数据根。

启用只注册和探测，业务请求前才启动。解除注册只解绑；停止由显式生命周期操作经保存屏障完成。旧 Python 服务目录、统一 Core 配对和启用自动初始化已经移除。程序安装与初始化分开，修复保留既有账号和业务数据。

本地运行见 [桌面与本地运行](desktop.md)。
