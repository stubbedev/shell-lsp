package dev.stubbedev.shelllsp

import java.io.IOException
import java.nio.ByteBuffer
import java.nio.charset.CharacterCodingException
import java.nio.charset.CodingErrorAction
import java.nio.charset.StandardCharsets
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.StandardCopyOption
import java.nio.file.attribute.PosixFileAttributeView
import java.nio.file.attribute.PosixFilePermissions
import java.security.MessageDigest
import java.util.HexFormat

internal fun interface Fetcher {
    fun fetch(url: String): ByteArray
}

private val executablePermissions = PosixFilePermissions.fromString("rwxr-xr-x")

internal fun installServer(asset: ReleaseAsset, dir: Path, fetcher: Fetcher): Path {
    val expected = expectedChecksum(decodeUtf8(asset.checksumsUrl, fetcher.fetch(asset.checksumsUrl)), asset.name)
    val binary = fetcher.fetch(asset.url)
    val actual = HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(binary))
    if (actual != expected) {
        throw ShellLspException("SHA-256 of ${asset.url} is $actual but SHA256SUMS lists $expected; refusing to install it")
    }
    val target = dir.resolve(asset.name)
    try {
        Files.createDirectories(dir)
        val temporary = Files.createTempFile(dir, ".${asset.name}.", ".tmp")
        try {
            Files.write(temporary, binary)
            Files.getFileAttributeView(temporary, PosixFileAttributeView::class.java)?.setPermissions(executablePermissions)
            Files.move(temporary, target, StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING)
        } finally {
            Files.deleteIfExists(temporary)
        }
        removeOtherReleases(dir, asset.name)
    } catch (e: IOException) {
        throw ShellLspException("installing ${asset.name} into $dir", e)
    }
    return target
}

private fun decodeUtf8(url: String, bytes: ByteArray): String = try {
    StandardCharsets.UTF_8.newDecoder()
        .onMalformedInput(CodingErrorAction.REPORT)
        .onUnmappableCharacter(CodingErrorAction.REPORT)
        .decode(ByteBuffer.wrap(bytes))
        .toString()
} catch (e: CharacterCodingException) {
    throw ShellLspException("$url is not UTF-8 text", e)
}

private fun removeOtherReleases(dir: Path, keep: String) {
    Files.newDirectoryStream(dir) { path ->
        val name = path.fileName.toString()
        isReleaseAssetName(name) && name != keep
    }.use { stale -> stale.forEach(Files::deleteIfExists) }
}
