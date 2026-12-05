# 原生生成结果交付

`storage.GenerationResults` 实现 `generationrun.ResultDelivery`。仅处理已由
`NativeGenerationJob` 核对的本应用任务，不能发起生成请求或恢复 IssuePermit。

- `Observe` 核对完整 Core 请求，确定 Outcome 必须先保存在公共 dispatch.Value。
  没有 Outcome 的 completed/interrupted 状态仍为未知。后来的不确定读取不覆盖已保存成功事实。
- `Publish` 通过注入的 `GenerationResultFiles` 取得真正的本应用 Asset；Core resource ID
  不会用作本地 asset ID。目前严格支持一个结果原件，额外输出保留完整回执并明确拒绝丢弃。
- 原件库发布与业务库是两个事务。原件发布后，画布 CAS、`task:<id>` 历史、Source
  dispatch pending receipt 和引用 outbox 在业务事务内落地。引用交付确认后，第二个短事务才
  标记任务完成并更新 4/9 nodes 批次计数。失败或未知提交保留原件、回执及输入 pins。
- 引用交付中断后，重启只核对同一原件并交付本地 outbox，不再复制结果或重新调用模型。
  画布节点被删除时不重建；节点已有新任务或更新后的输出时，旧结果不覆盖新的可见版本。
- `AuthorizeResultRecovery` 允许当前合法同账号会话明确授权补交某个已保存成功结果。
  授权绑定 task/CoreTask/plan/outcome/新 actor，不保存 token，不改原 Intake.Actor。
  unknown、确认失败或取消不获得成功结果补交授权。

原 native `retry_assertion` 使用独立版本格式；旧 Source assertion 不被收养。确认结果或
私有授权不会通过通用 JSON API 暴露。取消、晚撤权、SQL IGNORE/未知 COMMIT、引用交付
失败及重启由 `generation_result_*_test.go` 覆盖；输入历史重新绑定的纯规则由
`project/generation_output_test.go` 覆盖。测试使用合成文件，无真实模型调用。

尚未支持真实 composite 合图，入口应在生成准入前拒绝。独立 generation-input pins
不能直接当作 canvas 当前权限：输入在生成期间解除链接且从未进入 canvas pins 时，当前
版本保留完整结果与输入 pins，并返回待核对；不将 carried-unavailable 当作成功发布。
恢复该保留关系需要提供方明确的 pin-set 承接事实端口，不能猜测历史为当前读取授权。
