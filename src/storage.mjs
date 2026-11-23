import { readFile, lstat } from "node:fs/promises";
import { homedir } from "node:os";
import { join, resolve, relative } from "node:path";
export async function credentialLocation(original) {
  const locator = process.env.DSH_FPL_STORAGE_CONFIG || join(homedir(), "Library/Preferences/dsh-fpl-storage.json");
  let stat;
  try { stat = await lstat(locator); } catch (e) { if (e.code === "ENOENT") return original; throw e; }
  if (!stat.isFile() || stat.isSymbolicLink() || stat.mode & 0o077) throw new Error("统一存储配置必须仅所有者可读。");
  const value = JSON.parse(await readFile(locator, "utf8"));
  if (value.version !== 1 || !value.root || !value.instance) throw new Error("统一存储配置无效。");
  const marker = JSON.parse(await readFile(join(value.root, ".dsh-fpl-storage.json"), "utf8"));
  if (marker.instance !== value.instance) throw new Error("统一存储磁盘不匹配。");
  const target = value.relocations?.[original] || original;
  if (target !== original && (relative(resolve(value.root), resolve(target)).startsWith("..") || !relative(resolve(value.root), resolve(target)))) throw new Error("应用凭据重定向越界。");
  return target;
}
