import { createSearchablePicker } from "@fpl/controls/searchable-picker";
import { apiErrorMessage } from "@platform/api/errors";
import { ImagePreview } from "./ImagePreview";
import { LoadingState } from "./LoadingState";

export type { PickerItem } from "@fpl/controls/searchable-picker";
export const { SearchablePickerDialog, SearchablePickerField } =
  createSearchablePicker({ ImagePreview, LoadingState, apiErrorMessage });
