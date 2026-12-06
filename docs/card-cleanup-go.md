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
