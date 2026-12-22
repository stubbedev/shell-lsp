import { serverName } from "../src/serverBinary.ts";

export interface PlatformPackage {
  readonly target: string;
  readonly build: string;
}

export const platformPackages: readonly PlatformPackage[] = [
  { target: "linux-x64", build: "linux-amd64" },
  { target: "linux-arm64", build: "linux-arm64" },
  { target: "alpine-x64", build: "linux-amd64" },
  { target: "alpine-arm64", build: "linux-arm64" },
  { target: "darwin-arm64", build: "darwin-arm64" },
  { target: "win32-x64", build: "windows-amd64" },
  { target: "win32-arm64", build: "windows-arm64" },
];

const releasePrefix = `${serverName}-v`;

export function releaseBinary(version: string, build: string): string {
  return `${releasePrefix}${version}-${build}${build.startsWith("windows-") ? ".exe" : ""}`;
}

export function releaseBinaryProblems(version: string, files: readonly string[]): readonly string[] {
  const bundled = new Set(platformPackages.map(({ build }) => releaseBinary(version, build)));
  const built = files.filter((name) => name.startsWith(releasePrefix)).sort();
  return [
    ...[...bundled].filter((name) => !built.includes(name)).map((name) => `the extension bundles ${name}, which was not built`),
    ...built.filter((name) => !bundled.has(name)).map((name) => `${name} was built, but no extension package bundles it`),
  ];
}
