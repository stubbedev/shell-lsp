package dev.stubbedev.shelllsp

import com.google.gson.JsonParser
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test

class DialectTest {
    private fun parse(json: String) = parseDocumentDialect(JsonParser.parseString(json))

    @Test
    fun `parses a script dialect with its choices`() {
        val found = parse(
            """{"selectable":true,"dialect":"bash","source":"shebang","guessed":false,"description":"from the shebang","directive":true,"dialects":["bash","sh"]}""",
        )
        val script = ScriptDialect("bash", ScriptSource.SHEBANG, false, "from the shebang", true, listOf("bash", "sh"))
        assertEquals(script, found)
        assertEquals(
            listOf("bash (current)", "sh", "Remove the shell directive", LEARN_LABEL),
            shellPicks(script).map(ShellPick::toString),
        )
    }

    @Test
    fun `parses a host dialect`() {
        assertEquals(
            HostDialect("sh", HostSource.HOST_DEFAULT, true, "make's default"),
            parse("""{"selectable":false,"dialect":"sh","source":"hostDefault","guessed":true,"description":"make's default"}"""),
        )
    }

    @Test
    fun `rejects answers that are not a document dialect`() {
        assertThrows(ShellLspException::class.java) { parse("null") }
        assertThrows(ShellLspException::class.java) { parse("""{"selectable":true,"dialect":"bash"}""") }
        assertThrows(ShellLspException::class.java) {
            parse("""{"selectable":false,"dialect":"sh","source":"shebang","guessed":true,"description":"d"}""")
        }
    }
}
