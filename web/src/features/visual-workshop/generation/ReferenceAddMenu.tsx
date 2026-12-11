import * as Menu from "@radix-ui/react-dropdown-menu";
import { Image, Music, Video } from "lucide-react";
import type { ReactNode } from "react";
import type { ReferenceMediaKind } from "./ReferenceMediaGroup";

/** The same entry point is used beside every compact media reference list. */
export function ReferenceAddMenu({ children, kind, label, disabled = false }: {
  children: ReactNode;
  kind: ReferenceMediaKind;
  label: string;
  disabled?: boolean;
}) {
  const Icon = { image: Image, video: Video, audio: Music }[kind];
  const kindLabel = { image: "图片", video: "视频", audio: "音频" }[kind];
  return (
    <Menu.Root>
      <Menu.Trigger asChild>
        <button type="button" className="reference-strip-add" aria-label={`添加${label}`} title={`添加${label}`} disabled={disabled}>
          <Icon aria-hidden />
          <span>{kindLabel}</span>
        </button>
      </Menu.Trigger>
      <Menu.Portal>
        <Menu.Content className="reference-menu" sideOffset={6} align="start">
          {children}
        </Menu.Content>
      </Menu.Portal>
    </Menu.Root>
  );
}
