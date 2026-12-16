package dev.stubbedev.shelllsp

import com.intellij.openapi.project.Project
import com.intellij.openapi.util.IconLoader
import com.intellij.openapi.vfs.VirtualFile
import com.intellij.platform.lsp.api.LspClient
import com.intellij.platform.lsp.api.LspIntegrationProvider
import com.intellij.platform.lsp.api.lsWidget.LspClientWidgetItem
import javax.swing.Icon

internal object ShellLspIcons {
    val server: Icon = IconLoader.getIcon("/icons/shellLsp.svg", ShellLspIcons::class.java)
}

internal class ShellLspIntegrationProvider : LspIntegrationProvider {
    override fun fileOpened(project: Project, file: VirtualFile, clientStarter: LspIntegrationProvider.LspClientStarter) {
        if (servedLanguage(file) == null) {
            return
        }
        val binary = ServerSetup.getInstance().locate(project) ?: return
        clientStarter.ensureClientStarted(ShellLspClientDescriptor(project, binary))
    }

    override fun createWidgetItem(lspClient: LspClient, currentFile: VirtualFile?): LspClientWidgetItem =
        LspClientWidgetItem(lspClient, currentFile, ShellLspIcons.server, ShellLspConfigurable::class.java)
}
