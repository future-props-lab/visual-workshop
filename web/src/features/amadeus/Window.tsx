import {
  useRuntimeAccess,
  type AccountSessionContext,
} from "@features/accounts";
import { fetchApiBlob, fetchApiJson } from "@platform/api/client";
import { imageVariants } from "@fpl/responsive-image/workshop-variants";
import { AmadeusAvatar } from "./Avatar";
import { ProjectPicker } from "./ProjectPicker";
import { useAppearance } from "./useAppearance";
import { useAmadeusController } from "./useAmadeusController";
import { createWorkshopWindow } from "@fpl/assistant-runtime/window";

export const AmadeusWindow = createWorkshopWindow<AccountSessionContext>({
  ownerOf: (session) => session.me.user.id,
  canWrite: (session) =>
    session.me.permission_keys?.includes("content.write") ?? false,
  useRuntimeAccess,
  useAppearance,
  useController: useAmadeusController,
  fetchApiJson,
  media: { readBlob: fetchApiBlob },
  Avatar: AmadeusAvatar,
  ProjectPicker,
  workshopImage: (brand) => imageVariants[brand]?.["64"],
});
