package dev.stubbedev.shelllsp

import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir
import java.nio.file.Files
import java.nio.file.Path
import java.security.MessageDigest
import java.util.HexFormat

class InstallTest {
    private val asset = ReleaseAsset("shell-lsp-v1.2.3-linux-amd64", "https://example.test/binary", "https://example.test/SHA256SUMS")
    private val binary = "server".toByteArray()
    private val digest = HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(binary))

    private fun fetcher(sums: String) = Fetcher { url ->
        when (url) {
            asset.checksumsUrl -> sums.toByteArray()
            asset.url -> binary
            else -> throw AssertionError("unexpected download $url")
        }
    }

    @Test
    fun `installs a verified binary and removes older releases`(@TempDir dir: Path) {
        val stale = Files.writeString(dir.resolve("shell-lsp-v1.0.0-linux-amd64"), "old")
        val unrelated = Files.writeString(dir.resolve("notes.txt"), "keep")

        val installed = installServer(asset, dir, fetcher("$digest  ${asset.name}\n"))

        assertEquals(dir.resolve(asset.name), installed)
        assertArrayEquals(binary, Files.readAllBytes(installed))
        assertTrue(Files.isExecutable(installed))
        assertFalse(Files.exists(stale))
        assertTrue(Files.exists(unrelated))
        assertEquals(listOf("notes.txt", asset.name), Files.list(dir).use { files -> files.map { it.fileName.toString() }.sorted().toList() })
    }

    @Test
    fun `refuses a binary whose checksum does not match`(@TempDir dir: Path) {
        val error = assertThrows(ShellLspException::class.java) {
            installServer(asset, dir, fetcher("${"0".repeat(64)}  ${asset.name}\n"))
        }
        assertTrue(error.message!!.contains("refusing to install"))
        assertEquals(0L, Files.list(dir).use { it.count() })
    }

    @Test
    fun `refuses checksums that are not UTF-8`(@TempDir dir: Path) {
        val fetcher = Fetcher { url -> if (url == asset.checksumsUrl) byteArrayOf(0xff.toByte(), 0xfe.toByte()) else binary }
        assertThrows(ShellLspException::class.java) { installServer(asset, dir, fetcher) }
    }
}
