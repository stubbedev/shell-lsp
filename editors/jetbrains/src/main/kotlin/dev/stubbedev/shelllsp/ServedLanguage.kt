package dev.stubbedev.shelllsp

internal enum class ServedLanguage(val languageId: String) {
    MAKEFILE("makefile"),
    JUSTFILE("just"),
    NIX("nix"),
    DOCKERFILE("dockerfile"),
    HCL("hcl"),
    BATS("bats"),
    SHELL("shellscript"),
}

internal object ServedFiles {
    private class Rule(
        val language: ServedLanguage,
        val names: Set<String> = emptySet(),
        val suffixes: List<String> = emptyList(),
        val prefixes: List<String> = emptyList(),
        val excludedSuffixes: List<String> = emptyList(),
    ) {
        fun matches(name: String): Boolean =
            excludedSuffixes.none(name::endsWith) &&
                (name in names || suffixes.any(name::endsWith) || prefixes.any(name::startsWith))
    }

    private val rules = listOf(
        Rule(ServedLanguage.MAKEFILE, names = setOf("Makefile", "makefile", "GNUmakefile"), suffixes = listOf(".mk", ".mak")),
        Rule(ServedLanguage.JUSTFILE, names = setOf("justfile", "Justfile", "JUSTFILE", ".justfile"), suffixes = listOf(".just")),
        Rule(ServedLanguage.NIX, suffixes = listOf(".nix")),
        Rule(
            ServedLanguage.DOCKERFILE,
            names = setOf("Dockerfile", "Containerfile"),
            suffixes = listOf(".Dockerfile", ".dockerfile", ".Containerfile"),
            prefixes = listOf("Dockerfile.", "Containerfile."),
            excludedSuffixes = listOf(".dockerignore"),
        ),
        Rule(ServedLanguage.HCL, suffixes = listOf(".hcl")),
        Rule(ServedLanguage.BATS, suffixes = listOf(".bats")),
        Rule(
            ServedLanguage.SHELL,
            names = setOf(
                ".bashrc", ".bash_profile", ".bash_login", ".bash_logout", ".bash_aliases", ".profile",
                ".zshrc", ".zprofile", ".zshenv", ".zlogin", ".zlogout", ".kshrc", ".mkshrc", ".envrc",
            ),
            suffixes = listOf(".bash", ".zsh", ".zsh-theme", ".dash", ".sh", ".ksh"),
            prefixes = listOf(".bash"),
        ),
    )

    private val shellInterpreters = setOf("sh", "bash", "zsh", "ksh", "ksh88", "ksh93", "mksh", "oksh", "dash", "ash", "busybox")
    private val whitespace = Regex("\\s+")

    fun byName(fileName: String): ServedLanguage? = rules.firstOrNull { it.matches(fileName) }?.language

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
        }
        return when (program) {
            "bats" -> ServedLanguage.BATS
            in shellInterpreters -> ServedLanguage.SHELL
            else -> null
        }
    }

    fun of(fileName: String, firstLine: () -> String?): ServedLanguage? {
        byName(fileName)?.let { return it }
        if ('.' in fileName) {
            return null
        }
        return firstLine()?.let(::byShebang)
    }
}
