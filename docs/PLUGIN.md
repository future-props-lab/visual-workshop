# dsh-fpl-visual-workshop

连接本机独立工坊服务，登记应用入口并提供项目与编辑工具。服务独立运行，插件托管模式随 Harness 退出正常停止服务。

配置独立服务地址与初始化生成的私有 plugin.json 路径。安装、使用与完整文档：[GitHub](https://github.com/dsh-plugin-fpl/dsh-visual-workshop)。


## 插件开关与本机服务（0.5）

按用户选择，启用插件会调用所属应用公开启动器，等待就绪后登记；关闭、卸载或退出 Harness 会正常停止该服务，保留项目、账号、配对与任务回执，不自动重提结果未知的付费调用。Core 关闭时先等待依赖工坊停止，再停止自身。

本机安装包保存路径型服务安装描述，不包含解释器、账号或密钥。其他机器请先安装并 setup 独立服务，在插件参数 serviceDirectory 指定正式服务目录。manageService 默认 true；显式设为 false 可保留只连接、服务常驻模式。统一存储下自动定位本应用 plugin.json，原 credentialFile 仍兼容。启动失败会报告原因与安装目录 .runtime/plugin-lifecycle 私有日志；迁移停写期间拒绝从插件启动。
