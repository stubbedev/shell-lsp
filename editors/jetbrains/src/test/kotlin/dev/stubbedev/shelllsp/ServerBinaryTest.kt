package dev.stubbedev.shelllsp

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test
import java.nio.file.Path

class ServerBinaryTest {
    private val downloaded = Path.of("/storage/shell-lsp-v1.2.3-linux-amd64")

    private fun lookup(configured: String = "", pathEnv: String? = "relative:/usr/bin:/opt/bin") =
        Lookup(configured, pathEnv, ':', "shell-lsp", downloaded)

    @Test
    fun `prefers the configured path`() {
        val found = findServer(lookup("/custom/shell-lsp")) { true }
        assertEquals(ServerBinary(Path.of("/custom/shell-lsp"), ServerSource.SETTING), found)
    }

    @Test
    fun `rejects a relative or missing configured path`() {
        assertThrows(ShellLspException::class.java) { findServer(lookup("bin/shell-lsp")) { true } }
        assertThrows(ShellLspException::class.java) { findServer(lookup("/missing/shell-lsp")) { false } }
    }

    @Test
    fun `searches absolute PATH entries before the download`() {
        val onPath = Path.of("/opt/bin/shell-lsp")
        assertEquals(ServerBinary(onPath, ServerSource.PATH), findServer(lookup()) { it == onPath || it == downloaded })
        assertEquals(ServerBinary(downloaded, ServerSource.DOWNLOAD), findServer(lookup(pathEnv = null)) { it == downloaded })
        assertNull(findServer(lookup()) { it == Path.of("relative/shell-lsp").toAbsolutePath() })
    }
}
