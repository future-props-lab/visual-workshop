import { fileBrowser } from "@platform/fileBrowser";
import {
  ProductFilePicker as SharedPicker,
  SharedFileBrowser,
  readBrowserFile,
  type FileBrowserItem,
  type ProductFilePickerProps,
  type SharedFileBrowserProps,
} from "@fpl/core-ui/files";
import {
  useAccountId,
  useAccountPermission,
} from "@platform/auth/AccountAccess";

export function ProductFilePicker(
  props: Omit<ProductFilePickerProps, "request" | "adapter">,
) {
  const account = useAccountId();
  const canWrite = useAccountPermission("content.write");
  if (!account || !canWrite) return null;
  return (
    <SharedPicker
      key={account}
      {...props}
      label={props.label || "选择素材"}
      adapter={fileBrowser}
    />
  );
}
export function LibraryBrowser(
  props: Omit<SharedFileBrowserProps, "adapter" | "writable">,
) {
  const account = useAccountId();
  const writable = useAccountPermission("content.write");
  if (!account) return null;
  return (
    <SharedFileBrowser
      key={account}
      compact
      {...props}
      adapter={fileBrowser}
      writable={writable}
    />
  );
}
export const readLibraryFile = (item: FileBrowserItem, signal: AbortSignal) =>
  readBrowserFile(fileBrowser.request, item, signal);
