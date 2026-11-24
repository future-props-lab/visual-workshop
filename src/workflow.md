# 视觉创作工坊操作

使用前在 FPL 安装与连接中确认 Core 和工坊就绪且已授权。所有业务操作交给独立工坊服务；文件通过 Core 资源 ID 交接。

先读取项目或文档，使用响应中的当前 revision / expectedRevision。修改时提供新的 request_id / requestId；只在同一操作的网络重试中复用它。发生 revision_conflict 时先重新读取，不覆盖新版本。

长任务记录返回的 task_id / export_id，查询同一任务直到完成。取消后核对状态；超时、断连或未知结果时先查询，不自动重提生成、转写或导出。执行媒体渲染前安装 FFmpeg 和 ffprobe；查询和取消已有任务不受此限制。

上传文件先取得 Core 资源 ID，再通过 files 传给上传工具。工具返回的 resource 是导出的 Core 资源，不把磁盘路径当作资源 ID。只操作当前授权账号的数据，不接管旧账号的项目。

常用工具（参数以宿主工具 schema 为准）：

- `fpl_visual_list_projects`：列出视觉项目。
- `fpl_visual_create_project`：创建视觉项目。
- `fpl_visual_get_project`：读取视觉项目。
- `fpl_visual_get_canvas`：读取画布。
- `fpl_visual_edit_canvas`：提交画布编辑。
- `fpl_visual_generate`：提交视觉生成任务。
- `fpl_visual_task_status`：查询视觉生成任务。
- `fpl_visual_cancel_task`：取消视觉生成任务。
