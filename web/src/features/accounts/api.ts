import { createAccountApi } from "@fpl/account-client";
import type { TransferOptions } from "@fpl/transfer";
import type { components, paths } from "@generated/api";
import { api, createUploadTransfer, unwrap } from "@platform/api/client";

export type AuthMe = components["schemas"]["AuthMeOut"];
export type AccountSession = components["schemas"]["AccountSessionOut"];
export type ApiKey = components["schemas"]["ApiKeyOut"];
export type ManagedAccount = components["schemas"]["AccountOut"];
export type SecurityEvent = components["schemas"]["SecurityAuditEventOut"];
export type AccountSessionContext = {
  me: AuthMe;
  refresh: () => Promise<void>;
  logout: () => Promise<void>;
};

export const {
  requestCurrentSession,
  getMe,
  login,
  logout,
  changePassword,
  reauthenticate,
  updateProfile,
  putAvatar,
  deleteAvatar,
  listAccountSessions,
  deleteAccountSession,
  revokeOtherSessions,
  listApiKeys,
  createApiKey,
  revokeApiKey,
  revealApiKeySecret,
  renewApiKey,
  deleteApiKey,
  listSecurityEvents,
  listPlatformAccounts,
  createPlatformAccount,
  updatePlatformAccount,
  resetPlatformAccountPassword,
} = createAccountApi<
  paths,
  components["schemas"],
  TransferOptions["onProgress"]
>({
  api,
  unwrap,
  createUploadTransfer,
});
