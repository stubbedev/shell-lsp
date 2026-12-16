package dev.stubbedev.shelllsp

import com.google.gson.Gson
import com.google.gson.JsonElement
import com.google.gson.JsonObject
import com.google.gson.JsonPrimitive
import com.intellij.ide.trustedProjects.TrustedProjects
import com.intellij.notification.NotificationType
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.editor.Document
import com.intellij.openapi.fileEditor.FileDocumentManager
import com.intellij.openapi.fileEditor.OpenFileDescriptor
import com.intellij.openapi.progress.ProgressIndicator
import com.intellij.openapi.progress.ProgressManager
import com.intellij.openapi.progress.Task
import com.intellij.openapi.project.Project
import com.intellij.openapi.ui.popup.JBPopupFactory
import com.intellij.openapi.vfs.VirtualFile
import com.intellij.platform.lsp.api.LspClient
import com.intellij.platform.lsp.api.customization.LspCommandsSupport
import org.eclipse.lsp4j.Command
import org.eclipse.lsp4j.Position

internal class ShellLspCommands : LspCommandsSupport() {
    override fun executeCommand(lspClient: LspClient, contextFile: VirtualFile, command: Command) {
        when (command.command) {
            ServerCommands.RUN_RECIPE, ServerCommands.RUN_BATS -> {
                if (requireTrusted(lspClient.project, "Running recipes and Bats tests")) {
                    super.executeCommand(lspClient, contextFile, command)
                }
            }
            ServerCommands.SHOW_REFERENCES -> showReferences(lspClient, command)
            else -> super.executeCommand(lspClient, contextFile, command)
        }
    }
}

internal fun requireTrusted(project: Project, what: String): Boolean {
    if (TrustedProjects.isProjectTrusted(project)) {
        return true
    }
    notify(project, NotificationType.ERROR, "$what is disabled in untrusted projects because it executes code from the project; trust the project to run them.")
    return false
}

internal fun runInBackground(project: Project, title: String, work: (ProgressIndicator) -> Unit) {
    ProgressManager.getInstance().run(object : Task.Backgroundable(project, title, true) {
        override fun run(indicator: ProgressIndicator) = work(indicator)

        override fun onThrowable(error: Throwable) = reportError(project, error)
    })
}

private data class ReferenceTarget(val file: VirtualFile, val position: Position, val label: String) {
    override fun toString(): String = label
}

private fun showReferences(client: LspClient, command: Command) {
    val project = client.project
    runInBackground(project, "Finding references") {
        val result = client.executeCommand(ServerCommands.SHOW_REFERENCES, command.arguments.orEmpty())
        val targets = parseLocations(result).map { (uri, position) ->
            val file = client.descriptor.findFileByUri(uri)
                ?: throw ShellLspException("${ServerCommands.SHOW_REFERENCES} returned $uri, which is not a file the IDE can open")
            ReferenceTarget(file, position, "${file.presentableUrl}:${position.line + 1}")
        }
        ApplicationManager.getApplication().invokeLater({
            if (targets.isEmpty()) {
                notify(project, NotificationType.INFORMATION, "No references found.")
                return@invokeLater
            }
            JBPopupFactory.getInstance()
                .createPopupChooserBuilder(targets)
                .setTitle("References")
                .setItemChosenCallback { navigate(project, it.file, it.position) }
                .createPopup()
                .showCenteredInCurrentWindow(project)
        }, project.disposed)
    }
}

private fun parseLocations(result: Any?): List<Pair<String, Position>> {
    val tree = result as? JsonElement ?: Gson().toJsonTree(result)
    fun invalid(): Nothing = throw ShellLspException("${ServerCommands.SHOW_REFERENCES} answered $tree, which is not a list of locations")
    if (!tree.isJsonArray) {
        invalid()
    }
    return tree.asJsonArray.map { element ->
        val location = element as? JsonObject ?: invalid()
        val uri = (location.get("uri") as? JsonPrimitive)?.takeIf(JsonPrimitive::isString)?.asString ?: invalid()
        val start = (location.get("range") as? JsonObject)?.get("start") as? JsonObject ?: invalid()
        val line = (start.get("line") as? JsonPrimitive)?.takeIf(JsonPrimitive::isNumber)?.asInt ?: invalid()
        val character = (start.get("character") as? JsonPrimitive)?.takeIf(JsonPrimitive::isNumber)?.asInt ?: invalid()
        uri to Position(line, character)
    }
}

internal fun offsetOf(document: Document, position: Position): Int {
    if (position.line !in 0 until document.lineCount) {
        throw ShellLspException("line ${position.line + 1} is outside the document's ${document.lineCount} lines")
    }
    val start = document.getLineStartOffset(position.line)
    return minOf(start + position.character, document.getLineEndOffset(position.line))
}

internal fun positionOf(document: Document, offset: Int): Position {
    val line = document.getLineNumber(offset)
    return Position(line, offset - document.getLineStartOffset(line))
}

private fun navigate(project: Project, file: VirtualFile, position: Position) {
    val document = FileDocumentManager.getInstance().getDocument(file)
        ?: throw ShellLspException("${file.presentableUrl} has no text document to navigate in")
    OpenFileDescriptor(project, file, offsetOf(document, position)).navigate(true)
}
