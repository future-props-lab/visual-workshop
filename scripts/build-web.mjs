import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
const web = fileURLToPath(new URL("../web/", import.meta.url));
execFileSync(
  process.execPath,
  [web + "node_modules/typescript/bin/tsc", "--noEmit"],
  { cwd: web, stdio: "inherit" },
);
execFileSync(
  process.execPath,
  [web + "node_modules/vite/bin/vite.js", "build"],
  { cwd: web, stdio: "inherit" },
);
