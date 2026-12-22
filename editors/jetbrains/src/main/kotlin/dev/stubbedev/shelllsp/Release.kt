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

private const val BINARY_PREFIX = "$SERVER_NAME-v"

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

internal fun releaseBinary(version: ReleaseVersion, osName: String, osArch: String): String? {
    val os = osOf(osName)
    val arch = archOf(osArch)
    val target = releaseTargets.firstOrNull { it.os == os && it.arch == arch } ?: return null
    val suffix = if (target.os == Os.WINDOWS) ".exe" else ""
    return "$BINARY_PREFIX${version.text}-${target.os.id}-${target.arch.id}$suffix"
}

internal fun isReleaseBinaryName(name: String): Boolean = name.startsWith(BINARY_PREFIX)
