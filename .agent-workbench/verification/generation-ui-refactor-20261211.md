# 生成界面统一重构验收 · 2026-12-11

## 实施结果

- 图像、视频、音乐、音效共用紧凑编辑布局。图像／视频／音频引用在顶部使用相同大小的方格，实际素材名在格下显示，长名省略并可悬停查看；保留角色、场景、首尾帧与不兼容标识。
- 统一加号合并上传、项目素材、设定卡与任务输出入口；视频模式移动到底部模型旁。提示词撑满剩余高度。音乐／音效、格式、时长和详细参数归底部选项。
- 音频输出使用可播放、定位、静音、下载的紧凑播放器；波形从实际音频采样提取。视频背景选择收为弹出控件。输出版本按媒体类型呈现，上传版本删除保留原确认流程。
- 画布保持原节点和节点下方浮动面板，只统一面板内部。文本沿用现有内容编辑与版本保存。
- 保留原输入版本、草稿、CAS、取消和未知付费请求恢复链路；未修改接口或服务端。保留仓库既有改动，未提交、发布或正式安装。

## 自动验证

- `node node_modules/vitest/vitest.mjs run`：42 个文件、270 项测试通过（当前工作树全量，4.68 秒）。
- `node scripts/build-web.mjs --local`：TypeScript 检查与 Vite 本机构建通过；现有大体积 bundle 警告仍在。
- `git diff --check`：本轮源文件、测试和验收目录无空白问题。
- TestWithProof 运行 `2026-12-10T18-20-35-763Z-379cb68a`：13 项参考素材与音频交互测试通过，`verify` 返回 complete=true、current=true；依赖为 mocked。首次运行的目录映射使用了错误相对路径，verify 未匹配测试；修正为 web/tests 后以 parent-run-id 关联重跑，保留旧报告。
- [专项验收报告](../../.testwithproof/exports/2026-12-10T18-20-35-763Z-379cb68a/index.html)。本记录写入发生在该运行之后，因此当前仓库文档指纹会变化；报告对应代码验证时的工作树。

## 页面核对

使用 `.local/generation-ui-refactor/` 的隔离夹具加载实际业务组件与 CSS；GET 返回测试素材，业务写入和生成请求被 409 阻止。音频为实际 WAV，视频为实际 MP4，参考图为验收图形，不使用用户业务素材。

- 1440×900 深浅主题：视频、图像、音乐、音效、文本、画布浮动面板截图。
- 430×900：单列、无页面横向溢出、提示词与底部控件可达；验收后已恢复浏览器默认尺寸。
- 选择 WAV 会保存；修改提示词后切换主题及看板／画布仍保留草稿。
- 视频切文生模式保留三项引用并标记不参与；切回参考模式恢复。输入版本对比只读、生成禁用，退出后保留原提示词；对比时底部模式与模型也设为 inert。
- 音频真实播放时间推进；输入版本、输出版本与共享添加菜单可打开。
- 任务输出菜单只检查保留条件分支，夹具未覆盖实际跨节点任务输出；付费模型、正式账号写入和全部恢复故障场景未在浏览器端重跑。现有自动测试覆盖相关请求链路。

## Logo 修复

验证时直接调用 Vite 构建清空了 `.runtime/web`，但没有执行项目脚本的模型 Logo 复制步骤，导致 H3 所用 World Line 图片加载失败。随后用 `node scripts/build-web.mjs --local` 恢复本机品牌包及两处 providers 目录。

本机服务 `http://127.0.0.1:19760/core-assets/providers/worldline-logo.png` 实际 GET 返回 200、image/png、73082 字节。无需修改模型配置或替换 Logo。已打开的菜单需关闭重开以重新请求图片。

## 截图

![音乐深色](../evidence/generation-ui-refactor-20261211/music-final.jpg)

[音乐浅色](../evidence/generation-ui-refactor-20261211/music-light.jpg) · [窄屏](../evidence/generation-ui-refactor-20261211/music-narrow.jpg) · [视频](../evidence/generation-ui-refactor-20261211/video-dark.jpg) · [图像](../evidence/generation-ui-refactor-20261211/image-dark.jpg) · [音效](../evidence/generation-ui-refactor-20261211/sfx-dark.jpg) · [文本](../evidence/generation-ui-refactor-20261211/text-light.jpg) · [画布深色](../evidence/generation-ui-refactor-20261211/canvas-dark.jpg) · [画布浅色](../evidence/generation-ui-refactor-20261211/canvas-light.jpg) · [输入对比](../evidence/generation-ui-refactor-20261211/input-diff.jpg)
