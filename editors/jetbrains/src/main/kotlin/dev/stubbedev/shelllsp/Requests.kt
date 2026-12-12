package dev.stubbedev.shelllsp

import com.google.gson.JsonElement
import com.intellij.openapi.project.Project
import com.intellij.openapi.vfs.VirtualFile
import com.intellij.platform.lsp.api.LspServer
import com.intellij.platform.lsp.api.LspServerManager
import com.intellij.platform.lsp.api.LspServerState
import org.eclipse.lsp4j.DidChangeConfigurationParams
import org.eclipse.lsp4j.ExecuteCommandParams
import org.eclipse.lsp4j.Position
import org.eclipse.lsp4j.TextDocumentIdentifier
import org.eclipse.lsp4j.jsonrpc.ResponseErrorException
import org.eclipse.lsp4j.jsonrpc.services.JsonRequest
import org.eclipse.lsp4j.services.LanguageServer
import java.util.concurrent.CompletableFuture
import java.util.concurrent.CompletionException

internal data class DocumentDialectParams(val textDocument: TextDocumentIdentifier, val position: Position?)

internal data class SetDialectParams(val textDocument: TextDocumentIdentifier, val dialect: String?)

internal interface ShellLspLanguageServer : LanguageServer {
    @JsonRequest(ServerMethods.DOCUMENT_DIALECT)
    fun documentDialect(params: DocumentDialectParams): CompletableFuture<JsonElement?>

    @JsonRequest(ServerMethods.SET_DIALECT)
    fun setDialect(params: SetDialectParams): CompletableFuture<JsonElement?>
}

internal const val REQUEST_TIMEOUT_MS = 30_000
internal const val BATS_TIMEOUT_MS = 31 * 60 * 1000

private class Reply<T>(val value: T?, val error: Throwable?)

internal fun <T> LspServer.request(what: String, timeoutMs: Int, send: (ShellLspLanguageServer) -> CompletableFuture<T>): T? {
    val reply = sendRequestSync(timeoutMs) { server ->
        send(server as ShellLspLanguageServer).handle { value, error -> Reply(value, error) }
    } ?: throw ShellLspException("$what: the server did not answer within ${timeoutMs / 1000} seconds or stopped")
    val error = reply.error ?: return reply.value
    val cause = (error as? CompletionException)?.cause ?: error
    val message = (cause as? ResponseErrorException)?.responseError?.message ?: describeError(cause)
    throw ShellLspException("$what: $message", cause)
}

internal fun LspServer.executeCommand(command: String, arguments: List<Any>, timeoutMs: Int = REQUEST_TIMEOUT_MS): Any? =
    request(command, timeoutMs) { it.workspaceService.executeCommand(ExecuteCommandParams(command, arguments)) }

internal fun serversOf(project: Project): Collection<LspServer> =
    LspServerManager.getInstance(project).getServersForProvider(ShellLspServerSupportProvider::class.java)

internal fun runningServer(project: Project, file: VirtualFile): LspServer? =
    serversOf(project).firstOrNull { it.state == LspServerState.Running && it.descriptor.isSupportedFile(file) }

internal fun restartServers(project: Project) {
    LspServerManager.getInstance(project).stopAndRestartIfNeeded(ShellLspServerSupportProvider::class.java)
}

internal fun announceConfigurationChange(project: Project) {
    serversOf(project).filter { it.state == LspServerState.Running }.forEach { server ->
        server.sendNotification { it.workspaceService.didChangeConfiguration(DidChangeConfigurationParams(emptyMap<String, Any>())) }
    }
}
