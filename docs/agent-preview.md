# Agent 图片与视频结果

所有接口先使用插件或浏览器身份核验项目、节点及输出归属，再通过提供方公开素材接口读取，不访问私有存储。

- `GET /v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}/media` 返回媒体描述、原文件名、MIME、大小及预览、内容、工坊打开路径；缺失元数据为 null。
- 同一输出的 `/preview` 返回最长边 1024 的 JPEG。图片按原有 32 MiB／4000 万像素限制处理，视频通过公开 rendering 缩略图接口取得封面。
- `/content` 流式代理原始内容，支持 Range、206、416；读取结束或取消后释放上游响应与客户端。

身份无效返回 401、输出不存在或不属于账号返回 404，不支持的输出返回 422，图片超限返回 413。响应 private/no-store，不提供匿名或长期凭据 URL。

`src/output-media.mjs` 和声明文件是公开 SDK（包导出 `./output-media`），接收调用方认证传输，提供 describe、preview、content；content 的传输返回 Fetch Response 并保留 Range 与取消信号。连接器同步脚本复制公开 SDK 和媒体契约，运行时不依赖源码目录。

运行 `scripts/generate-agent-preview-contract.py` 从实际路由生成 OpenAPI。`tests/test_agent_preview.py` 验证图片、视频封面、原始内容和 Range、跨账号隔离及无效凭据。DSH 内联卡片由连接器拥有，视频播放不等于模型已分析画面。

节点引用预览：`GET /v1/visual-workshop/projects/{project_id}/nodes/{node_id}/preview` 先验证当前账号的项目和节点，再按画布规则读取当前素材或生成参考素材，返回受限 JPEG；文本或无素材返回 204。支持已配对插件凭据，不开放任意素材路径。此预览反映已保存状态，未保存的本地编辑仍以应用为准。
