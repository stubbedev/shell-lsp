package dev.stubbedev.shelllsp

import java.nio.file.Files
import java.nio.file.InvalidPathException
import java.nio.file.Path

internal enum class ServerSource(val label: String) {
    SETTING("the path setting"),
    PATH("PATH"),
    DOWNLOAD("the downloaded release"),
}

internal data class ServerBinary(val path: Path, val source: ServerSource)

internal data class Lookup(
    val configuredPath: String,
    val pathEnv: String?,
    val pathSeparator: Char,
    val executableName: String,
    val downloaded: Path?,
)

internal fun executableName(windows: Boolean): String = if (windows) "$SERVER_NAME.exe" else SERVER_NAME

internal fun findServer(lookup: Lookup, isExecutable: (Path) -> Boolean): ServerBinary? {
    if (lookup.configuredPath.isNotEmpty()) {
        return ServerBinary(configuredServer(lookup.configuredPath, isExecutable), ServerSource.SETTING)
    }
    val onPath = lookup.pathEnv.orEmpty()
        .split(lookup.pathSeparator)
        .mapNotNull(::absoluteDirectory)
        .map { it.resolve(lookup.executableName) }
        .firstOrNull(isExecutable)
    if (onPath != null) {
        return ServerBinary(onPath, ServerSource.PATH)
    }
    return lookup.downloaded?.takeIf(isExecutable)?.let { ServerBinary(it, ServerSource.DOWNLOAD) }
}

private fun absoluteDirectory(entry: String): Path? = try {
    Path.of(entry).takeIf(Path::isAbsolute)
} catch (_: InvalidPathException) {
    null
}

internal fun configuredServer(configured: String, isExecutable: (Path) -> Boolean): Path {
    val path = try {
        Path.of(configured)
    } catch (e: InvalidPathException) {
        throw ShellLspException("the $DISPLAY_NAME path setting \"$configured\" is not a valid path", e)
    }
    if (!path.isAbsolute) {
        throw ShellLspException("the $DISPLAY_NAME path setting must be an absolute path, got \"$configured\"")
    }
    if (!isExecutable(path)) {
        throw ShellLspException("the $DISPLAY_NAME path setting is $configured, which is not an executable file")
    }
    return path
}

internal fun isExecutableFile(path: Path): Boolean = Files.isRegularFile(path) && Files.isExecutable(path)
