import { readFile, lstat } from "node:fs/promises";
import { homedir } from "node:os";
import { join, resolve, relative } from "node:path";
export async function credentialLocation(
  original,
  application,
  serviceDirectory,
) {
  const locator =
    process.env.DSH_FPL_STORAGE_CONFIG ||
    join(homedir(), "Library/Preferences/dsh-fpl-storage.json");
  let stat;
  try {
    stat = await lstat(locator);
  } catch (e) {
    if (e.code === "ENOENT") {
      if (original) return original;
      let installation;
      try {
        installation = JSON.parse(
          await readFile(
            new URL("./service-installation.json", import.meta.url),
            "utf8",
          ),
        );
      } catch {
        if (!serviceDirectory)
          throw Object.assign(new Error("请填写服务安装目录或应用初始化生成的 credentialFile。"), { code: "FPL_SETUP_REQUIRED" });
      }
      if (
        installation &&
        (installation.version !== 1 || installation.id !== application)
      )
        throw new Error("应用安装描述不匹配。");
      return join(
        serviceDirectory || installation.repository,
        ".runtime/application/plugin.json",
      );
    }
    throw e;
  }
  if (!stat.isFile() || stat.isSymbolicLink() || stat.mode & 0o077)
    throw new Error("统一存储配置必须仅所有者可读。");
  const value = JSON.parse(await readFile(locator, "utf8"));
  if (value.version !== 1 || !value.root || !value.instance)
    throw new Error("统一存储配置无效。");
  const marker = JSON.parse(
    await readFile(join(value.root, ".dsh-fpl-storage.json"), "utf8"),
  );
  if (marker.instance !== value.instance)
    throw new Error("统一存储磁盘不匹配。");
  const target = original
    ? value.relocations?.[original] || original
    : join(value.root, "workshops", application, "plugin.json");
  if (
    target !== original &&
    (relative(resolve(value.root), resolve(target)).startsWith("..") ||
      !relative(resolve(value.root), resolve(target)))
  )
    throw new Error("应用凭据重定向越界。");
  return target;
}
