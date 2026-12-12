package dev.stubbedev.shelllsp

import com.intellij.ide.BrowserUtil
import com.intellij.notification.BrowseNotificationAction
import com.intellij.notification.NotificationType
import com.intellij.openapi.actionSystem.ActionUpdateThread
import com.intellij.openapi.actionSystem.AnActionEvent
import com.intellij.openapi.actionSystem.CommonDataKeys
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.editor.Editor
import com.intellij.openapi.project.DumbAwareAction
import com.intellij.openapi.project.Project
import com.intellij.openapi.ui.popup.JBPopupFactory
import com.intellij.openapi.vfs.VirtualFile
import com.intellij.platform.lsp.api.LspServer

internal class RestartServerAction : DumbAwareAction() {
    override fun getActionUpdateThread() = ActionUpdateThread.BGT

    override fun update(e: AnActionEvent) {
        e.presentation.isEnabledAndVisible = e.project != null
    }

    override fun actionPerformed(e: AnActionEvent) {
        val project = e.project ?: return
        restartServers(project)
    }
}

internal class ShowOutputAction : DumbAwareAction() {
    override fun getActionUpdateThread() = ActionUpdateThread.BGT

    override fun update(e: AnActionEvent) {
        e.presentation.isEnabledAndVisible = e.project != null
    }

    override fun actionPerformed(e: AnActionEvent) {
        val project = e.project ?: return
        ShellLspOutput.getInstance(project).show()
    }
}

internal class ServedTarget(
    val project: Project,
    val file: VirtualFile,
    val language: ServedLanguage,
    val server: LspServer,
    val editor: Editor?,
)

internal abstract class ServedFileAction : DumbAwareAction() {
    override fun getActionUpdateThread() = ActionUpdateThread.BGT

    override fun update(e: AnActionEvent) {
        e.presentation.isEnabledAndVisible = target(e)?.let(::accepts) == true
    }

    override fun actionPerformed(e: AnActionEvent) {
        val target = target(e) ?: return
        perform(target)
    }

    protected open fun accepts(target: ServedTarget): Boolean = true

    protected abstract fun perform(target: ServedTarget)

    private fun target(e: AnActionEvent): ServedTarget? {
        val project = e.project ?: return null
        val file = e.getData(CommonDataKeys.VIRTUAL_FILE) ?: return null
        val language = servedLanguage(file) ?: return null
        val server = runningServer(project, file) ?: return null
        return ServedTarget(project, file, language, server, e.getData(CommonDataKeys.EDITOR))
    }
}

internal class FixAllAction : ServedFileAction() {
    override fun perform(target: ServedTarget) {
        val uri = target.server.getDocumentIdentifier(target.file).uri
        runInBackground(target.project, "Fixing auto-fixable problems in ${target.file.name}") {
            target.server.executeCommand(ServerCommands.FIX_ALL, listOf(uri))
        }
    }
}

internal class RunBatsAction : ServedFileAction() {
    override fun accepts(target: ServedTarget): Boolean =
        target.language == ServedLanguage.BATS || target.language == ServedLanguage.SHELLSCRIPT

    override fun perform(target: ServedTarget) {
        if (!requireTrusted(target.project, "Running Bats tests")) {
            return
        }
        val uri = target.server.getDocumentIdentifier(target.file).uri
        runInBackground(target.project, "Running bats ${target.file.name}") {
            target.server.executeCommand(ServerCommands.RUN_BATS, listOf(mapOf("uri" to uri)), BATS_TIMEOUT_MS)
        }
    }
}

internal class ChooseShellAction : ServedFileAction() {
    override fun perform(target: ServedTarget) {
        val textDocument = target.server.getDocumentIdentifier(target.file)
        val position = target.editor?.let { positionOf(it.document, it.caretModel.offset) }
        runInBackground(target.project, "Asking which shell ${target.file.name} is linted as") {
            val found = parseDocumentDialect(
                target.server.request(ServerMethods.DOCUMENT_DIALECT, REQUEST_TIMEOUT_MS) {
                    it.documentDialect(DocumentDialectParams(textDocument, position))
                },
            )
            ApplicationManager.getApplication().invokeLater({ present(target, found) }, target.project.disposed)
        }
    }

    private fun present(target: ServedTarget, found: DocumentDialect) {
        when (found) {
            is HostDialect -> notify(
                target.project,
                NotificationType.INFORMATION,
                hostExplanation(found),
                BrowseNotificationAction(LEARN_LABEL, HOST_SHELL_DOCS_URL),
            )
            is ScriptDialect -> {
                val popup = JBPopupFactory.getInstance()
                    .createPopupChooserBuilder(shellPicks(found))
                    .setTitle(pickTitle(found))
                    .setItemChosenCallback { choose(target, it.choice) }
                    .createPopup()
                val editor = target.editor
                if (editor != null) popup.showInBestPositionFor(editor) else popup.showCenteredInCurrentWindow(target.project)
            }
        }
    }

    private fun choose(target: ServedTarget, choice: ShellChoice) {
        when (choice) {
            is ShellChoice.Set -> setDialect(target, choice.dialect)
            ShellChoice.Remove -> setDialect(target, null)
            ShellChoice.Learn -> BrowserUtil.browse(DIALECT_DOCS_URL)
        }
    }

    private fun setDialect(target: ServedTarget, dialect: String?) {
        val textDocument = target.server.getDocumentIdentifier(target.file)
        runInBackground(target.project, "Writing the shell directive") {
            val edit = target.server.request(ServerMethods.SET_DIALECT, REQUEST_TIMEOUT_MS) {
                it.setDialect(SetDialectParams(textDocument, dialect))
            }
            if (edit != null && !edit.isJsonNull) {
                target.server.executeCommand(ServerCommands.APPLY_EDIT, listOf(edit))
            }
        }
    }
}
