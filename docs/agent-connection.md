# 连接已运行的桌面工坊

`connect-agent` 公开 CLI 从已初始化的工坊状态导出插件连接凭据，不重新初始化账号、数据库、项目或服务：

```sh
PYTHONPATH=python .runtime/venv/bin/python -m fpl_visual.cli connect-agent \
  --state-root /path/to/existing-state --port 19660 --output /private/path/plugin.json
```

输出必须为私有文件，CLI 使用原子写入和 0600 权限，不在控制台输出 token。未初始化的状态或缺少输出路径会拒绝。端口必须与当前运行服务一致，调用方配置连接前应通过认证项目读取验证。

独立 DSH 连接器 0.1.1 支持 Harness rc.1 和 rc.5，通过自身 `configure` 命令保存端点与凭据文件定位，不需要手改 DSH profile。原生创作工具直接访问本应用公开 HTTP；独立 Core DSH 插件只作为可选应用目录登记，模型和任务仍由工坊配置的 Core 执行能力处理。
