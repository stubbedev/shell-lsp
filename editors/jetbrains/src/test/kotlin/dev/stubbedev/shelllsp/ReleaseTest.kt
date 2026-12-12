package dev.stubbedev.shelllsp

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class ReleaseTest {
    private val version = ReleaseVersion.parse("1.2.3")
    private val digest = "a".repeat(64)

    @Test
    fun `names the asset the release workflow builds`() {
        val download = serverDownload(version, "Linux", "amd64")
        val base = "https://github.com/stubbedev/shell-lsp/releases/download/v1.2.3"
        assertEquals(
            ServerDownload.Release(ReleaseAsset("shell-lsp-v1.2.3-linux-amd64", "$base/shell-lsp-v1.2.3-linux-amd64", "$base/SHA256SUMS")),
            download,
        )
        assertEquals("shell-lsp-v1.2.3-windows-arm64.exe", (serverDownload(version, "Windows 11", "aarch64") as ServerDownload.Release).asset.name)
        assertEquals("shell-lsp-v1.2.3-darwin-arm64", (serverDownload(version, "Mac OS X", "aarch64") as ServerDownload.Release).asset.name)
    }

    @Test
    fun `reports platforms without a release binary`() {
        assertEquals(ServerDownload.Unsupported("Mac OS X-x86_64"), serverDownload(version, "Mac OS X", "x86_64"))
        assertEquals(ServerDownload.Unsupported("FreeBSD-amd64"), serverDownload(version, "FreeBSD", "amd64"))
    }

    @Test
    fun `accepts only release versions`() {
        assertEquals("1.0.0-rc.1", ReleaseVersion.parse("1.0.0-rc.1").text)
        assertThrows(ShellLspException::class.java) { ReleaseVersion.parse("1.0") }
    }

    @Test
    fun `recognises its own assets`() {
        assertTrue(isReleaseAssetName("shell-lsp-v1.2.3-linux-amd64"))
        assertFalse(isReleaseAssetName("shell-lsp-jetbrains-1.2.3.zip"))
    }

    @Test
    fun `parses SHA256SUMS in both checksum formats`() {
        val sums = parseChecksums("$digest  shell-lsp-v1.2.3-linux-amd64\n$digest *shell-lsp-v1.2.3-linux-arm64\n\n")
        assertEquals(mapOf("shell-lsp-v1.2.3-linux-amd64" to digest, "shell-lsp-v1.2.3-linux-arm64" to digest), sums)
    }

    @Test
    fun `rejects malformed and duplicate SHA256SUMS lines`() {
        assertThrows(ShellLspException::class.java) { parseChecksums("not a checksum line") }
        assertThrows(ShellLspException::class.java) { parseChecksums("$digest  a\n$digest  a\n") }
        assertThrows(ShellLspException::class.java) { expectedChecksum("$digest  a\n", "b") }
    }
}
