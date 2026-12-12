package dev.stubbedev.shelllsp

internal enum class DialectSetting(val id: String?, val label: String) {
    DETECT(null, "Detect per file"),
    BASH("bash", "bash"),
    ZSH("zsh", "zsh"),
    SH("sh", "POSIX sh"),
    DASH("dash", "dash"),
    KSH("ksh", "KornShell"),
    BUSYBOX("busybox", "BusyBox ash"),
}

internal enum class LintProfile(val id: String, val label: String) {
    RECOMMENDED("recommended", "Recommended: every check that is on by default"),
    MINIMAL("minimal", "Minimal: errors, warnings and checks that point at real bugs"),
    STRICT("strict", "Strict: every check, including the optional ones"),
}

internal enum class Toggle(val value: Boolean?, val label: String) {
    DEFAULT(null, "Default (.editorconfig)"),
    ON(true, "On"),
    OFF(false, "Off"),
}

internal data class FormatStyle(
    val indent: Int?,
    val binaryNextLine: Toggle,
    val switchCaseIndent: Toggle,
    val spaceRedirects: Toggle,
    val functionNextLine: Toggle,
    val simplify: Toggle,
    val minify: Toggle,
)

internal data class ServerOptions(
    val dialect: DialectSetting,
    val lintEnable: Boolean,
    val lintProfile: LintProfile,
    val lintExclude: List<String>,
    val lintOptional: List<String>,
    val formatEnable: Boolean,
    val formatStyle: FormatStyle,
    val nixEvaluate: Boolean,
) {
    fun toSettings(): Map<String, Any> = buildMap {
        dialect.id?.let { put("dialect", it) }
        put(
            "lint",
            mapOf(
                "enable" to lintEnable,
                "profile" to lintProfile.id,
                "exclude" to lintExclude,
                "optional" to lintOptional,
            ),
        )
        put("format", formatSettings())
        put("nix", mapOf("evaluate" to nixEvaluate))
    }

    private fun formatSettings(): Map<String, Any> = buildMap {
        put("enable", formatEnable)
        formatStyle.indent?.let { put("indent", it) }
        listOf(
            "binaryNextLine" to formatStyle.binaryNextLine,
            "switchCaseIndent" to formatStyle.switchCaseIndent,
            "spaceRedirects" to formatStyle.spaceRedirects,
            "functionNextLine" to formatStyle.functionNextLine,
            "simplify" to formatStyle.simplify,
            "minify" to formatStyle.minify,
        ).forEach { (key, toggle) -> toggle.value?.let { put(key, it) } }
    }
}

private val listSeparators = Regex("[\\s,]+")

internal fun splitList(text: String): List<String> = text.split(listSeparators).filter(String::isNotEmpty)

internal sealed interface IndentInput {
    data class Valid(val indent: Int?) : IndentInput

    data class Invalid(val problem: String) : IndentInput
}

internal fun parseIndent(text: String): IndentInput {
    val trimmed = text.trim()
    if (trimmed.isEmpty()) {
        return IndentInput.Valid(null)
    }
    val value = trimmed.toIntOrNull()
        ?: return IndentInput.Invalid("Indent must be a whole number of spaces, 0 for tabs, or empty for the editor setting; got \"$trimmed\"")
    if (value < 0) {
        return IndentInput.Invalid("Indent cannot be negative; got $value")
    }
    return IndentInput.Valid(value)
}
