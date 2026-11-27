# DSH Agent 输出图片预览

新增公开接口 `GET /v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}/preview`，使用现有工坊插件凭据或浏览器账号。Gateway 先通过公开节点输出读取接口核验所有者及输出归属，再通过认证的素材内容接口读取图片；不读取其他组件私有数据库或文件路径。

返回保留纵横比、最大边长 1024 的 JPEG，去除元数据；源文件最多 32 MiB、最多 4000 万像素，解码失败或非图片输出返回 422，超限返回 413。继承 Gateway 的 no-store 策略，不提供匿名或带长期 token 的图片地址。

公开 OpenAPI 由 `scripts/generate-agent-preview-contract.py` 从真实路由生成到 `contracts/agent-preview-openapi.json`。接口由独立连接器 dsh-fpl-visual-workshop 0.1 使用，旧连接器仍兼容。插件只连接时不得停止用户启动的服务。

验证：`tests/test_agent_preview.py` 覆盖上传后的真实输出读取、插件认证、缩略尺寸、跨账号隔离、缺失输出及无效凭据；`tests/test_editor.py` 覆盖编辑冲突。
