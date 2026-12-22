import { createVSIX } from "@vscode/vsce";
import { chmod, copyFile, mkdir, rm } from "node:fs/promises";
import { join, resolve } from "node:path";
import { parseArgs } from "node:util";
import packageJson from "../package.json" with { type: "json" };
import { bundledServer } from "../src/serverBinary.ts";
import { platformPackages, releaseBinary } from "./packages.ts";

const {
  positionals: [distArgument, ...extra],
} = parseArgs({ allowPositionals: true, strict: true });
if (distArgument === undefined || extra.length > 0) {
  throw new Error("usage: node scripts/package.ts <directory just dist wrote>");
}
const dist = resolve(distArgument);
const root = join(import.meta.dirname, "..");
const serverDir = join(root, "server");
const shared = { cwd: root, dependencies: false };

await rm(serverDir, { recursive: true, force: true });
await createVSIX(shared);
try {
  for (const { target, build } of platformPackages) {
    const server = bundledServer(root, target.startsWith("win32-") ? "win32" : "linux");
    await mkdir(serverDir, { recursive: true });
    await copyFile(join(dist, releaseBinary(packageJson.version, build)), server);
    await chmod(server, 0o755);
    await createVSIX({ ...shared, target });
    await rm(serverDir, { recursive: true });
  }
} finally {
  await rm(serverDir, { recursive: true, force: true });
}
