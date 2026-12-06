# 验证

- Python 回归：18 个，使用隔离数据库与 Core 协议夹具；原业务单元断言保留。
- 真实 Core HTTP/WS：六应用双账号登录、私人资源隔离、初始 owner 映射；Core 模型任务与资源、跨应用交接实际执行。
- 功能组合：PPTX 导出、思绪知识库/逐篇社区授权/官方导入/写作/飞书完整同步、Galgame 剧情、录音 WAV 导入与转录、FFmpeg 片段复制与目标画布可读。
- 外部模型与飞书响应是确定性夹具，无真实付费执行。真实供应商账户和公网部署不在本次验证范围。

独立环境中 18 项 Python 与 3 项 Node 测试通过，TypeScript/Vite 生产构建通过。实际服务归档与插件 tarball 已生成。公开 CLI 启动七个真实进程的组合验收通过，实际 Harness 专用 profile 安装七份 tarball 后六个应用登记为 ready；退出 Harness 后应用仍就绪。Chrome 检查应用列表和编辑入口、头像、明暗主题与 1440 / 860 / 390 宽度。总仓库 `scripts/verify_workshops_accounts.py`、`verify-workshops-accounts-ui.mjs`、`verify-workshops-accounts-harness.mjs` 为可复测入口。

证据位于联合工作区 `.local/workshops-accounts/`；运行状态、凭据和本机头像不提交。外部供应商及飞书协议为确定性夹具，不代表真实付费账户验收。
