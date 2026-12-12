import type { AccountSessionContext } from "@features/accounts";
import { fetchApiBlob } from "@platform/api/client";
import { imageVariants } from "@fpl/responsive-image/workshop-variants";
import { AmadeusAvatar } from "./Avatar";
import { ProjectPicker } from "./ProjectPicker";
import { AMADEUS_PACKAGE_URL } from "@shared/live2d/bundled";
import { useAmadeusController } from "./useAmadeusController";
import {
  createBundledAppearance,
  createWorkshopWindow,
} from "@fpl/assistant-runtime/window";

export const AmadeusWindow = createWorkshopWindow<AccountSessionContext>({
  ownerOf: (session) => session.me.user.id,
  canWrite: (session) =>
    session.me.permission_keys?.includes("content.write") ?? false,
  useAppearance: createBundledAppearance(
    AMADEUS_PACKAGE_URL,
    "红莉栖 · 内置角色",
  ),
  useController: useAmadeusController,
  media: { readBlob: fetchApiBlob },
  Avatar: AmadeusAvatar,
  ProjectPicker,
  workshopImage: (brand) => imageVariants[brand]?.["64"],
});
