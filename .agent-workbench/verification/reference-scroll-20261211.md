# 素材栏单行滚动与竖线分隔修订

2026 年 12 月 11 日，用户修正先前换行方案：整条素材栏始终单行左右滚动，分组仅用一条竖线；随后要求竖线稍长，最终为 1×52 像素。

## 实施

- 外层 reference-strip-media 统一横向滚动，图片、视频、音频组与组内队列均不收缩、不换行，取消组内独立滚动。
- 移除分组边框，使用居中的 1×52 像素伪元素竖线；类型上传入口和素材引用流程保持原实现。
- 看板与画布共用该样式。[规划简报](https://chatgpt.com/space/page_0affb7b86cf881919301de85c808d9ab)已同步用户修订，原换行验收保留为历史。

## 实际验证

- Chrome 隔离实际组件核对 1440×900 和 430×900、明暗主题、看板与画布：所有分组同排，窄面板只在素材栏内横向滚动，末尾音频入口可达，页面无横向溢出。
- 九张图片与视频、音频使用同一滚动区域；组内队列没有独立横向滚动。计算样式确认每组四边均为 0px，仅相邻组的伪元素为 1×52 像素。
- 复查分类上传、项目素材选择、音乐切音效时保留草稿及参考。浏览器无 pageerror 或业务写入，素材身份批量只读 POST 使用隔离夹具。
- TestWithProof `2026-12-11T01-35-48-090Z-472f07b3`：16 项通过，verify complete=true、current=true。[测试报告](../../.testwithproof/exports/2026-12-11T01-35-48-090Z-472f07b3/index.html)。本文和维护记录晚于该 verify，后续文档指纹变化不代表重复测试。
- 最终本机构建 `node scripts/build-web.mjs --local` 通过 TypeScript 与 Vite，品牌与模型图标资源复制保留。现有 bundle 体积警告未变。
- 未提交、推送、发布或正式安装，未调用供应商生成或原账号上传。

![单行队列与竖线](../evidence/reference-scroll-20261211/reference-strip.png)

[窄面板左侧](../evidence/reference-scroll-20261211/narrow-light.png) · [窄面板滑到末尾](../evidence/reference-scroll-20261211/narrow-scroll-end-light.png) · [多素材](../evidence/reference-scroll-20261211/many-narrow-dark.png) · [画布窄面板](../evidence/reference-scroll-20261211/canvas-narrow-light.png) · [操作与测量](../evidence/reference-scroll-20261211/browser-results.json) · [trace](../evidence/reference-scroll-20261211/browser-trace.zip)
