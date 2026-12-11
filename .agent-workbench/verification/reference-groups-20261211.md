# 素材分类上传与分组队列验收

日期：2026 年 12 月 11 日。用户接受[完整方案](https://chatgpt.com/space/page_0affb7b86cf881919301de85c808d9ab)并明确启动实施。

## 已实现

- 图片、视频、音频使用独立添加入口与队列。入口显示对应图标，可选择本地上传或本项目素材；图片组继续提供设定卡来源。角色、场景、道具仍在图片组，保留标签、文件名和引用编号。
- 三组同排分区，宽度不足时按整组换行。单组素材较多时在组内横向滚动，添加入口保持可见。
- 看板与画布复用公共生成编辑器；音频编辑器同步使用相同分组容器。各节点只显示支持的类型，已保存但不参与的素材继续保留并标识。
- 首尾帧槽位归图片组，仍从图片入口选择要上传或替换的帧。引用任务输出保留为独立连接按钮，继续支持文本上下文与原绑定流程。
- 图片上传沿用“上传并加入项目设定”分类流程。未改上传登记、引用编号重排、草稿、输入版本、CAS、取消或付费任务恢复逻辑。

主要源码：[分组容器](../../web/src/features/visual-workshop/generation/ReferenceMediaGroup.tsx)、[图像与视频参考条](../../web/src/features/visual-workshop/generation/VideoReferenceStrip.tsx)、[分类入口](../../web/src/features/visual-workshop/generation/ReferenceAddMenu.tsx)、[音频参考条](../../web/src/features/visual-workshop/generation/CompactAudioGenerationDrawer.tsx)、[布局](../../web/src/features/visual-workshop/generation/composer-layout.css)。

## 自动验证

- 全量前端 Vitest：43 个文件、273 项通过。保留现有 canvas-editor-visibility 测试的 act 环境提示。
- TestWithProof：`2026-12-11T01-00-58-781Z-d22ce1f6`，16 项通过，4 个验收项完成；verify 返回 complete=true、current=true，failures 无错误。执行器依赖为 mocked。[只读报告](../../.testwithproof/exports/2026-12-11T01-00-58-781Z-d22ce1f6/index.html)。
- 最终 `node scripts/build-web.mjs --local` 通过 TypeScript 和 Vite 构建，并保留品牌与 providers 资源复制流程；现有大 bundle 警告仍在。
- 本轮修改文件 `git diff --check` 通过。
- 最初参考条测试仍要求一个共享入口，产生两项失败；按已接受的三组入口需求更新对应断言，并新增类型路由和缺失素材保留用例后通过。保留首尾帧、格式兼容、文件名及版本相关断言。
- 首次 TestWithProof 运行 `2026-12-11T00-55-29-748Z-2d76abbe` 通过测试，但后续 CSS 修整使 current=false；最终以 parent-run-id 关联重跑，完整保留原运行。本文与维护日志写在最终 verify 后，后续仓库文档指纹变化不代表源码重新测试。

## 页面交互验证

使用本机 Chrome 与实际业务组件、CSS，运行 `.local/reference-groups/serve.mjs` 和 `check.mjs`。测试页提供隔离素材及只读身份查询；非读取业务请求由夹具拒绝，无供应商调用。画布截图使用隔离组件宿主，真实 CanvasNodeInspector 的复用关系由源码确认；原账号页面未另行操作。

- 1440×900：三组同排、各组卡片归属正确；深浅主题截图。
- 430×900：整组换行、入口与队列同组、document.scrollWidth=430；看板与画布浮动编辑器均检查。
- 九张图片：组内滚动至末张可见，视频／音频组仍保留，添加入口未被卷走。
- 图像编辑器只显示图片组，音乐编辑器只显示音频组。音乐切音效保留草稿与已选音频，音频标记不参与且添加入口禁用。
- 从空队列的视频、音频入口选择项目素材后分别进入正确队列。图片本地选择文件后仍先出现分类弹窗；未分类时提交禁用，选场景后可提交，取消未上传。
- 浏览器最终无 pageerror，无业务写入请求。素材关联和内容身份使用 POST 批量只读查询，已按源码确认语义并在夹具中模拟；不能把所有 POST 都当成写入。
- 浏览器初次尝试使用了错误的音频选择器角色；第二次所有交互已过，但错误地把只读 POST 查询算成业务写入。修正验收夹具与请求分类后重跑通过，前两次原始结果与 trace 保留在 `.local/reference-groups/`。

[最终操作与测量数据](../evidence/reference-groups-20261211/browser-results.json) · [浏览器 trace](../evidence/reference-groups-20261211/browser-trace.zip) · [构建日志](../evidence/reference-groups-20261211/build.log)

## 截图

![三组素材入口](../evidence/reference-groups-20261211/reference-strip.png)

[宽屏深色](../evidence/reference-groups-20261211/wide-dark.png) · [宽屏浅色](../evidence/reference-groups-20261211/wide-light.png) · [窄屏换行](../evidence/reference-groups-20261211/narrow-light.png) · [多素材滚动](../evidence/reference-groups-20261211/many-narrow-dark.png) · [空队列](../evidence/reference-groups-20261211/empty-dark.png)

[画布深色](../evidence/reference-groups-20261211/canvas-wide-dark.png) · [画布窄屏](../evidence/reference-groups-20261211/canvas-narrow-light.png) · [图像](../evidence/reference-groups-20261211/image-dark.png) · [音乐](../evidence/reference-groups-20261211/music-dark.png) · [音效保留参考](../evidence/reference-groups-20261211/sfx-retained-dark.png) · [图片上传分类](../evidence/reference-groups-20261211/image-upload-classification.png)

## 交付边界

保留已有工作树改动。仅完成本轮源码、测试、验收目录与本机构建；未提交、推送、发布或正式安装。未实际提交付费生成或在原账号中上传业务素材，相关服务端链路沿用既有实现。
