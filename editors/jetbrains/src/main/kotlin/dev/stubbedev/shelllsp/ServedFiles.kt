package dev.stubbedev.shelllsp

internal object ServedFiles {
    private val whitespace = Regex("\\s+")

    private fun ServedLanguage.matches(name: String): Boolean =
        excludedSuffixes.none(name::endsWith) &&
            (name in fileNames || extensions.any(name::endsWith) || prefixes.any(name::startsWith))

    fun byName(fileName: String): ServedLanguage? = ServedLanguage.entries.firstOrNull { it.matches(fileName) }

    fun byShebang(firstLine: String): ServedLanguage? {
        if (!firstLine.startsWith("#!")) {
            return null
        }
        val words = firstLine.substring(2).trim().split(whitespace).filter(String::isNotEmpty)
        val interpreter = words.firstOrNull()?.substringAfterLast('/') ?: return null
        val program = if (interpreter == "env") {
            words.drop(1).firstOrNull { !it.startsWith("-") && '=' !in it }?.substringAfterLast('/')
        } else {
            interpreter
        } ?: return null
        return ServedLanguage.entries.firstOrNull { program in it.interpreters }
    }

    fun of(fileName: String, firstLine: () -> String?): ServedLanguage? {
        byName(fileName)?.let { return it }
        if ('.' in fileName) {
            return null
        }
        return firstLine()?.let(::byShebang)
    }
}
