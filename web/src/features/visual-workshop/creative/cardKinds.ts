import { Boxes, Clapperboard, PanelsTopLeft, UserRound } from "lucide-react";
import type { LibraryCardKind } from "./api";

export const cardKinds = ["character", "scene", "prop"] as const;
export const libraryCardKinds = [...cardKinds, "storyboard"] as const;

export const cardKindInfo = {
  character: { label: "角色卡", icon: UserRound },
  scene: { label: "场景卡", icon: Clapperboard },
  prop: { label: "道具卡", icon: Boxes },
  storyboard: { label: "分镜", icon: PanelsTopLeft },
} satisfies Record<LibraryCardKind, { label: string; icon: typeof UserRound }>;
