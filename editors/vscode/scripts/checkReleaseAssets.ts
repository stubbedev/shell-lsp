import { readdir } from "node:fs/promises";
import { parseArgs } from "node:util";
import { releaseBinaryProblems } from "./packages.ts";

const {
  positionals: [dir, version, ...extra],
} = parseArgs({ allowPositionals: true, strict: true });
if (dir === undefined || version === undefined || extra.length > 0) {
  throw new Error("usage: node scripts/checkReleaseAssets.ts <directory just dist wrote> <version without the leading v>");
}

const problems = releaseBinaryProblems(version, await readdir(dir));
if (problems.length > 0) {
  throw new Error(`the release in ${dir} does not match what the VS Code extension bundles:\n${problems.join("\n")}`);
}
