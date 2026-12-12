package dev.stubbedev.shelllsp

internal const val DISPLAY_NAME = "Shell LSP"
internal const val PLUGIN_ID = "dev.stubbedev.shell-lsp"
internal const val REPOSITORY = "https://github.com/stubbedev/shell-lsp"
internal const val SERVER_NAME = "shell-lsp"
internal const val SETTINGS_SECTION = "shellLsp"
internal const val NOTIFICATION_GROUP = "Shell LSP"
internal const val TOOL_WINDOW_ID = "Shell LSP"

internal object ServerCommands {
    const val FIX_ALL = "shellLsp.fixAll"
    const val APPLY_EDIT = "shellLsp.applyEdit"
    const val SHOW_REFERENCES = "shellLsp.showReferences"
    const val RUN_BATS = "shellLsp.runBats"
    const val RUN_RECIPE = "shellLsp.runRecipe"
}

internal object ServerMethods {
    const val DOCUMENT_DIALECT = "shellLsp/documentDialect"
    const val SET_DIALECT = "shellLsp/setDialect"
}

internal class ShellLspException(message: String, cause: Throwable? = null) : Exception(message, cause)
