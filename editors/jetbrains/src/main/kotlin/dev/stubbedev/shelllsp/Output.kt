package dev.stubbedev.shelllsp

import com.intellij.execution.filters.TextConsoleBuilderFactory
import com.intellij.execution.ui.ConsoleView
import com.intellij.execution.ui.ConsoleViewContentType
import com.intellij.notification.NotificationAction
import com.intellij.notification.NotificationGroupManager
import com.intellij.notification.NotificationType
import com.intellij.openapi.Disposable
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.application.ModalityState
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.service
import com.intellij.openapi.project.DumbAware
import com.intellij.openapi.project.Project
import com.intellij.openapi.util.Disposer
import com.intellij.openapi.util.text.StringUtil
import com.intellij.openapi.wm.ToolWindow
import com.intellij.openapi.wm.ToolWindowFactory
import com.intellij.openapi.wm.ToolWindowManager
import com.intellij.ui.content.ContentFactory

@Service(Service.Level.PROJECT)
internal class ShellLspOutput(private val project: Project) : Disposable {
    private val console: ConsoleView by lazy {
        TextConsoleBuilderFactory.getInstance().createBuilder(project).console.also { Disposer.register(this, it) }
    }

    fun info(text: String) = print("$text\n", ConsoleViewContentType.NORMAL_OUTPUT)

    fun error(text: String) = print("$text\n", ConsoleViewContentType.ERROR_OUTPUT)

    fun serverLog(text: String) = print(text, ConsoleViewContentType.LOG_INFO_OUTPUT)

    fun show() {
        onEdt {
            val window = ToolWindowManager.getInstance(project).getToolWindow(TOOL_WINDOW_ID)
                ?: throw IllegalStateException("the $TOOL_WINDOW_ID tool window is not registered")
            window.show()
        }
    }

    fun consoleComponent() = console.component

    private fun print(text: String, type: ConsoleViewContentType) {
        onEdt { console.print(text, type) }
    }

    private fun onEdt(action: () -> Unit) {
        ApplicationManager.getApplication().invokeLater({ action() }, ModalityState.any(), project.disposed)
    }

    override fun dispose() = Unit

    companion object {
        fun getInstance(project: Project): ShellLspOutput = project.service()
    }
}

internal class ShellLspOutputToolWindowFactory : ToolWindowFactory, DumbAware {
    override fun createToolWindowContent(project: Project, toolWindow: ToolWindow) {
        val content = ContentFactory.getInstance().createContent(ShellLspOutput.getInstance(project).consoleComponent(), "", false)
        toolWindow.contentManager.addContent(content)
    }
}

internal fun describeError(error: Throwable): String {
    val messages = generateSequence(error) { it.cause }
        .mapNotNull { it.message?.takeIf(String::isNotBlank) }
        .distinct()
        .toList()
    return messages.joinToString(": ").ifEmpty { error.javaClass.name }
}

internal fun notify(project: Project?, type: NotificationType, message: String, vararg actions: NotificationAction) {
    val notification = NotificationGroupManager.getInstance()
        .getNotificationGroup(NOTIFICATION_GROUP)
        .createNotification(DISPLAY_NAME, StringUtil.escapeXmlEntities(message), type)
    actions.forEach(notification::addAction)
    notification.notify(project)
}

internal fun reportError(project: Project, error: Throwable) {
    val message = describeError(error)
    ShellLspOutput.getInstance(project).error(message)
    notify(
        project,
        NotificationType.ERROR,
        message,
        NotificationAction.createSimple("Show output") { ShellLspOutput.getInstance(project).show() },
    )
}
