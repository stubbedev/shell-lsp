package dev.stubbedev.shelllsp

import com.google.gson.JsonElement
import com.google.gson.JsonObject
import com.google.gson.JsonPrimitive

internal const val DIALECT_DOCS_URL = "$REPOSITORY#dialects"
internal const val HOST_SHELL_DOCS_URL = "$REPOSITORY#shell-in-other-files"
internal const val LEARN_LABEL = "How is the shell detected?"

internal enum class ScriptSource(val id: String) {
    DEFAULT("default"),
    OVERRIDE("override"),
    SHELLCHECKRC("shellcheckrc"),
    EDITORCONFIG("editorconfig"),
    DIRECTIVE("directive"),
    SHEBANG("shebang"),
    COMPLETION_TAG("completionTag"),
    FILE_NAME("fileName"),
    EXTENSION("extension"),
    LANGUAGE_ID("languageId"),
    MODELINE("modeline"),
}

internal enum class HostSource(val id: String) {
    HOST_SETTING("hostSetting"),
    HOST_DEFAULT("hostDefault"),
}

internal sealed interface DocumentDialect {
    val dialect: String
    val guessed: Boolean
    val description: String
}

internal data class HostDialect(
    override val dialect: String,
    val source: HostSource,
    override val guessed: Boolean,
    override val description: String,
) : DocumentDialect

internal data class ScriptDialect(
    override val dialect: String,
    val source: ScriptSource,
    override val guessed: Boolean,
    override val description: String,
    val directive: Boolean,
    val dialects: List<String>,
) : DocumentDialect

internal fun parseDocumentDialect(result: JsonElement?): DocumentDialect {
    fun invalid(): Nothing =
        throw ShellLspException("${ServerMethods.DOCUMENT_DIALECT} answered $result, which is not a document dialect")

    val fields = result as? JsonObject ?: invalid()
    val dialect = fields.string("dialect") ?: invalid()
    val source = fields.string("source") ?: invalid()
    val guessed = fields.boolean("guessed") ?: invalid()
    val description = fields.string("description") ?: invalid()
    return when (fields.boolean("selectable")) {
        false -> HostDialect(dialect, HostSource.entries.firstOrNull { it.id == source } ?: invalid(), guessed, description)
        true -> ScriptDialect(
            dialect = dialect,
            source = ScriptSource.entries.firstOrNull { it.id == source } ?: invalid(),
            guessed = guessed,
            description = description,
            directive = fields.boolean("directive") ?: invalid(),
            dialects = fields.strings("dialects") ?: invalid(),
        )
        null -> invalid()
    }
}

private fun JsonObject.primitive(name: String): JsonPrimitive? = get(name) as? JsonPrimitive

private fun JsonObject.string(name: String): String? = primitive(name)?.takeIf(JsonPrimitive::isString)?.asString

private fun JsonObject.boolean(name: String): Boolean? = primitive(name)?.takeIf(JsonPrimitive::isBoolean)?.asBoolean

private fun JsonObject.strings(name: String): List<String>? {
    val array = get(name)?.takeIf(JsonElement::isJsonArray)?.asJsonArray ?: return null
    return array.map { element -> (element as? JsonPrimitive)?.takeIf(JsonPrimitive::isString)?.asString ?: return null }
}

internal sealed interface ShellChoice {
    data class Set(val dialect: String) : ShellChoice

    data object Remove : ShellChoice

    data object Learn : ShellChoice
}

internal data class ShellPick(val label: String, val current: Boolean, val choice: ShellChoice) {
    override fun toString(): String = if (current) "$label (current)" else label
}

internal fun shellPicks(found: ScriptDialect): List<ShellPick> = buildList {
    found.dialects.forEach { add(ShellPick(it, it == found.dialect, ShellChoice.Set(it))) }
    if (found.directive) {
        add(ShellPick("Remove the shell directive", false, ShellChoice.Remove))
    }
    add(ShellPick(LEARN_LABEL, false, ShellChoice.Learn))
}

internal fun pickTitle(found: ScriptDialect): String = when (found.source) {
    ScriptSource.OVERRIDE ->
        "The Shell setting makes this ${found.dialect}; a directive only takes effect once that setting is cleared"
    ScriptSource.SHELLCHECKRC ->
        "shell= in .shellcheckrc makes this ${found.dialect}; a directive only takes effect once that is removed"
    ScriptSource.EDITORCONFIG ->
        "shell_variant in .editorconfig makes this ${found.dialect}; a directive only takes effect once that is removed"
    ScriptSource.DEFAULT,
    ScriptSource.DIRECTIVE,
    ScriptSource.SHEBANG,
    ScriptSource.COMPLETION_TAG,
    ScriptSource.FILE_NAME,
    ScriptSource.EXTENSION,
    ScriptSource.LANGUAGE_ID,
    ScriptSource.MODELINE,
    -> "Linted as ${found.dialect}, ${found.description}. Choose the shell to record in a # shellcheck shell= directive"
}

internal fun hostExplanation(found: HostDialect): String =
    "Linted as ${found.dialect}, ${found.description}. " +
        "The file around the shell decides it: SHELL in a Makefile, the recipe's shebang or set shell in a justfile, " +
        "the writer or a /* bash */ comment in a Nix file. Change it there; a # shellcheck shell= directive cannot."
