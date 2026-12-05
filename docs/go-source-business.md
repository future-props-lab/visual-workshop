# 冻结业务库的离线准备

提供方维护入口：

```sh
fpl-migrate-visual plan --request /absolute/private/approved.json
fpl-migrate-visual stage --request /absolute/private/approved.json
fpl-migrate-visual verify --request /absolute/private/approved.json
```

请求必须是私有普通文件，显式包含 `snapshot_root`、`manifest/database` 各自的
`path/bytes/sha256`、`source_revision`、`bundle_id`、`target_instance_id` 和
`stage_root`。证据取自批准冻结记录；不能用运行时扫描到的任意文件自封来源。
数据库路径固定为 Visual 自有来源路径；完整 manifest 必须包含同一 DB 的真实条目。

`stage` 只在既有私有父目录下 EXCL 创建新叶：原 `source.db` 逐字保全，独立的
`visual/service.db` 核对25条历史前缀、原表结构/完整性/owner后，显式追加本应用迁移。
全部原ID/表/历史保留。新版回执加入已知 Visual DB 当前及历史引用选择器的完整摘要，
未知表只归档、不猜成可执行事实。读回回执须再次核对真实字节、目标 registry 与引用
证明；已有目标、半完成写入或未知发布不能重新拷贝/覆盖或补造完成回执。

输出只含匿名规模、摘要与未开放状态，不打印账号、标题、原文、凭据或私有来源路径。
失败保留已有 staging/intent 证据，报 `unconfirmed`，不能据此改标记、自动重试或开账号。

完成状态固定为 `preserved_only`，**不是可运行应用根**。还必须核对 Identity 原账号、
Assets 已保管原件及当前/历史引用、Models 冻结计划、Rendering 和副本 ZIP 等侧文件，
由总迁入协调器汇总同 bundle 回执后再单独发布。CLI没有登录、启动、生成、任务恢复、
账号激活或正式目录切换动作。

已删项目的 `visual_generation_decisions` 是旧系统有意保留的非 FK 历史：Source
项目删除不会删除决议本身。迁入按原 owner/state/plan/assertion 逐字保留，并在引用证明
中记录 `archived_decision_history`；不要求重新创建原项目，也不赋予 Go job/native
ownership。仅这个已知历史表允许父项目缺失；父项目现存时仍必须 owner 相同，其他
实际外键与账号检查保持。真实首轮候选因此被错误拒绝，原件和失败候选均已保留。
