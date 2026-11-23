import { credentialLocation } from "./storage.mjs";
import { createHash } from "node:crypto";
import { readFile, lstat } from "node:fs/promises";

export async function applicationRequest(
  ctx,
  config,
  endpoint,
  applicationId,
  operation,
  arguments_,
  context,
) {
  if (!config.credentialFile)
    throw new Error("请配置此应用初始化生成的 plugin.json 路径。");
  const credentialFile = await credentialLocation(config.credentialFile);
  const stat = await lstat(credentialFile);
  if (!stat.isFile() || stat.isSymbolicLink() || stat.mode & 0o077)
    throw new Error("应用凭据文件必须仅所有者可读。");
  const options = JSON.parse(await readFile(credentialFile, "utf8"));
  if (options.endpoint !== endpoint.origin || typeof options.token !== "string")
    throw new Error("应用凭据与服务地址不匹配。");
  const path = operation.path.replace(/\{([^}]+)\}/g, (_match, key) => {
    const value = arguments_.path?.[key];
    if (typeof value !== "string" || !value)
      throw new Error("缺少路径参数：" + key);
    return encodeURIComponent(value);
  });
  const url = new URL(path, endpoint);
  for (const [key, value] of Object.entries(arguments_.query || {}))
    for (const part of Array.isArray(value) ? value : [value])
      url.searchParams.append(key, String(part));
  const headers = { Authorization: "Bearer " + options.token };
  let body;
  if (Object.keys(arguments_.files || {}).length) {
    body = new FormData();
    for (const [key, value] of Object.entries(arguments_.body || {}))
      body.append(key, String(value));
    for (const [field, identity] of Object.entries(arguments_.files)) {
      let offset = 0,
        metadata,
        digest;
      const chunks = [];
      const hasher = createHash("sha256");
      while (true) {
        context.signal.throwIfAborted();
        const chunk = await ctx.dshCore.resourceChunk(identity, offset);
        if (chunk.offset !== offset || chunk.byte_size > 256 * 1024 * 1024)
          throw new Error("Core 资源回执无效或文件过大。");
        const data = Buffer.from(chunk.data_base64, "base64");
        if (
          chunk.next_offset !== offset + data.length ||
          (!data.length && !chunk.eof)
        )
          throw new Error("Core 资源分块不完整。");
        if (digest && digest !== chunk.sha256)
          throw new Error("Core 资源校验和已改变。");
        digest = chunk.sha256;
        hasher.update(data);
        chunks.push(data);
        offset = chunk.next_offset;
        metadata = chunk;
        if (chunk.eof) break;
      }
      if (offset !== metadata.byte_size || hasher.digest("hex") !== digest)
        throw new Error("Core 资源长度不符。");
      body.append(
        field,
        new Blob(chunks, { type: metadata.mime_type }),
        metadata.name,
      );
    }
  } else if (arguments_.body !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(arguments_.body);
  }
  const response = await fetch(url, {
    method: operation.method,
    headers,
    body,
    signal: AbortSignal.any([context.signal, AbortSignal.timeout(300000)]),
    redirect: "error",
  });
  if (!response.ok) {
    let message = "";
    try {
      const error = await response.json();
      message =
        error.message ||
        error.title ||
        (typeof error.detail === "string" ? error.detail : "");
    } catch {}
    throw new Error(message || "应用请求失败：" + response.status);
  }
  if (response.status === 204) return { ok: true };
  if (response.headers.get("content-type")?.includes("application/json"))
    return await response.json();
  let total = 0;
  const chunks = [];
  for await (const chunk of response.body) {
    total += chunk.byteLength;
    if (total > 256 * 1024 * 1024)
      throw new Error("应用导出超过 Core 资源上限，请从应用界面下载。");
    chunks.push(chunk);
  }
  const mime = (
    response.headers.get("content-type") || "application/octet-stream"
  ).split(";")[0];
  const extension =
    {
      "application/zip": "zip",
      "video/mp4": "mp4",
      "image/png": "png",
      "application/json": "json",
      "application/vnd.openxmlformats-officedocument.presentationml.presentation":"pptx",
      "application/pdf":"pdf",
      "audio/wav":"wav",
      "audio/mpeg":"mp3",
      "text/plain":"txt",
      "text/markdown":"md",
    }[mime] || "bin";
  const resource = await ctx.dshCore.importResource(
    Buffer.concat(chunks),
    {
      application_id: applicationId,
      name: applicationId + "-export." + extension,
      mime_type: mime,
    },
    context.signal,
  );
  return { resource };
}
