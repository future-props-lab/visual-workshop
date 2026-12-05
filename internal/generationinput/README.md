# Visual generation input

本叶包只负责本应用三类生成 DTO 与画布输入纯解析，没有数据库、Core、模型或队列 I/O；不产生执行权，不宣告 audio 驱动或任意模型已可用。

```go
request, err := generationinput.Normalize(originalRequestJSON)
resolved, err := generationinput.Resolve(request, facts, rules)
```

- `Request.Arguments` 是 Source `model_dump(mode="json")` 对应的完整规范值，包含 DTO 默认值和声明 null。`ExplicitFields` 与 `WorkflowFields` 单独保留 `model_fields_set`，区分省略、显式 null 与默认；不能用完整 Arguments 的所有键当原请求的显式字段。Core 模型请求原始指纹仍由调用者及其公开契约维护，本包不计算/替换付费请求指纹。
- `Resolved.Request` 对应 Source `resolve_references` 返回的重新验证 DTO；`SubmittedFields` 保留初始提交字段。画布重新验证时顶层全字段显式存在，而 workflow 参数先按初始 `WorkflowFields` 排除未指定值，随后保留本次 subject 注入字段。这与 Source `workflow_parameters.model_dump(exclude_unset=True)` 相同。无 canvas 时不做图/设定核对，保留原字段集。
- `Facts.Canvas`、`Outputs` 和 Design 都须来自同一个当前账号/项目事务快照。节点与边采用公开 `entityedit.Item`；调用者先按本应用画布/草稿 DTO 校验（包含 reference_order/subject 的结构规则），不能直接把任意客户端草稿当事实。输出版本事实核 project/node；Canvas 也核 project。存在目标节点时必须显式 `Design.Checked && Design.Allowed` 且 project/node 一致；零值、未核实事实不会放行。实际账号、项目归属与设定成员/archived 核验由调用者负责。
- `ReferenceRules` 是已核验模型声明的三个纯开关；`DefaultRules()` 仅返回 Source 默认 `FrameConstraints=true`，调用者不能用它替代实际模型能力。这里只按这些事实解析，绝不查询或猜测模型配置。
- `Titles` 与 `Inputs` 保留原边顺序、固定/最终绑定、选中的 output_id/version、asset/text，兼容没有输出历史的旧 asset_id；去重只作用于最终引用列表，不能丢弃原边快照。Arguments、字段集及返回输入中的指针均与调用者缓冲区分离。

DTO schema 与 839 组全字段/typed/缺省-null/边界向量，来自已迁入 Source 三个真实类和 WorkflowVideoParameters；61 组图向量调用实际 Source `resolve_references` 协程，只用显式输入事实代替 SQL get 和已核验设定事实。纯算法原文与 Source SHA 一同记录；没有使用 Go 实现生成期望值。

维护：用 Source 锁定 Python 3.13.15、Pydantic 2.14.4、pydantic-core 2.50.5 执行 `scripts/export-go-generation-inputs.py --check`；无 `--check` 可重新生成 schema/向量，须审阅 Source SHA 与结果变化。Go 运行时只读取嵌入 schema。Kit `sourcevalue`（首次稳定 `3dd9fcb`）复用明确类型字段的标量转换，结构/default/range 与纯业务 validators 仍由本包持有；任意动态 JSON 不递归转换。

验证：`go test -race ./internal/generationinput`。本批只声明纯输入合同通过；不包含生成任务准入/存储/派发、账户授权、模型执行或付费链验收。
