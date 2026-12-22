package dev.stubbedev.shelllsp

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class ReleaseTest {
    private val version = ReleaseVersion.parse("1.2.3")

    @Test
    fun `names the binary just dist builds for the platform`() {
        assertEquals("shell-lsp-v1.2.3-linux-amd64", releaseBinary(version, "Linux", "amd64"))
        assertEquals("shell-lsp-v1.2.3-windows-arm64.exe", releaseBinary(version, "Windows 11", "aarch64"))
        assertEquals("shell-lsp-v1.2.3-darwin-arm64", releaseBinary(version, "Mac OS X", "aarch64"))
    }

    @Test
    fun `has no binary for platforms the release does not build`() {
        assertNull(releaseBinary(version, "Mac OS X", "x86_64"))
        assertNull(releaseBinary(version, "FreeBSD", "amd64"))
    }

    @Test
    fun `accepts only release versions`() {
        assertEquals("1.0.0-rc.1", ReleaseVersion.parse("1.0.0-rc.1").text)
        assertThrows(ShellLspException::class.java) { ReleaseVersion.parse("1.0") }
    }

    @Test
    fun `recognises its own binaries`() {
        assertTrue(isReleaseBinaryName("shell-lsp-v1.2.3-linux-amd64"))
        assertFalse(isReleaseBinaryName("shell-lsp-jetbrains-1.2.3.zip"))
    }
}
