# 桌面唤醒与对象选取接口

视觉工坊提供短期交互请求，DSH 连接器只持有请求 ID。应用仍拥有项目、编辑草稿与对象选择器；此接口不修改项目，也不自动调用模型。

所有 `/v1/visual-workshop/interaction` 请求沿用视觉工坊会话或已配对的插件凭据。应用会话写请求仍校验 CSRF。请求与结果按账号隔离，120 秒超时，结束后最多保留 60 秒；服务重载会清除尚未完成的请求，调用方需重新选取。

| 接口 | 用途 |
| --- | --- |
| `POST /v1/visual-workshop/interaction` | `{kind:"wake"或"pick",project_id?:string}`，返回 `{id,status}`。桌面心跳不存在时返回 409，不跳转浏览器。 |
| `GET /v1/visual-workshop/interaction/requests/{id}` | 状态：queued / ready / completed / cancelled / expired / failed。completed 的选取结果包含 reference。 |
| `POST /v1/visual-workshop/interaction/requests/{id}/cancel` | 取消当前账号的请求；已完成结果不被改写。 |
| `POST /v1/visual-workshop/interaction/window` | 应用窗口轮询 `{window}`，领取自己账号的选取请求；用 `{window,request,reference}` 或 `{window,request,cancelled:true}` 完成。只接受桌面客户端标记，账号认证仍是授权依据。 |

`reference` 包含 `name`、`value`、`application` 与 `target`；target 包含 `project_resource:visual`、`project_id`、`element_kind`、`element_id`、可选 `parent_id` 和 `unsaved`。文本限长，结果限定最初领取的窗口及显式指定的项目。消费者应将引用当作用户提供的对象数据，使用公开读取接口核对最新版本后再修改。

开发桌面外壳通过 `/__desktop/interaction` GET/POST 接收唤醒请求和回执；两者均必须使用该进程启动密钥 `x-fpl-control`。工坊浏览器会话或 DSH 插件凭据不能代替启动密钥。外壳只允许本应用项目路径，并遵守原有 beforeunload 草稿保护。

当前适配：工作区热开发桌面；唤醒已经运行的桌面窗口、恢复最小化、定位项目、点击画布/看板/素材列表内已登记对象、Esc 或 DSH 取消、将引用加入 DSH 原生输入框。没有加入冷启动安装包、其他工坊、任意 DOM 控件远程执行，也不自动发送对话。
