package dev.stubbedev.shelllsp

import java.io.IOException
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.StandardCopyOption
import java.nio.file.attribute.PosixFileAttributeView
import java.nio.file.attribute.PosixFilePermissions

private val executablePermissions = PosixFilePermissions.fromString("rwxr-xr-x")

internal fun installServer(name: String, binary: ByteArray, dir: Path): Path {
    val target = dir.resolve(name)
    try {
        if (isExecutableFile(target) && Files.readAllBytes(target).contentEquals(binary)) {
            return target
        }
        Files.createDirectories(dir)
        val temporary = Files.createTempFile(dir, ".$name.", ".tmp")
        try {
            Files.write(temporary, binary)
            Files.getFileAttributeView(temporary, PosixFileAttributeView::class.java)?.setPermissions(executablePermissions)
            Files.move(temporary, target, StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING)
        } finally {
            Files.deleteIfExists(temporary)
        }
        removeOtherReleases(dir, name)
    } catch (e: IOException) {
        throw ShellLspException("installing $name into $dir", e)
    }
    return target
}

private fun removeOtherReleases(dir: Path, keep: String) {
    Files.newDirectoryStream(dir) { path ->
        val name = path.fileName.toString()
        isReleaseBinaryName(name) && name != keep
    }.use { stale -> stale.forEach(Files::deleteIfExists) }
}
