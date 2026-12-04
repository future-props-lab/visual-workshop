/** Application-owned identity; common transport is supplied by the public Core package. */
import { applicationRequest as request } from "@dsh-plugin-fpl/dsh-core/dsh-runtime";
import { credentialLocation } from "./storage.mjs";

export function applicationRequest(ctx, config, endpoint, applicationId, operation, args, execution) {
  if (applicationId !== APPLICATION) throw new Error("插件只能连接其绑定的应用。");
  const core = ctx.dshCore;
  const send = () => request({
    credentialLocation,
    localServiceConfiguration: core.localServiceConfiguration?.bind(core),
    resourceChunk: core.resourceChunk?.bind(core),
    importResourceStream: core.importResourceStream?.bind(core),
    importResource: core.importResource?.bind(core),
  }, config, endpoint, APPLICATION, operation, args, execution);
  return config.ensureService ? Promise.resolve().then(config.ensureService).then(send) : send();
}
const APPLICATION = "visual-workshop";
