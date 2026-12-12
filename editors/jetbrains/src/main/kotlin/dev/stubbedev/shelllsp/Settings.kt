package dev.stubbedev.shelllsp

import com.intellij.openapi.components.BaseState
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.SimplePersistentStateComponent
import com.intellij.openapi.components.State
import com.intellij.openapi.components.Storage
import com.intellij.openapi.components.service
import com.intellij.openapi.project.Project

internal class ApplicationSettingsState : BaseState() {
    var path by string()
}

@Service(Service.Level.APP)
@State(name = "ShellLspApplicationSettings", storages = [Storage("shell-lsp.xml")])
internal class ShellLspApplicationSettings : SimplePersistentStateComponent<ApplicationSettingsState>(ApplicationSettingsState()) {
    val configuredPath: String
        get() = state.path.orEmpty()

    companion object {
        fun getInstance(): ShellLspApplicationSettings = service()
    }
}

internal class ProjectSettingsState : BaseState() {
    var dialect by enum(DialectSetting.DETECT)
    var lintEnable by property(true)
    var lintProfile by enum(LintProfile.RECOMMENDED)
    var lintExclude by list<String>()
    var lintOptional by list<String>()
    var formatEnable by property(true)
    var formatIndent by string()
    var formatBinaryNextLine by enum(Toggle.DEFAULT)
    var formatSwitchCaseIndent by enum(Toggle.DEFAULT)
    var formatSpaceRedirects by enum(Toggle.DEFAULT)
    var formatFunctionNextLine by enum(Toggle.DEFAULT)
    var formatSimplify by enum(Toggle.DEFAULT)
    var formatMinify by enum(Toggle.DEFAULT)
    var nixEvaluate by property(false)
}

@Service(Service.Level.PROJECT)
@State(name = "ShellLspProjectSettings", storages = [Storage("shell-lsp.xml")])
internal class ShellLspProjectSettings : SimplePersistentStateComponent<ProjectSettingsState>(ProjectSettingsState()) {
    fun options(): ServerOptions {
        val current = state
        val indent = when (val parsed = parseIndent(current.formatIndent.orEmpty())) {
            is IndentInput.Valid -> parsed.indent
            is IndentInput.Invalid -> throw ShellLspException("the stored $DISPLAY_NAME format indent is invalid: ${parsed.problem}")
        }
        return ServerOptions(
            dialect = current.dialect,
            lintEnable = current.lintEnable,
            lintProfile = current.lintProfile,
            lintExclude = current.lintExclude.toList(),
            lintOptional = current.lintOptional.toList(),
            formatEnable = current.formatEnable,
            formatStyle = FormatStyle(
                indent = indent,
                binaryNextLine = current.formatBinaryNextLine,
                switchCaseIndent = current.formatSwitchCaseIndent,
                spaceRedirects = current.formatSpaceRedirects,
                functionNextLine = current.formatFunctionNextLine,
                simplify = current.formatSimplify,
                minify = current.formatMinify,
            ),
            nixEvaluate = current.nixEvaluate,
        )
    }

    companion object {
        fun getInstance(project: Project): ShellLspProjectSettings = project.service()
    }
}
