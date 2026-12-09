# Go 原清理队列与原账号回执保全

<!-- awb-history-import:{"source":".testwithproof/catalog.yaml","featureId":"card-cleanup","sourceHash":"6460f4831f42be090780413297092ba384af6d0d284dbca7fcd67d3d9ba5bf57"} -->

原始验收标准和历史报告索引。未重新执行测试，也未补造完成或人工审核状态。

## 验收标准

- 非空原格式队列实际查看、显式重试及正常重启：隔离Go正常入口本地进入；真实原清理表非空，实际UI读取原回执并显式重试，仅删除无引用且版本匹配的文件；保留被引用原件和旧skipped=-1记录；缺失引用回执继续pending且不删文件；同根正常重启后原账号、原决定和保留字节不变；越权回执404，零模型调用。
- 原账号真实清理账本与公开队列逐项一致：沿原账号正常本地进入；公开清理队列与提供方只读历史账本一致，已有pending详情可读，原页面不再404；查看后原清理记录摘要逐字节等价，零业务写入与零模型调用，不执行真实旧清理重试。

## 原有运行记录

| 原运行 ID | 执行状态（原报告） | 人工审核（原报告） | 记录 |
| --- | --- | --- | --- |
| 2026-12-06T12-01-01-162Z-dc1facf4 | passed | pending | [查看原报告索引](../../verification/imported/2026-12-06T12-01-01-162Z-dc1facf4.md) |
| 2026-12-06T12-01-55-371Z-98bb4804 | passed | pending | [查看原报告索引](../../verification/imported/2026-12-06T12-01-55-371Z-98bb4804.md) |
| 2026-12-06T12-03-20-854Z-ee5c13fe | passed | pending | [查看原报告索引](../../verification/imported/2026-12-06T12-03-20-854Z-ee5c13fe.md) |
| 2026-12-06T12-04-17-976Z-37a6a931 | passed | pending | [查看原报告索引](../../verification/imported/2026-12-06T12-04-17-976Z-37a6a931.md) |
| 2026-12-06T12-08-43-383Z-340ff5fa | passed | pending | [查看原报告索引](../../verification/imported/2026-12-06T12-08-43-383Z-340ff5fa.md) |
| 2026-12-06T12-10-16-196Z-671dca8d | passed | pending | [查看原报告索引](../../verification/imported/2026-12-06T12-10-16-196Z-671dca8d.md) |
| 2026-12-06T12-23-25-111Z-4d5055b3 | passed | pending | [查看原报告索引](../../verification/imported/2026-12-06T12-23-25-111Z-4d5055b3.md) |
