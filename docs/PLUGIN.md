# dsh-fpl-visual-workshop

连接本机独立工坊服务，登记应用入口并提供项目与编辑工具。服务独立运行，停用插件或退出 Harness 只断开连接。

配置独立服务地址与初始化生成的私有 plugin.json 路径。安装、使用与完整文档：[GitHub](https://github.com/future-props-lab/visual-workshop)。


## 插件开关与本机服务（0.5）

启用插件仅登记能力，首次业务请求按需调用所属应用公开启动器；服务已运行时直接连接。关闭、卸载或退出 Harness 只解绑，应用服务和已提交任务继续运行。显式停止由应用或服务管理入口执行。状态不明的任务先核对原回执，不自动重新提交。

本机安装包保存路径型服务安装描述，不包含解释器、账号或密钥。其他机器请先安装并 setup 独立服务，在插件参数 serviceDirectory 指定正式服务目录。manageService 默认 true；显式设为 false 可保留只连接、服务常驻模式。统一存储下自动定位本应用 plugin.json，原 credentialFile 仍兼容。启动失败会报告原因与安装目录 .runtime/plugin-lifecycle 私有日志；迁移停写期间拒绝从插件启动。

## Go 开发服务的插件授权

先登录对应应用，在「集成 → DSH 插件」显式授权，服务会在自己的私有数据目录写入 `plugin.json`；网页不显示凭据。将该文件路径填入本插件 `credentialFile`，端口变化后需重新配对。只读授权禁止修改；撤销与轮换在应用中完成。当前原生 Go 联调使用独立 CLI 和隔离数据，正式服务载荷的安装与生命周期另行验收。
