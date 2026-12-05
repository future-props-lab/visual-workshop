# 原生画布素材上传

`POST /v1/visual-workshop/projects/{id}/node-uploads` 保留旧 multipart 合同：
`file`、`expected_revision`、`x/y`、可选 `category_id/group`。本次先接普通
图片/视频/音频；带 `previs` 的发布仍需独立协议，在任何原件写入前返回明确 503。
普通文件限制 200 MiB，SVG 仍依原规则在 2 MiB 内规范化；历史 custody 导入不使用
这条普通上传路径，也不会因此改写已保全 SVG。

客户端为一个明确上传动作保持 `X-FPL-Operation-ID`。无该头的旧客户端仍可上传，
服务回显新操作号；丢失整个响应时不能凭空恢复服务生成的号。新页面按账号、服务、
项目、File 对象与完整位置/版本参数隔离操作，未知后只查询原回执，不自动再次 POST。
前端仅在内存保留尝试，不宣称跨刷新恢复未收到的操作号。

提供方先按完整原始/规范化字节 SHA 和位置冻结业务回执，再复用项目文件上传账本。
只有已知新准入可准备原件；原有 pending 只能查询原件回执。已确认原件可在显式重试时
继续本地画布发布，不再次写入物理文件。未知 writing/staged 或没有原件回执时保留证据。
画布节点、输出历史、引用变更 outcome 与完成回执在同一业务事务提交；Assets 是独立
事务，业务回滚保留已确认原件，不能宣称跨库原子提交。回执失败或 CAS 冲突不会产生
已完成节点的假回执。

`GET /v1/visual-workshop/projects/{id}/node-uploads/{request}` 返回本账号项目的
`pending` 或 `completed`，后者带已提交画布。完成读取重新投递原引用 outbox 并检查当前
授权，不重传原件、不启动模型。项目已删除、账号撤销或输入绑定冲突不返回业务结果。

参考素材页的 `POST /v1/visual-workshop/asset-card-links` 只查本账号卡片的
`adopted_asset_id`，以及本账号画布的 `design_card_id/design_references`；缺卡/他人卡、
相似名称或提示词不构成关联。`/v1/files/content-identities` 由公共 Assets 的完整字节
身份端口另行提供，Visual 显式声明项目范围。

验证包括 >1 MiB 实际图片原件、画布/输出/引用持久化、八并发单原件/单输出、同操作
重读、未知准入不 restage、SQL IGNORE 回滚后原件保留及显式本地恢复、位置/分类/组/CAS
拒绝、HTTP CSRF 与晚撤销，以及实际非空卡片关联/异账号隔离。页面使用精确 Core UI pin
隔离完成类型检查和生产构建；这不代替真实页面视频播放或用户历史迁入验收。

本实现不调用模型，不创建用户试用账号，不解除历史账号迁入屏障。真实制作批次的 46
段视频和人物对应仍待全量历史核对后经公开接口导入；当前没有据此声称正式项目已创建。
