<div align="center">

# 视觉创作工坊

**把角色、场景与故事，连成可创作的世界。**

<sub>Visual Workshop · Future Props Lab</sub>

<p>
  <a href="#quick-start">快速开始</a> ·
  <a href="#showcase">功能展示</a> ·
  <a href="#documentation">使用文档</a> ·
  <a href="#ecosystem">更多工坊</a>
</p>

<img src="docs/images/readme/cover.webp" alt="视觉创作工坊产品封面" width="100%" />

</div>

从角色与场景设定，到剧本分镜、图像视频和三维预演，在同一张画布里组织素材、建立参考关系，继续完成下一个镜头。

## 创作亮点

| 能力 | 你可以做什么 |
| --- | --- |
| **自由画布** | 文字、图像、视频、音频节点与参考连线。 |
| **设定与分镜** | 角色、场景、道具、剧本和镜头信息集中维护。 |
| **公共生成能力** | 通过内嵌 Core 接入已配置的模型与生成任务。 |
| **三维预演** | 搭建场景、安排机位，预先检查镜头画面。 |

**使用流程**：整理设定 → 编写剧本 → 组织画布与分镜 → 三维预演 → 生成与整理镜头素材。

<a id="showcase"></a>

## 看看实际工作界面

### 让灵感在画布上接得起来

把文字、图像、视频与音频放在一起。用连线组织上下文和参考关系，让一次探索成为下一次创作的起点。

<a href="docs/images/readme/canvas.webp"><img src="docs/images/readme/canvas.webp" alt="视觉创作工坊：让灵感在画布上接得起来" width="100%" /></a>

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>先把人物和世界设定清楚</strong><br /><br />
      <a href="docs/images/readme/settings.webp"><img src="docs/images/readme/settings.webp" alt="先把人物和世界设定清楚" width="100%" /></a>
      <p>在项目里维护角色、场景与道具设定，把故事里的对象变成可以反复引用的创作资料。</p>
    </td>
    <td width="50%" valign="top">
      <strong>从一段故事，拆到每一个镜头</strong><br /><br />
      <a href="docs/images/readme/script.webp"><img src="docs/images/readme/script.webp" alt="从一段故事，拆到每一个镜头" width="100%" /></a>
      <p>按集、场景和镜头组织剧本，记录画面、对白与声音；分镜与素材一起管理。</p>
    </td>
  </tr>
</table>

### 先搭空间，再决定镜头

在三维场景里摆放物体、人物与机位，检查空间和构图，再把预演接回镜头创作。

<a href="docs/images/readme/previs.webp"><img src="docs/images/readme/previs.webp" alt="视觉创作工坊：先搭空间，再决定镜头" width="100%" /></a>

配图来自公开演示项目「海风书屋」。封面为产品插画，功能图为实际界面；模型能力需配置对应服务。

<a id="quick-start"></a>

## 开始你的第一次创作

准备 Git、Python 3.11+、Node.js 22.12+、pnpm、uv 和 FFmpeg/ffprobe，然后执行：

```sh
git clone https://github.com/future-props-lab/visual-workshop.git
cd visual-workshop
pnpm run setup --desktop
pnpm --dir desktop start
```

安装脚本会按 `fpl-core.lock.json` 获取固定版本的公共 Core，并准备依赖和界面，无需手动克隆 Core。桌面入口将公共能力内嵌运行。当前桌面支持范围、构建说明与验收状态见[桌面文档](docs/desktop.md)。

<a id="documentation"></a>

## 使用与开发文档

| 入口 | 内容 |
| --- | --- |
| [使用、运行与维护](docs/usage-and-maintenance.md) | 源码安装、兼容服务、账号、存储、迁移与恢复 |
| [桌面开发与构建](docs/desktop.md) | 桌面运行、支持范围与当前交付状态 |
| [DSH 插件接入](docs/PLUGIN.zh.md) | 通过 DeepSeek Harness 连接与使用 |
| [验证记录](docs/verification.md) | 已验证能力与实际验收边界 |
| [展示素材说明](docs/readme-media.md) | 封面来源、示例内容和功能图对应关系 |


<a id="ecosystem"></a>

## 让创作继续

[视频剪辑工坊](https://github.com/future-props-lab/video-editor) · [演示工坊](https://github.com/future-props-lab/presentation-workshop) · [思绪工坊](https://github.com/future-props-lab/thought-workshop) · [Galgame 工坊](https://github.com/future-props-lab/galgame-workshop) · [录音标注工坊](https://github.com/future-props-lab/audio-annotation)

公共能力：[FPL Core](https://github.com/future-props-lab/fpl-core) · 整套项目：[未来道具研究所](https://github.com/future-props-lab/fpl-workspace)
