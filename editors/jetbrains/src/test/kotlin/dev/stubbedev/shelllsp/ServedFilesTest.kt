package dev.stubbedev.shelllsp

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class ServedFilesTest {
    private fun byName(name: String) = ServedFiles.of(name) { throw AssertionError("$name is decided by its name") }

    @Test
    fun `decides host languages by name like the server`() {
        assertEquals(ServedLanguage.MAKEFILE, byName("GNUmakefile"))
        assertEquals(ServedLanguage.MAKEFILE, byName("rules.mk"))
        assertEquals(ServedLanguage.JUST, byName(".justfile"))
        assertEquals(ServedLanguage.NIX, byName("flake.nix"))
        assertEquals(ServedLanguage.DOCKERFILE, byName("Containerfile"))
        assertEquals(ServedLanguage.DOCKERFILE, byName("Dockerfile.dev"))
        assertEquals(ServedLanguage.DOCKERFILE, byName("app.Dockerfile"))
        assertEquals(ServedLanguage.HCL, byName("docker-bake.hcl"))
    }

    @Test
    fun `leaves a dockerignore companion alone`() {
        assertNull(ServedFiles.of("Dockerfile.dockerignore") { null })
    }

    @Test
    fun `decides shell scripts by name and extension`() {
        assertEquals(ServedLanguage.SHELLSCRIPT, byName("install.sh"))
        assertEquals(ServedLanguage.SHELLSCRIPT, byName("prompt.zsh-theme"))
        assertEquals(ServedLanguage.SHELLSCRIPT, byName(".zshrc"))
        assertEquals(ServedLanguage.SHELLSCRIPT, byName(".bash_completion"))
        assertEquals(ServedLanguage.BATS, byName("cli.bats"))
    }

    @Test
    fun `reads the shebang only of files without an extension`() {
        assertEquals(ServedLanguage.SHELLSCRIPT, ServedFiles.of("configure") { "#!/bin/sh" })
        assertEquals(ServedLanguage.SHELLSCRIPT, ServedFiles.of("run") { "#!/usr/bin/env -S bash -e" })
        assertEquals(ServedLanguage.SHELLSCRIPT, ServedFiles.of("run") { "#!/usr/bin/env LC_ALL=C zsh" })
        assertEquals(ServedLanguage.BATS, ServedFiles.of("test") { "#!/usr/bin/env bats" })
        assertNull(ServedFiles.of("script") { "#!/usr/bin/env python3" })
        assertNull(ServedFiles.of("notes") { "plain text" })
        assertNull(ServedFiles.of("main.py") { throw AssertionError("a file with an extension is not read") })
    }
}
