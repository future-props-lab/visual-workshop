# 原生视觉项目文件

公共 `assetapi.Library` 通过显式 `Projects` 端口将以下三个请求交给本应用的 `storage.ProjectFiles`，同一路由只注册一次：

- `POST /v1/files`：原 multipart `upload`、`project_id`、可选 `folder_id` / `display_name`，默认 200 MiB；公开操作号可用 `X-FPL-Operation-ID`，未提供则生成并回显。
- `GET /v1/files?project_id=...`：项目自有素材，以及默认启用的当前普通库链接。链接保留自己的显示名、目录、修订和 reference_id；`include_references=false` 只返回项目自有素材。
- `GET /v1/file-folders?project_id=...`：当前账号项目的真实目录。

普通文件库分支继续使用原接口。项目存在与归属由本应用 `Projects.Get` 核对；项目写入在 Assets 事务内核对原 canvas projection、deleted 和 prepared removal fence。读取前后和昂贵 I/O、发布前后重新核验当前身份；不继承历史引用读取权。

来源是 `python/fpl_visual/media/files.py` 的 `Files.list_assets/upload`、`storage/folders.py`、`storage/projections.py` 和 `scoped_project_files.py`，不修改这些 Source 文件。MIME 声明只作提示，以原格式/签名检查及 canonical MIME 为准；默认名去原扩展名，SVG 按原上传规范化后保存。

原件经有界 ReaderAt、1 MiB 流式私有文件、完整 SHA256 和公共 `Assets.PrepareOriginal` 准备。独立 `visual-project-file-upload-v1` 命名空间复用原 `asset_upload_receipts` 表；只有本次已知新提交的 writing 意图可以 stage，staged 原件与最终 visual_assets/发布回执均精确重读并检查每条写入的 RowsAffected。Assets 元数据及 published 回执在同一事务发布，不改变 Source schema。

旧 writing/staged 和 COMMIT 不明只保留并核对，不据其摘要重获原件写入许可。已发布回执重提会核对真实 metadata、原件全 SHA 与 FD 版本；明确发布事务回滚才清理本次 lease，未知回执保留原件。项目库不因本次上传删除、重置引用或清空已有文件。

上传调用者应保留显式操作号以恢复丢失响应；未发送操作号且整个响应丢失时，服务无法替客户端恢复该随机号。此批不增项目文件夹创建、素材 PATCH/DELETE 或任意项目链接操作。

验证：`go test -race ./internal/storage ./internal/httpapi`；真实合成 MP4 的定向用例另设 `FPL_TEST_MEDIA_TOOL_DIRECTORY` 为受控 FFmpeg 目录。覆盖 >1 MiB PNG/实际 MP4 HTTP 上传和原件 SHA、项目/普通库隔离、链接元数据、目录、并发单原件、staged 重启只读、CSRF/撤权、SQL IGNORE、坏文件和限额。没有付费请求；不据此宣告真实浏览器、83 秒用户素材或完整历史迁入通过。

上传重试通过只读 `GET /v1/file-uploads/{request}?project_id=...` 核对；writing/staged 返回 pending，published 复核实际原件后返回 completed/file，无意图返回 404 也不表示可自动重发。前端以服务/当前账号/项目/目录/显示名和显式用户尝试隔离，保留同一 File 对象的尝试号，已有 UploadJob.requestId 优先；未知响应再次调用只查询回执，不重新 POST。它不按文件内容去重，不在重载后自动恢复上传。

本批前端 pin 从 81e9425 升到 f29faf8，修复已提交助手消费者与旧公共 UI 出口不匹配；这项构建修复不是后端或真实页面验收的证明。

首次真实 Chrome 验收捕获 `POST /v1/visual-workshop/asset-card-links` 404，已保留失败父链并在提供方补齐后重跑。首个完整通过运行是 `2026-12-05T15-12-06-742Z-94ca0031`：生产默认 Core 普通合成用户 SSO、项目选择器上传并加入画布、直接 node-uploads 两条路径均实际播放 640×480 合成 H264，原件完整 SHA 一致；刷新和公开 CLI stop/start 同根后两份原件/节点均保留，1440/390 明暗截图、脱敏 trace 留证，所有触发 API 无失败、0 模型，两个服务最终 pid=0。固定输入为 Core 18aded1、Visual 31748e2、Kit 3dd9fcb；独立前端 Visual 31748e2 / CoreUI f29faf8。

本仓功能目录 `native-project-files.video` 要求截图人审，保留待审阅，不自动 approve。最终执行器还记录实际原件字节数/SHA、播放器宽高/时长/播放进度、传输失败和生命周期取消的区别，并附公开合成样本；没有使用用户账号、83 秒个人素材、46 个生产片段或正式目标。此验收不等于完整历史迁入或正式载荷安装。

最终扩充证据运行 `2026-12-05T15-26-10-627Z-6be3872d` 执行通过，证据完整、integrity 无错误，截图仍待人审。它记录两份 1,307,067 字节原件、同一完整 SHA256、两个播放器实际宽高/时长/播放进度、所有客户端取消与原始传输事件、公开合成样本及同根重启。重启窗口关闭后另有两个媒体 GET `ERR_ABORTED`，原始记录保留，不把“接口无失败”写成“没有客户端取消”。

该运行输入是 Visual a2ccfeb / Core 4f30290 / Kit 3dd9fcb；独立 UI 输入仍为 Visual 31748e2 / CoreUI f29faf8。导出时并发文档/管理目录归整以及后续三个 internal/migration Go 文件变更使 TWP current=false；已核对上传/节点/播放提供方运行路径、UI、cmd、依赖和 UI pin 无变化。本次不涵盖较新的历史迁入实现，不伪称整仓当前快照已验。只读报告在 `.testwithproof/exports/2026-12-05T15-26-10-627Z-6be3872d/index.html`（本机忽略产物，不提交凭据或临时根）。
