# README 展示素材

[← 返回项目首页](../README.md)

## 首页封面与品牌

首页封面为本工坊实际运行的首页：[浅色](images/readme/cover.webp)、[深色](images/readme/cover-dark.webp)，随阅读环境的明暗偏好选择。使用原有首页插画、角色布局与视觉工坊 Logo；不再使用通用回退图标，不通过路由拦截替换品牌图片。

截图服务返回的 Logo 已与本机现有 `visual-workshop-mark.png` 做 SHA-256 一致性检查。品牌源文件不单独随文档分发，只出现在实际界面截图里。

## 生成作品示例

README 的“生成示例”展示创作者提供的作品[《【石头门-铃羽/红莉栖】新宿决战》](https://www.bilibili.com/video/BV1FAbp6rEdd)，点击封面或文字链接前往 Bilibili 观看。

[generation-example.jpg](images/readme/generation-example.jpg) 来自该视频的[公开封面](https://i2.hdslb.com/bfs/archive/138b7d153377dfa11cc2d0592fffbea3db31d76a.jpg)，保存为仓库内的 JPEG 并去除元数据，不依赖 B 站图片外链加载；仅包含作品画面，不含账号资料和播放统计。此作品与下面的“像素世界 · 冒险序章”界面演示案例分别展示。

## 四个制作环节

案例「像素世界 · 冒险序章」在隔离环境中建立。通过提供方公开接口只读获取少量已有角色、场景和视频输出，采用中性项目名、角色别名与重新整理的剧本；不修改原项目，不复制供应商凭据，也不重新发起付费生成。

| 图片 | 实际展示内容 |
| --- | --- |
| [story.webp](images/readme/story.webp) | 镜头文稿、叙述与对白、角色和场景引用 |
| [script.webp](images/readme/script.webp) | 分集、场景、四个镜头的概览 |
| [characters.webp](images/readme/characters.webp) | 角色三视图、设计说明与采用图 |
| [settings.webp](images/readme/settings.webp) | 场景主视图、设计说明与采用图 |
| [storyboard.webp](images/readme/storyboard.webp) | 分镜列表、关联参考、来源与镜头属性 |
| [generation.webp](images/readme/generation.webp) | 视频制作面板、多参考、提示词、参数与输出预览 |
| [canvas.webp](images/readme/canvas.webp) | 角色、场景、分镜参考与视频之间的画布关系 |
| [shot-01.webp](images/readme/shot-01.webp) | 已有生成视频：相遇镜头抽帧 |
| [shot-02.webp](images/readme/shot-02.webp) | 已有生成视频：近景镜头抽帧 |
| [shot-03.webp](images/readme/shot-03.webp) | 已有生成视频：搭建镜头抽帧 |

模型列表为隔离环境中的参数展示配置，使用不可访问的占位地址，不包含真实 API Key。视频通过正常上传入口导入隔离项目，所以输出历史会如实显示“上传”，不伪造为本次新生成的任务。

图像、视频、布局和 Logo 均由实际界面渲染；未重绘、拼接或修改 UI。仅对截图和实际视频抽帧进行 WebP 编码压缩，未携带 EXIF。未使用真实组织标识、账号、邮箱、密钥或本机路径作为展示内容。
