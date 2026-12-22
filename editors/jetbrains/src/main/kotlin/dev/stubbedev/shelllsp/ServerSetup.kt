package dev.stubbedev.shelllsp

import com.intellij.notification.NotificationAction
import com.intellij.notification.NotificationType
import com.intellij.openapi.application.PathManager
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.service
import com.intellij.openapi.options.ShowSettingsUtil
import com.intellij.openapi.project.Project
import com.intellij.openapi.project.ProjectManager
import com.intellij.util.EnvironmentUtil
import java.io.File
import java.nio.file.Path
import java.util.concurrent.atomic.AtomicBoolean

private const val BUNDLED_SERVERS = "/server"

@Service(Service.Level.APP)
internal class ServerSetup {
    private val bundled: Path? by lazy { installBundled(PathManager.getSystemDir().resolve(SERVER_NAME)) }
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
            reportSetupProblem(
                project,
                "This build of the plugin has no $SERVER_NAME for ${platformName()}. Install $SERVER_NAME and set its path in the $DISPLAY_NAME settings.",
            )
        }
        return binary
    }

    fun restartEverywhere() {
        prompted.set(false)
        ProjectManager.getInstance().openProjects.filterNot(Project::isDisposed).forEach(::restartServers)
    }

    private fun lookup() = Lookup(
        configuredPath = ShellLspApplicationSettings.getInstance().configuredPath,
        pathEnv = EnvironmentUtil.getValue("PATH"),
        pathSeparator = File.pathSeparatorChar,
        executableName = executableName(System.getProperty("os.name").startsWith("Windows")),
        bundled = { bundled },
    )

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

private fun platformName(): String = "${System.getProperty("os.name")}-${System.getProperty("os.arch")}"

private fun installBundled(dir: Path): Path? {
    val name = releaseBinary(ReleaseVersion.parse(PLUGIN_VERSION), System.getProperty("os.name"), System.getProperty("os.arch"))
        ?: return null
    val binary = ServerSetup::class.java.getResourceAsStream("$BUNDLED_SERVERS/$name")?.use { it.readAllBytes() } ?: return null
    return installServer(name, binary, dir)
}
