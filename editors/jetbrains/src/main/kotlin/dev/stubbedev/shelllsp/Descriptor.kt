package dev.stubbedev.shelllsp

import com.intellij.execution.configurations.GeneralCommandLine
import com.intellij.execution.process.BaseProcessHandler
import com.intellij.execution.process.ProcessEvent
import com.intellij.execution.process.ProcessListener
import com.intellij.execution.process.ProcessOutputTypes
import com.intellij.openapi.application.ReadAction
import com.intellij.openapi.project.Project
import com.intellij.openapi.util.Key
import com.intellij.openapi.vfs.VirtualFile
import com.intellij.platform.lsp.api.Lsp4jClient
import com.intellij.platform.lsp.api.LspServerNotificationsHandler
import com.intellij.platform.lsp.api.ProjectWideLspClientDescriptor
import com.intellij.platform.lsp.api.customization.LspCommandsCustomizer
import com.intellij.platform.lsp.api.customization.LspCustomization
import org.eclipse.lsp4j.ConfigurationItem
import org.eclipse.lsp4j.MessageParams
import org.eclipse.lsp4j.services.LanguageServer
import java.util.concurrent.CompletableFuture

internal class ShellLspClientDescriptor(project: Project, private val binary: ServerBinary) :
    ProjectWideLspClientDescriptor(project, DISPLAY_NAME) {
    private val output = ShellLspOutput.getInstance(project)

    override fun isSupportedFile(file: VirtualFile): Boolean = servedLanguage(file) != null

    override fun getLanguageId(file: VirtualFile): String =
        servedLanguage(file)?.languageId ?: throw IllegalStateException("$DISPLAY_NAME does not serve ${file.path}")

    override fun createCommandLine(): GeneralCommandLine {
        output.info("Starting ${binary.path}, found via ${binary.source.label}")
        return GeneralCommandLine(binary.path.toString()).withWorkDirectory(project.basePath)
    }

    override fun startServerProcess(): BaseProcessHandler<*> = super.startServerProcess().also { handler ->
        handler.addProcessListener(object : ProcessListener {
            override fun onTextAvailable(event: ProcessEvent, outputType: Key<*>) {
                if (outputType == ProcessOutputTypes.STDERR) {
                    output.serverLog(event.text)
                }
            }

            override fun processTerminated(event: ProcessEvent) {
                output.info("${binary.path} exited with code ${event.exitCode}")
            }
        })
    }

    override fun createInitializationOptions(): Any = settings()

    override fun getWorkspaceConfiguration(item: ConfigurationItem): Any? =
        if (item.section == SETTINGS_SECTION) settings() else null

    override fun createLsp4jClient(handler: LspServerNotificationsHandler): Lsp4jClient =
        ShellLspClient(LoggingNotificationsHandler(handler, output))

    override val lsp4jServerClass: Class<out LanguageServer> = ShellLspLanguageServer::class.java

    override val lspCustomization: LspCustomization = object : LspCustomization() {
        override val commandsCustomizer: LspCommandsCustomizer = ShellLspCommands()
    }

    private fun settings(): Map<String, Any> = ShellLspProjectSettings.getInstance(project).options().toSettings()
}

private class ShellLspClient(handler: LspServerNotificationsHandler) : Lsp4jClient(handler)

private class LoggingNotificationsHandler(
    private val delegate: LspServerNotificationsHandler,
    private val output: ShellLspOutput,
) : LspServerNotificationsHandler by delegate {
    override fun logMessage(params: MessageParams) {
        output.info("[${params.type}] ${params.message}")
        delegate.logMessage(params)
    }

    override fun showMessage(params: MessageParams) {
        output.info("[${params.type}] ${params.message}")
        delegate.showMessage(params)
    }

    override fun refreshDiagnostics(): CompletableFuture<Void> =
        ReadAction.computeBlocking<CompletableFuture<Void>, Throwable> { delegate.refreshDiagnostics() }
}
