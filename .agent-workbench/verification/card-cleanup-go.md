# Go 卡片清理队列

队列沿用原 `visual_card_cleanups`、`visual_card_cleanup_files` 与
`visual_canvas_reference_mutations`，不从空列表重新建立事实。

- `GET /v1/visual-workshop/asset-cards/cleanups` 读取当前账号仍有待确认文件或引用的回执。
- `GET /v1/visual-workshop/asset-cards/cleanups/{request_id}` 读取原删除决定、改动卡片、解除引用摘要、文件状态和待同步数量。
- `POST /v1/visual-workshop/asset-cards/cleanups/{request_id}/retry` 只重试同一账号的既有回执，需要当前写权限与 CSRF。

读取不触发清理。原引用回执缺失、未送达或结果未知时，保持待同步，不进行文件删除。
显式重试先通过引用协调器核对原回执，再调用 Core 提供的
`assets.Store.RemoveVisualCardFile`。文件归其他工坊、修订变化或仍被当前／历史／准备
引用使用时保留原件并记为 skipped；未确认的跨库结果保留 pending，不能伪造完成。

文件删除事务只操作提供方的原件元数据与既有删除账本，物理清理由原可恢复流程执行；
迁入原件仍保留不可变 custody 字节。业务确认以原文件修订、状态和原回执内容做 CAS。
一份进程内队列实例串行处理重试；正常停止等待在途请求，不丢弃持久 pending 保留状态。
重启后只能根据同一回执继续核对，不重新删除卡片、不重提生成或外部执行。

旧记录中 skipped 且 revision=-1 表示当时未完成文件预览，继续保留；负版本不能成为
pending/deleted 的删除依据。无效 JSON 或未知回执结构明确拒绝读取，界面显示重新读取
入口，不把故障显示成“没有待处理项”。原账号历史保全与真实非空队列验收另外留证。

## 实际验收（2026-12-06）

实现固定为 Core `532ce37565ed` 与视觉 `33657d0fb22d`。独立源码快照构建后，
Core assets、视觉 storage/httpapi/cmd 的完整竞态测试通过；卡片管理页面 12 项测试、
TypeScript 检查与本机品牌生产构建通过。

- `2026-12-06T12-01-01-162Z-dc1facf4`：隔离 Go 正常本地进入，使用非空旧格式清理账本，
  在真实页面显式重试；仅删除无引用且修订匹配的文件，被引用原件、旧 skipped=-1
  文件继续保留。缺失引用回执的操作仍 pending，文件不删除；同根正常停止和重启后，
  账号、决定、保留文件摘要一致，越权回执不可读，零模型调用。
- `2026-12-06T12-10-16-196Z-671dca8d`：两项合跑通过。原账号公开队列与本应用只读旧账本一致，
  5 条历史操作、7 条文件记录，全部 5 条历史详情可读，当前 pending 为 0。
  查看真实设定库并等待原图片解码，
  前后完整账本摘要一致，零业务写入、零模型调用、零页面异常；没有重试真实旧清理。

- `2026-12-06T12-23-25-111Z-4d5055b3`：最终两项合跑通过，收紧为卡片主图的 ready 图片选择器，前三张真实素材均完成 Chrome 解码，排除加载吉祥物；原5条回执／7文件详情与账本摘要仍一致。此轮补正保留此前父链，截图已由 Agent 查看，人审仍待处理。

首轮夹具选错引用范围、浏览器筛选未匹配、重启后重复本地登录触发 CSRF，以及
源码自动保存期间的 409 均保留在父运行链；窗口关闭后的在途请求也曾使
正常停止被拒绝，复测等待窗口网络收敛后正常停止通过。未绕过权限、保存屏障或清理其他窗口租约。
后续补拍等待了卡片与图片就绪，没有把加载占位图作为完成截图。

报告位于本机 `.testwithproof/exports/<run-id>/index.html`，截图、trace 和摘要独立保留。
Agent 已查看截图；TestWithProof 人工审阅仍为 pending，提交后版本指纹可能显示
current=false，不用文字结论替代审阅。

## 复测入口

`twp --project <本仓库绝对路径> --json run --feature card-cleanup` 使用真实 Go 与 Chrome。
需要已有本机嵌入模式运行配置 `.runtime/local-source.json`；原账号只读复测还需要
迁入前留存的 `.local/image-read-debug/account-before-embedded.json` 账号摘要基线。
缺少这些材料应记录为环境缺口，不初始化替代账号作为原账号证据。

候选清单 `.runtime/cleanup-verification/current.json` 声明 `path`、`webRoot`、
`coreRevision`、`visualRevision`、`webTreeSHA256`；`path/bin/fpl-visual` 为固定源码构建，
`path/bin/card-cleanup-fixture` 由同组合的 `tests/fixtures/card-cleanup` 构建。
夹具只允许向本仓库 `.local/card-cleanup-browser/` 下已正常停止、持有生命周期锁且
清理账本为空的隔离根写入；`--audit-only` 只读提供方自己的旧清理表。
测试只启停独立的 18591 端口实例，不控制真实根或共享 Core。

上述历史轮次覆盖旧清理队列的读取、状态和显式重试。新建删除请求与影响预览由后续
[Go 卡片删除流程](card-deletion-go.md)接入，并单独记录完整删除验收；不能仅用这些旧队列
轮次声称新请求或其他全部卡片管理操作已通过。
