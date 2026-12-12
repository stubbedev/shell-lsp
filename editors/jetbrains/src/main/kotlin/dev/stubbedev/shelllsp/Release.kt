package dev.stubbedev.shelllsp

internal enum class Os(val id: String) {
    LINUX("linux"),
    DARWIN("darwin"),
    WINDOWS("windows"),
}

internal enum class Arch(val id: String) {
    AMD64("amd64"),
    ARM64("arm64"),
}

internal data class ReleaseTarget(val os: Os, val arch: Arch)

internal data class ReleaseAsset(val name: String, val url: String, val checksumsUrl: String)

internal sealed interface ServerDownload {
    data class Release(val asset: ReleaseAsset) : ServerDownload

    data class Unsupported(val platform: String) : ServerDownload
}

@JvmInline
internal value class ReleaseVersion private constructor(val text: String) {
    companion object {
        private val pattern = Regex("""\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?""")

        fun parse(text: String): ReleaseVersion {
            if (!pattern.matches(text)) {
                throw ShellLspException("plugin version \"$text\" is not a release version like 1.2.3")
            }
            return ReleaseVersion(text)
        }
    }
}

internal val releaseTargets = listOf(
    ReleaseTarget(Os.LINUX, Arch.AMD64),
    ReleaseTarget(Os.LINUX, Arch.ARM64),
    ReleaseTarget(Os.DARWIN, Arch.ARM64),
    ReleaseTarget(Os.WINDOWS, Arch.AMD64),
    ReleaseTarget(Os.WINDOWS, Arch.ARM64),
)

private const val ASSET_PREFIX = "$SERVER_NAME-v"

internal fun osOf(osName: String): Os? = when {
    osName.startsWith("Linux") -> Os.LINUX
    osName.startsWith("Mac") -> Os.DARWIN
    osName.startsWith("Windows") -> Os.WINDOWS
    else -> null
}

internal fun archOf(osArch: String): Arch? = when (osArch) {
    "amd64", "x86_64" -> Arch.AMD64
    "aarch64", "arm64" -> Arch.ARM64
    else -> null
}

internal fun serverDownload(version: ReleaseVersion, osName: String, osArch: String): ServerDownload {
    val os = osOf(osName)
    val arch = archOf(osArch)
    val target = releaseTargets.firstOrNull { it.os == os && it.arch == arch }
        ?: return ServerDownload.Unsupported("$osName-$osArch")
    return ServerDownload.Release(releaseAsset(version, target))
}

internal fun releaseAsset(version: ReleaseVersion, target: ReleaseTarget): ReleaseAsset {
    val base = "$REPOSITORY/releases/download/v${version.text}"
    val suffix = if (target.os == Os.WINDOWS) ".exe" else ""
    val name = "$ASSET_PREFIX${version.text}-${target.os.id}-${target.arch.id}$suffix"
    return ReleaseAsset(name, "$base/$name", "$base/SHA256SUMS")
}

internal fun isReleaseAssetName(name: String): Boolean = name.startsWith(ASSET_PREFIX)

private val checksumLine = Regex("""^([0-9a-f]{64}) [ *](.+)$""")

internal fun parseChecksums(text: String): Map<String, String> {
    val sums = LinkedHashMap<String, String>()
    text.split("\n").forEachIndexed { index, line ->
        if (line.isBlank()) {
            return@forEachIndexed
        }
        val match = checksumLine.matchEntire(line)
            ?: throw ShellLspException("SHA256SUMS line ${index + 1} is not \"<sha256>  <file>\": \"$line\"")
        val (digest, name) = match.destructured
        if (sums.put(name, digest) != null) {
            throw ShellLspException("SHA256SUMS lists $name more than once")
        }
    }
    return sums
}

internal fun expectedChecksum(text: String, name: String): String =
    parseChecksums(text)[name] ?: throw ShellLspException("SHA256SUMS has no entry for $name")
