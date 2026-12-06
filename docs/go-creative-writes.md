# 人设卡创建与分镜保存

原生 Go 服务恢复已有公开 SDK 中的两个写接口：

- `POST /v1/visual-workshop/projects/{project}/asset-cards`：`CardData`，返回 201 `CardOut`。
- `PUT /v1/visual-workshop/projects/{project}/storyboard`：`StoryboardUpdate`，返回 `StoryboardOut`。

另外，`PUT /v1/visual-workshop/projects/{project}/asset-cards/{card}` 接受已有
`CardUpdate` 字段，用 `expected_revision` 更换采用图、追加候选图或修改名称、描述。
卡片须已收录到当前项目；本路径保留类型、来源、语音、模型、父子关系和所有旧候选图，
暂不支持自动同步其他文档或变更这些稳定字段。新素材重新核对账号、类型和归属，
卡片 CAS、素材 pin 和 outbox 在同一事务提交；历史画布、输出和提示词引用不自动重写。

`POST /v1/visual-workshop/asset-cards/archive` 沿用 `CardArchiveIn`，按每张卡的
`expected_revisions` 原子更新归档状态。归档只改变可见性，不删除素材、父子关系或历史引用；
调用方须先把需要继续使用的当前项目与分镜关联切换到保留卡。

字段沿用已有客户端和冻结的提供方契约，没有新增客户端字段。卡片创建接受
`X-FPL-Operation-ID` 并回显；调用方应为一个明确操作保存固定编号。结果不明时先查询
卡片或用相同编号核对，不以新编号重复创建。相同编号改变正文会返回 409。

创建卡片只整理已有素材，不生成媒体、不复制原件。当前账号的图片、声音与模型需要
重新核对类型和归属；卡片、操作回执与素材引用 outcome 在同一业务事务记录。原件
引用使用独立 `card` 资源，原画布与生成引用策略不变。卡片不会隐式进入项目画布；
调用方通过原有 CAS 画布接口显式更新 `project_card_ids`，再给分镜填写真实 `card_ids`。

分镜按 `expected_revision` 保存；节点必须属于当前项目且媒体类型匹配，新卡片关联
必须已加入本项目。新剧本来源检查版本、镜头和 UTF-16 选区，新预演关联检查舞台版本、
机位与现有对象。未修改的历史来源可以保留并修复。保存不会运行生成任务。

这两个接口使用应用现有会话、CSRF 和写权限校验。分镜保存加入现有编辑器停止屏障的
草稿回填范围；卡片创建不属于停止期间允许的草稿写入。

验证：提供方 project、storage、httpapi 与 fpl-visual 包测试，覆盖结构校验、素材引用、
重复操作、跨账号隔离、晚撤销、CSRF、节点类型、CAS 与并发写入。
