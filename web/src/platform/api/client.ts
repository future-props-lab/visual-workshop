import { createWorkshopClient } from "@fpl/transfer/workshop";
import createClient from "openapi-fetch";
import type { paths } from "@generated/api";
import * as errors from "@platform/api/errors";
import {
  APPLICATION_ID,
  applySessionHeaders,
  notifyAuthRequired,
  notifyPermissionsChanged,
} from "@platform/api/studioAuth";
import {
  addApplicationBuild,
  observeApplicationBuild,
  withEditorRequest,
} from "@fpl/core-ui/lifecycle";

export { ApiError, type ProblemDetail } from "@platform/api/errors";
export {
  filenameFromContentDisposition,
  type ApiDownload,
} from "@fpl/transfer/workshop";

const client = createWorkshopClient({
  baseUrl: import.meta.env.VITE_API_BASE || "",
  send: (request, dispatch) =>
    withEditorRequest(APPLICATION_ID, request, dispatch),
  applySessionHeaders,
  addApplicationBuild,
  observeApplicationBuild,
  notifyAuthRequired,
  notifyPermissionsChanged,
  errors,
});

export const api = createClient<paths>(client.options);
api.use(client.middleware);
export const {
  createUploadTransfer,
  requestApi,
  fetchApiJson,
  fetchApiBlob,
  fetchApiDownload,
  unwrap,
} = client;
