# 剪辑分段进入视觉：Go 接线合同

本文件先固定发送端可依赖的接线形状；实现与验收结果在文末追加。未完成项不能当作已验收。
剪辑只调用视觉自己的业务端口（本机默认 9361），不连接共享 Core，不读取视觉目录。

## 独立账号连接

视觉启动时由业务入口以 `runtime.Jobs` 装配公共
`apphost.NewApplicationConnections`，注册本应用的分段 scope 校验和下面的显式路由。
旧根正常打开不会创建连接或重放任务；没有目标账号批准的连接时拒绝调用。

在视觉原账号的浏览器会话内，经 CSRF 调用 `POST /v1/app/connections`：

```json
{
  "name":"剪辑到选定视觉项目",
  "source_application":"dsh-video-editor",
  "source_origin":"http://127.0.0.1:9362",
  "source_account_id":"剪辑自身账号ID",
  "scope":{"purpose":"video.segment-handoff","project_ids":["允许写入的视觉项目ID"],"allow_new":false}
}
```

`project_ids` 为明确允许的现有项目，最多 100 个；`allow_new=true` 允许显式创建新项目。
至少允许一种目标，拒绝通配符、其他 source_application 和未知字段。
返回 `id / credential / endpoint / application_id / expires` 及上述批准内容；`endpoint`
是视觉自身 origin，路径由下面的合同提供。剪辑在自己的私有配置保存这个**范围连接令牌**，
不是账号密码、Core 应用配对文件或视觉账号会话。视觉只保存令牌摘要，账号会话留在
视觉私有根，调用时重新核对原会话、原账号及连接撤销状态，不将两个账号合并。

所有接收端服务请求包含：

```text
Authorization: Bearer <credential>
X-FPL-Source-Account: <批准的剪辑账号ID>
```

不得携带 Cookie、Origin、Sec-Fetch-Site；不跟随重定向、不自动重发写请求。
视觉用户可用自己的浏览器会话及 CSRF 调用
`DELETE /v1/app/connections/{id}` 撤销。失效的原连接不被新的登录或新连接静默替换。
正式账号的连接需用户明确批准；隔离验收只为隔离账号创建连接。

## 目标读取

- `GET /_internal/v1/video-segment-targets` 返回 `{"items":[{"project_id":"...","title":"...","revision":0}]}`，只列连接允许、当前账号拥有的现有目标。
- `GET /_internal/v1/video-segment-targets/{project_id}` 返回 `{"project_id":"...","revision":0}`，用于冻结精确 CAS 修订。
- 授权范围以外、其他账号、缺失目标均不能读取。剪辑自有的远端目标列表 API 可以包装这些读取。

## 整组原件暂存

公共模型：`protocol.SegmentHandoff`、`SegmentTarget`、`SegmentManifest`。
Scope 摘要必须逐字节匹配原 `SegmentHandoff.model_dump_json()`，包括原字段顺序及 target
里的显式 null；manifest 摘要匹配 `SegmentBatchManifest.model_dump_json(exclude_none=True)`。
不要用排序 JSON 替代。文件描述顺序为 filename、mime_type、byte_size、content_sha256。

逐个文件请求（序号从 0 开始，十进制，无前导零）：

```text
POST /_internal/v1/visual-segment-handoffs/{task_id}/{scope_digest}/files/{ordinal}
Content-Type: video/mp4
Content-Length: <该文件精确字节数>
X-FPL-Segment-Scope: <base64url、无padding的 SegmentHandoff JSON>
X-FPL-Segment-Manifest: <base64url、无padding的 SegmentManifest JSON>
```

body 是该 MP4 的完整原字节，不是 multipart、ZIP、JSON 或共享路径。两个 JSON 头各自
解码后不超过 256 KiB。接收端核对 scope、manifest 摘要、目标、序号、文件名、MIME、
长度和完整 SHA256；不会通过重新编码伪造相同原件。1–100 个 MP4，单件最多 2 GiB，
总计最多 8 GiB。首次接收会记录目标保留屏障；文件在整组发布前不可从素材接口读到。

返回 `assets.VisualSegmentBatch`：

```json
{"state":"sealed","labels":["片段名称"],"items":[{"asset":{"id":"视觉本地新ID"},"sha256":"原件SHA256"}]}
```

`asset` 实际为公共 `assets.File` 完整字段。中间响应可能是 staging，items 只含已暂存文件；
只有 sealed 时，items 按清单顺序完整对应 labels/files。接收端复制得到自己的原件 ID；
剪辑源原件 ID 与视觉复制 ID 应分别留存，不覆盖原件来源。

## 画布决定与只读状态

