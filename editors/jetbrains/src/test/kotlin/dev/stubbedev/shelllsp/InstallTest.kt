package dev.stubbedev.shelllsp

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir
import java.nio.file.Files
import java.nio.file.Path

class InstallTest {
    private val name = "shell-lsp-v1.2.3-linux-amd64"

    private val binary = "server".toByteArray()

    @TempDir
    lateinit var dir: Path

    private fun installedNames() = Files.list(dir).use { files -> files.map { it.fileName.toString() }.sorted().toList() }

    @Test
    fun `installs the bundled binary as an executable and removes other releases`() {
        Files.writeString(dir.resolve("shell-lsp-v1.0.0-linux-amd64"), "old")
        Files.writeString(dir.resolve("notes.txt"), "keep")

        val installed = installServer(name, binary, dir)

        assertEquals(dir.resolve(name), installed)
        assertEquals("server", Files.readString(installed))
        assertTrue(Files.isExecutable(installed))
        assertEquals(listOf("notes.txt", name), installedNames())
    }

    @Test
    fun `leaves an identical installed binary alone and replaces a different one`() {
        val installed = installServer(name, binary, dir)
        val before = Files.readAttributes(installed, "*").getValue("fileKey")
        installServer(name, binary, dir)
        assertEquals(before, Files.readAttributes(installed, "*").getValue("fileKey"))

        installServer(name, "rebuilt".toByteArray(), dir)
        assertEquals("rebuilt", Files.readString(installed))
        assertEquals(listOf(name), installedNames())
    }

    @Test
    fun `says what it was installing when the directory cannot be created`() {
        val blocked = Files.writeString(dir.resolve("file"), "not a directory").resolve("servers")
        val error = assertThrows(ShellLspException::class.java) { installServer(name, binary, blocked) }
        assertTrue(error.message!!.contains(name))
    }
}
