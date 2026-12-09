import { homedir } from 'node:os';
import { join } from 'node:path';
/** Read an explicit credential or the application's own Library; never initialize storage. */
export async function credentialLocation(original, application) {
  if (original) return original;
  if (!/^dsh-[a-z][a-z0-9-]{0,79}$/.test(application)) throw new Error('应用标识无效。');
  return join(homedir(), 'Library/Application Support/FPL', application, 'plugin.json');
}