```text
POST /_internal/v1/video-segment-handoffs/{task_id}/{scope_digest}/{operation}
Content-Type: application/json
```

body 为相同 `SegmentHandoff`。原写操作仅 `prepare / commit / abort`；另增加 `status`
只读查询。新协议 published 回执必须携带与 node_ids 同序的 asset_ids；暂存状态查询还返回 files_state（missing/staging/sealed/published/unconfirmed），完整 sealed 时返回全部已确认复制 ID。查询不因文件已 sealed 而自动改为 prepared 或写画布。`prepare` 要求整组 sealed 并核对既有画布 CAS，或确认为未占用的新项目 ID；
不提前创建假项目。`commit` 先持久记录决定，发布整组原件及引用，再在同一视觉事务
追加视频节点、注册导入输出、提升画布修订并保存 published 回执。

结果为 `{"state":"prepared"}` 或
`{"state":"published","project_id":"...","node_ids":["segment-任务前8位-1"],"asset_ids":["视觉复制ID"]}`。
`status` 还可能返回 staging、commit、aborting、aborted；它只读取原决定，不修复、
重放或追加画布。缺失回执为 404；scope、连接、目标或修订变化拒绝，原记录保持。

提交响应断连或未知时，发送端只查询同一 task/scope 的 status，不自动再次发 commit，
不换新任务 ID，不把 commit 状态当 published。明确的重复 commit 必须仍为同一范围，
读取既有 published 回执而不会再次追加节点。commit/published 后不能 abort。

## 已验证组合与边界（2026-12-06）

接收器实现为 Visual `45e2f6d`，补充保护与契约测试为 `8f7ae9f`；本应用的 Core 锁
固定到 `b6e2368`（包含 `7aa16a6` 原账号重复升级兼容修复、 `2999bf0` 公共连接、协议和整组原件能力，以及真实静态入口
转发修复）。此前联动执行基线为 `36fe809`；最终组合包含其全部变更。这些接口由视觉自己的 Go 业务进程提供，默认监听端口为 9361；隔离验收
使用临时本地端口。启动不批准连接，不复制或共享双方账号会话，不依赖独立 Core 进程。

已通过的 Go 检查：

- Core `go test -race ./apphost ./apphost/assets ./protocol`；补充带 webRoot 的真实 HTTP
  测试，确认私有 v1 路由进入账号鉴权，未知私有前缀返回 404 而非 SPA HTML。
- Visual `go test -race ./internal/storage ./internal/project ./internal/httpapi ./cmd/fpl-visual`。
- 新增边界定向 `go test -race ./internal/storage ./internal/httpapi -run 'TestSegmentHandoff|TestSegmentHTTP'`。
  覆盖既有／新建画布、完整暂存组、CAS 冲突、重复决定、撤销、账号隔离、保存屏障、
  已提交原件但未知画布结果、事务写入被忽略、损坏 published 回执和原有未知记录保全。
  只读 status 不修复或重放写请求。

剪辑提供方维护的真实浏览器联动运行是
`2026-12-06T14-28-06-274Z-f0006de9`，使用 Core `36fe809` 与 Visual `45e2f6d`。
本轮已核对其 TestWithProof 导出报告与检查附件：执行 passed、证据 complete、完整性
无错误；截图人审仍 pending，不能称为已批准。两端均为隔离根，账号不同；已验证：

- 源 UI 导入接收方明确批准的连接，既有视觉画布收到两个视频节点、修订提升一次，
  每份源／目标原件完整 SHA256 相同，并经实际 FFmpeg 解码。
- 新建目标真实丢失 commit 响应后，只查 status 完成核对；该交接网络计数为
  files 2、prepare 1、commit 1、status 2，没有重复编码、上传或追加画布。
- 撤销连接后目标读取和新任务准入返回 403；Source 正常同根重启，两端最终公开 stop
  成功。0 模型调用，0 外部请求，0 页面异常。

完整报告由剪辑提供方维护在
`.testwithproof/exports/2026-12-06T14-28-06-274Z-f0006de9/index.html`（相对于剪辑仓库，
忽略目录，不提交凭据与个人资源）。此前静态入口误回 HTML、关闭按钮选择器冲突的失败
父链保留，不用后续通过覆盖。发送端接线见
[剪辑连接说明](../../video-editor/docs/visual-segment-connection.md)。

本次没有为真实原账号创建连接或提交画布交接，也没有确认、删除或重放原有未知任务。
未知 legacy 记录不能被新连接接管；未知提交保留原任务和决定，待原授权下显式核对。
普通启动、status 及连接恢复均不能把未知状态当作成功。
