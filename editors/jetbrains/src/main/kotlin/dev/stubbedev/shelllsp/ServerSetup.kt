package dev.stubbedev.shelllsp

import com.intellij.ide.plugins.PluginManagerCore
import com.intellij.notification.NotificationAction
import com.intellij.notification.NotificationType
import com.intellij.openapi.application.PathManager
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.service
import com.intellij.openapi.extensions.PluginId
import com.intellij.openapi.options.ShowSettingsUtil
import com.intellij.openapi.progress.ProgressIndicator
import com.intellij.openapi.progress.ProgressManager
import com.intellij.openapi.progress.Task
import com.intellij.openapi.project.Project
import com.intellij.openapi.project.ProjectManager
import com.intellij.util.EnvironmentUtil
import com.intellij.util.io.HttpRequests
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean

private const val CONNECT_TIMEOUT_MS = 30_000
private const val READ_TIMEOUT_MS = 300_000
private const val MAX_DOWNLOAD_BYTES = 256 * 1024 * 1024

@Service(Service.Level.APP)
internal class ServerSetup {
    private val storageDir = PathManager.getSystemDir().resolve(SERVER_NAME)
    private val download: ServerDownload by lazy {
        serverDownload(pluginVersion(), System.getProperty("os.name"), System.getProperty("os.arch"))
    }
    private val prompted = AtomicBoolean(false)

    fun locate(project: Project): ServerBinary? {
        val binary = try {
            findServer(lookup(), ::isExecutableFile)
        } catch (e: ShellLspException) {
            if (prompted.compareAndSet(false, true)) {
                reportSetupProblem(project, describeError(e))
            }
            return null
        }
        if (binary == null && prompted.compareAndSet(false, true)) {
            offerDownload(project)
        }
        return binary
    }

    fun restartEverywhere() {
        prompted.set(false)
        ProjectManager.getInstance().openProjects.filterNot(Project::isDisposed).forEach(::restartServers)
    }

    private fun lookup(): Lookup {
        val release = download as? ServerDownload.Release
        return Lookup(
            configuredPath = ShellLspApplicationSettings.getInstance().configuredPath,
            pathEnv = EnvironmentUtil.getValue("PATH"),
            pathSeparator = File.pathSeparatorChar,
            executableName = executableName(System.getProperty("os.name").startsWith("Windows")),
            downloaded = release?.let { storageDir.resolve(it.asset.name) },
        )
    }

    private fun offerDownload(project: Project) {
        when (val current = download) {
            is ServerDownload.Unsupported -> reportSetupProblem(
                project,
                "There is no prebuilt $SERVER_NAME for ${current.platform}. Install $SERVER_NAME and set its path in the $DISPLAY_NAME settings.",
            )
            is ServerDownload.Release -> notify(
                project,
                NotificationType.INFORMATION,
                "$SERVER_NAME was not found on PATH and no path is set. Download ${current.asset.name} from its GitHub release?",
                NotificationAction.createSimpleExpiring("Download") { install(project, current.asset) },
                openSettingsAction(project),
            )
        }
    }

    private fun install(project: Project, asset: ReleaseAsset) {
        ProgressManager.getInstance().run(object : Task.Backgroundable(project, "Downloading ${asset.name}", true) {
            override fun run(indicator: ProgressIndicator) {
                val installed = installServer(asset, storageDir) { url -> fetch(url, indicator) }
                ShellLspOutput.getInstance(project).info("Installed $installed")
            }

            override fun onSuccess() = restartEverywhere()

            override fun onThrowable(error: Throwable) {
                prompted.set(false)
                reportError(project, ShellLspException("downloading ${asset.name}", error))
            }
        })
    }

    private fun reportSetupProblem(project: Project, message: String) {
        ShellLspOutput.getInstance(project).error(message)
        notify(project, NotificationType.ERROR, message, openSettingsAction(project))
    }

    private fun openSettingsAction(project: Project) = NotificationAction.createSimpleExpiring("Open settings") {
        ShowSettingsUtil.getInstance().showSettingsDialog(project, ShellLspConfigurable::class.java)
    }

    companion object {
        fun getInstance(): ServerSetup = service()
    }
}

private fun pluginVersion(): ReleaseVersion {
    val plugin = PluginManagerCore.getPlugin(PluginId.getId(PLUGIN_ID))
        ?: throw ShellLspException("the $PLUGIN_ID plugin descriptor is not loaded")
    return ReleaseVersion.parse(plugin.version)
}

private fun fetch(url: String, indicator: ProgressIndicator): ByteArray =
    HttpRequests.request(url)
        .productNameAsUserAgent()
        .connectTimeout(CONNECT_TIMEOUT_MS)
        .readTimeout(READ_TIMEOUT_MS)
        .connect { request ->
            indicator.text2 = url
            val bytes = request.inputStream.readNBytes(MAX_DOWNLOAD_BYTES + 1)
            if (bytes.size > MAX_DOWNLOAD_BYTES) {
                throw ShellLspException("$url is larger than ${MAX_DOWNLOAD_BYTES / (1024 * 1024)} MiB; refusing to download it")
            }
            bytes
        }
