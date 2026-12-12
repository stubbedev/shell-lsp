package dev.stubbedev.shelllsp

import com.intellij.openapi.fileChooser.FileChooserDescriptorFactory
import com.intellij.openapi.options.BoundSearchableConfigurable
import com.intellij.openapi.project.Project
import com.intellij.openapi.ui.DialogPanel
import com.intellij.ui.SimpleListCellRenderer
import com.intellij.ui.dsl.builder.AlignX
import com.intellij.ui.dsl.builder.Panel
import com.intellij.ui.dsl.builder.bindItem
import com.intellij.ui.dsl.builder.bindSelected
import com.intellij.ui.dsl.builder.bindText
import com.intellij.ui.dsl.builder.panel
import javax.swing.ListCellRenderer
import kotlin.reflect.KMutableProperty0

internal class ShellLspConfigurable(private val project: Project) :
    BoundSearchableConfigurable(DISPLAY_NAME, "dev.stubbedev.shelllsp") {
    private val application = ShellLspApplicationSettings.getInstance()
    private val projectSettings = ShellLspProjectSettings.getInstance(project)

    override fun createPanel(): DialogPanel {
        val app = application.state
        val state = projectSettings.state
        return panel {
            group("Server") {
                row("Path:") {
                    textFieldWithBrowseButton(FileChooserDescriptorFactory.singleFile().withTitle("Choose the $SERVER_NAME Binary"), project)
                        .bindText({ app.path.orEmpty() }, { app.path = it.trim().ifEmpty { null } })
                        .align(AlignX.FILL)
                        .validationOnApply { field -> pathProblem(field.text.trim())?.let { error(it) } }
                        .comment(
                            "Absolute path of the $SERVER_NAME binary, for every project. When empty, $SERVER_NAME is looked up on PATH, " +
                                "then among the binaries this plugin downloaded.",
                        )
                }
                row("Shell:") {
                    comboBox(DialectSetting.entries, labelRenderer(DialectSetting::label))
                        .bindItem({ state.dialect }, { state.dialect = requireNotNull(it) })
                        .comment("Force bash, zsh, sh, dash, ksh or busybox for every document; detected per file when unset.")
                }
            }
            group("Lint") {
                row {
                    checkBox("Report lint findings alongside syntax errors").bindSelected(state::lintEnable)
                }
                row("Profile:") {
                    comboBox(LintProfile.entries, labelRenderer(LintProfile::label))
                        .bindItem({ state.lintProfile }, { state.lintProfile = requireNotNull(it) })
                        .comment("Exclusions, optional checks and # shellcheck directives still apply on top.")
                }
                row("Exclude:") {
                    textField()
                        .bindText({ state.lintExclude.joinToString(", ") }, { state.lintExclude = splitList(it).toMutableList() })
                        .align(AlignX.FILL)
                        .comment("Codes to suppress, as SC2034 or 2034, separated by commas or spaces.")
                }
                row("Optional checks:") {
                    textField()
                        .bindText({ state.lintOptional.joinToString(", ") }, { state.lintOptional = splitList(it).toMutableList() })
                        .align(AlignX.FILL)
                        .comment("Opt-in checks to enable by name, such as require-variable-braces, or all.")
                }
            }
            group("Format") {
                row {
                    checkBox("Answer formatting requests").bindSelected(state::formatEnable)
                }
                row("Indent:") {
                    textField()
                        .bindText({ state.formatIndent.orEmpty() }, { state.formatIndent = it.trim().ifEmpty { null } })
                        .validationOnApply { field -> (parseIndent(field.text) as? IndentInput.Invalid)?.let { error(it.problem) } }
                        .comment("Spaces per level; 0 indents with tabs. Uses the editor setting when empty.")
                }
                toggleRow("Operators first on continuation lines:", "Put &&, || and | at the start of continuation lines.", state::formatBinaryNextLine)
                toggleRow("Indent case arms:", "Indent case arms inside case ... esac.", state::formatSwitchCaseIndent)
                toggleRow("Space after redirects:", "Write > file instead of >file.", state::formatSpaceRedirects)
                toggleRow("Function brace on next line:", "Put the opening brace of a function on its own line.", state::formatFunctionNextLine)
                toggleRow("Simplify:", "Apply shfmt's simplifications, like shfmt -s.", state::formatSimplify)
                toggleRow("Minify:", "Minify the script, like shfmt -mn.", state::formatMinify)
            }
            group("Nix") {
                row {
                    checkBox("Evaluate flakes with nix").bindSelected(state::nixEvaluate).comment(
                        "Completes and describes NixOS, home-manager and flake-parts options and nixpkgs attributes. Off by default: " +
                            "evaluating can fetch flake inputs and use real CPU as soon as a project opens, and rendered option defaults " +
                            "are cached on disk. While it is off nothing spawns nix; static Nix features work either way.",
                    )
                }
            }
        }
    }

    override fun apply() {
        val pathBefore = application.configuredPath
        val optionsBefore = projectSettings.options()
        super.apply()
        if (application.configuredPath != pathBefore) {
            ServerSetup.getInstance().restartEverywhere()
        } else if (projectSettings.options() != optionsBefore) {
            announceConfigurationChange(project)
        }
    }
}

private fun pathProblem(path: String): String? {
    if (path.isEmpty()) {
        return null
    }
    return try {
        configuredServer(path, ::isExecutableFile)
        null
    } catch (e: ShellLspException) {
        e.message
    }
}

private fun <T> labelRenderer(label: (T) -> String): ListCellRenderer<T?> =
    SimpleListCellRenderer.create<T?>("") { label(requireNotNull(it)) }

private fun Panel.toggleRow(label: String, comment: String, property: KMutableProperty0<Toggle>) {
    row(label) {
        comboBox(Toggle.entries, labelRenderer(Toggle::label))
            .bindItem({ property.get() }, { property.set(requireNotNull(it)) })
            .comment(comment)
    }
}
