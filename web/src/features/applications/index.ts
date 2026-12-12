import { Clapperboard } from "lucide-react";
import type { components } from "@generated/api";

export const VISUAL_WORKSHOP_DEFINITION = {
  id: "visual-workshop",
  serviceId: "visual" satisfies components["schemas"]["ServiceId"],
  name: "视觉创作工坊",
  description: "统一管理图像、视频与自由画布项目，让视觉内容从灵感走向成品。",
  category: "visual",
  capabilities: ["图像", "视频", "画布", "AI创作"],
  path: "/apps/visual-workshop",
  icon: Clapperboard,
  brandImage: "/brand/visual-workshop-mark.png",
} as const;

export type ApplicationDefinition = typeof VISUAL_WORKSHOP_DEFINITION;

// Conversation groups only display a workshop name and its local mark.
function workshop(id: string, name: string) {
  return { id, name, brandImage: `/brand/${id}-mark.png` };
}

export const APPLICATION_DEFINITIONS = [
  workshop("presentation-workshop", "演示工坊"),
  workshop("thought-workshop", "思绪工坊"),
  workshop("interview-assistant", "面试助手"),
  VISUAL_WORKSHOP_DEFINITION,
  workshop("galgame-workshop", "Galgame 工坊"),
  workshop("video-editor", "视频剪辑工坊"),
  workshop("motion-compositor", "特效制作工坊"),
  workshop("audio-annotation", "录音标注工坊"),
  workshop("director-desk", "导演台"),
  workshop("spreadsheet-workshop", "表格工坊"),
] as const;
