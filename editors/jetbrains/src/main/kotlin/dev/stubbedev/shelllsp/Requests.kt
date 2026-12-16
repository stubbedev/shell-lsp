package dev.stubbedev.shelllsp

import com.google.gson.JsonElement
import com.intellij.openapi.project.Project
import com.intellij.openapi.vfs.VirtualFile
import com.intellij.platform.lsp.api.LspClient
import com.intellij.platform.lsp.api.LspClientManager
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

internal fun <T> LspClient.request(what: String, timeoutMs: Int, send: (ShellLspLanguageServer) -> CompletableFuture<T>): T? {
    val reply = sendRequestSync(timeoutMs) { server ->
        send(server as ShellLspLanguageServer).handle { value, error -> Reply(value, error) }
    } ?: throw ShellLspException("$what: the server did not answer within ${timeoutMs / 1000} seconds or stopped")
    val error = reply.error ?: return reply.value
    val cause = (error as? CompletionException)?.cause ?: error
    val message = (cause as? ResponseErrorException)?.responseError?.message ?: describeError(cause)
    throw ShellLspException("$what: $message", cause)
}

internal fun LspClient.executeCommand(command: String, arguments: List<Any>, timeoutMs: Int = REQUEST_TIMEOUT_MS): Any? =
    request(command, timeoutMs) { it.workspaceService.executeCommand(ExecuteCommandParams(command, arguments)) }

internal fun clientsOf(project: Project): Collection<LspClient> =
    LspClientManager.getInstance(project).getClients(ShellLspIntegrationProvider::class.java)

internal fun runningClient(project: Project, file: VirtualFile): LspClient? =
    clientsOf(project).firstOrNull { it.state == LspServerState.Running && it.descriptor.isSupportedFile(file) }

internal fun restartServers(project: Project) {
    LspClientManager.getInstance(project).stopAndRestartClientsIfNeeded(ShellLspIntegrationProvider::class.java)
}

internal fun announceConfigurationChange(project: Project) {
    clientsOf(project).filter { it.state == LspServerState.Running }.forEach { client ->
        client.sendNotification { it.workspaceService.didChangeConfiguration(DidChangeConfigurationParams(emptyMap<String, Any>())) }
    }
}
