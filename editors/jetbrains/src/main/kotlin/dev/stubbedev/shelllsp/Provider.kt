package dev.stubbedev.shelllsp

import com.intellij.openapi.project.Project
import com.intellij.openapi.util.IconLoader
import com.intellij.openapi.vfs.VirtualFile
import com.intellij.platform.lsp.api.LspServer
import com.intellij.platform.lsp.api.LspServerSupportProvider
import com.intellij.platform.lsp.api.lsWidget.LspServerWidgetItem
import javax.swing.Icon

internal object ShellLspIcons {
    val server: Icon = IconLoader.getIcon("/icons/shellLsp.svg", ShellLspIcons::class.java)
}

internal class ShellLspServerSupportProvider : LspServerSupportProvider {
    override fun fileOpened(project: Project, file: VirtualFile, serverStarter: LspServerSupportProvider.LspServerStarter) {
        if (servedLanguage(file) == null) {
            return
        }
        val binary = ServerSetup.getInstance().locate(project) ?: return
        serverStarter.ensureServerStarted(ShellLspServerDescriptor(project, binary))
    }

    override fun createLspServerWidgetItem(lspServer: LspServer, currentFile: VirtualFile?): LspServerWidgetItem =
        LspServerWidgetItem(lspServer, currentFile, ShellLspIcons.server, ShellLspConfigurable::class.java)
}
