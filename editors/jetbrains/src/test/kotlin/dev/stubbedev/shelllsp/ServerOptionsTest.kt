package dev.stubbedev.shelllsp

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class ServerOptionsTest {
    private val defaults = ServerOptions(
        dialect = DialectSetting.DETECT,
        lintEnable = true,
        lintProfile = LintProfile.RECOMMENDED,
        lintExclude = emptyList(),
        lintOptional = emptyList(),
        formatEnable = true,
        formatStyle = FormatStyle(null, Toggle.DEFAULT, Toggle.DEFAULT, Toggle.DEFAULT, Toggle.DEFAULT, Toggle.DEFAULT, Toggle.DEFAULT),
        nixEvaluate = false,
    )

    @Test
    fun `leaves unset style options to editorconfig`() {
        assertEquals(
            mapOf(
                "lint" to mapOf("enable" to true, "profile" to "recommended", "exclude" to emptyList<String>(), "optional" to emptyList<String>()),
                "format" to mapOf("enable" to true),
                "nix" to mapOf("evaluate" to false),
            ),
            defaults.toSettings(),
        )
    }

    @Test
    fun `sends the options that are set`() {
        val options = defaults.copy(
            dialect = DialectSetting.ZSH,
            lintExclude = listOf("SC2034"),
            formatStyle = defaults.formatStyle.copy(indent = 0, binaryNextLine = Toggle.OFF, minify = Toggle.ON),
        )
        val settings = options.toSettings()
        assertEquals("zsh", settings["dialect"])
        assertEquals(mapOf("enable" to true, "indent" to 0, "binaryNextLine" to false, "minify" to true), settings["format"])
        assertEquals(listOf("SC2034"), (settings["lint"] as Map<*, *>)["exclude"])
    }

    @Test
    fun `splits lists on commas and whitespace`() {
        assertEquals(listOf("SC2034", "2086", "all"), splitList(" SC2034, 2086\tall ,"))
        assertEquals(emptyList<String>(), splitList("  "))
    }

    @Test
    fun `parses the indent`() {
        assertEquals(IndentInput.Valid(null), parseIndent(" "))
        assertEquals(IndentInput.Valid(4), parseIndent("4"))
        assertTrue(parseIndent("-1") is IndentInput.Invalid)
        assertTrue(parseIndent("two") is IndentInput.Invalid)
    }
}
