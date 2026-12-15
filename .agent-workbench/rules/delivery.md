# 验证与交付

- 按改动选择 `pnpm test`（DSH 插件）、`pnpm test:go`、`pnpm --dir web test` 和构建；页面核对明暗主题、宽窄屏及编辑草稿保护。接口变更更新生成客户端，不手改生成物。
- 本机已有品牌包时用 `pnpm build:local`；通用分发用 `pnpm build`，不携带个人资源。插件启停或安装变更另用实际包和隔离 Harness 验证。
- 重要边界变化更新[决策记录](../verification/legacy-decisions.md)；联合工作区交付先固定本应用提交，再更新总仓库 gitlink。说明实际验证和未覆盖部分。
