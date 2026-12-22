import assert from "node:assert/strict";
import { describe, test } from "node:test";
import { releaseBinary, releaseBinaryProblems } from "../../scripts/packages.ts";

describe("releaseBinary", () => {
  test("names the binary just dist builds, with .exe on Windows", () => {
    assert.equal(releaseBinary("1.2.3", "darwin-arm64"), "shell-lsp-v1.2.3-darwin-arm64");
    assert.equal(releaseBinary("1.2.3", "windows-amd64"), "shell-lsp-v1.2.3-windows-amd64.exe");
  });
});

describe("releaseBinaryProblems", () => {
  const names = [
    "shell-lsp-v1.2.3-linux-amd64",
    "shell-lsp-v1.2.3-linux-arm64",
    "shell-lsp-v1.2.3-darwin-arm64",
    "shell-lsp-v1.2.3-windows-amd64.exe",
    "shell-lsp-v1.2.3-windows-arm64.exe",
  ];

  test("accepts what just dist builds", () => {
    assert.deepEqual(releaseBinaryProblems("1.2.3", ["SHA256SUMS", ...names].reverse()), []);
  });

  test("names a binary the extension bundles that was not built", () => {
    assert.deepEqual(
      releaseBinaryProblems(
        "1.2.3",
        names.filter((name) => !name.includes("windows-arm64")),
      ),
      ["the extension bundles shell-lsp-v1.2.3-windows-arm64.exe, which was not built"],
    );
  });

  test("names a binary that no extension package bundles", () => {
    assert.deepEqual(releaseBinaryProblems("1.2.3", [...names, "shell-lsp-v1.2.3-freebsd-amd64"]), [
      "shell-lsp-v1.2.3-freebsd-amd64 was built, but no extension package bundles it",
    ]);
  });
});
