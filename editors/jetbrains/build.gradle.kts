import org.jetbrains.changelog.markdownToHTML
import org.jetbrains.intellij.platform.gradle.IntelliJPlatformType
import org.jetbrains.intellij.platform.gradle.tasks.VerifyPluginTask
import org.jetbrains.kotlin.gradle.dsl.JvmDefaultMode
import org.jetbrains.kotlin.gradle.dsl.KotlinVersion

plugins {
    id("org.jetbrains.kotlin.jvm") version "2.4.21"
    id("org.jetbrains.intellij.platform") version "2.20.1"
    id("org.jetbrains.changelog") version "2.5.0" apply false
}

val developmentVersion = "0.0.0"
val pluginVersion = providers.gradleProperty("pluginVersion").get()
val releaseNotes = layout.projectDirectory.file("../../docs/releases/v$pluginVersion.md")
if (pluginVersion != developmentVersion && !releaseNotes.asFile.isFile) {
    throw GradleException("version $pluginVersion has no release notes at ${releaseNotes.asFile}")
}

val serverDist = providers.gradleProperty("serverDist").map { layout.projectDirectory.dir(it) }
val servers = serverDist.map { it.asFileTree.matching { include("shell-lsp-v$pluginVersion-*") } }
if (serverDist.isPresent && servers.get().isEmpty) {
    throw GradleException("${serverDist.get()} holds no shell-lsp-v$pluginVersion-* binaries; run `just dist v$pluginVersion` first")
}
if (pluginVersion != developmentVersion && !serverDist.isPresent) {
    throw GradleException("version $pluginVersion needs -PserverDist=<directory just dist wrote> to bundle the servers")
}

version = pluginVersion

repositories {
    mavenCentral()
    intellijPlatform {
        defaultRepositories()
    }
}

dependencies {
    intellijPlatform {
        intellijIdea(providers.gradleProperty("platformVersion"))
    }
    testImplementation(platform("org.junit:junit-bom:6.1.3"))
    testImplementation("org.junit.jupiter:junit-jupiter")
    testRuntimeOnly("org.junit.platform:junit-platform-launcher")
    testRuntimeOnly("junit:junit:4.13.2")
}

kotlin {
    jvmToolchain(providers.fileContents(layout.projectDirectory.file(".java-version")).asText.get().trim().toInt())
    compilerOptions {
        apiVersion = KotlinVersion.KOTLIN_2_4
        languageVersion = KotlinVersion.KOTLIN_2_4
        jvmDefault = JvmDefaultMode.NO_COMPATIBILITY
        allWarningsAsErrors = true
    }
}

intellijPlatform {
    instrumentCode = false
    buildSearchableOptions = false
    pluginConfiguration {
        version = pluginVersion
        changeNotes = providers.fileContents(releaseNotes).asText.map { markdownToHTML(it) }
        ideaVersion {
            sinceBuild = providers.gradleProperty("sinceBuild")
            untilBuild = provider { null }
        }
    }
    signing {
        certificateChain = providers.environmentVariable("JETBRAINS_CERTIFICATE_CHAIN")
        privateKey = providers.environmentVariable("JETBRAINS_PRIVATE_KEY")
        password = providers.environmentVariable("JETBRAINS_PRIVATE_KEY_PASSWORD")
    }
    publishing {
        token = providers.environmentVariable("JETBRAINS_MARKETPLACE_TOKEN")
        channels = listOf(if ('-' in pluginVersion) "eap" else "default")
    }
    pluginVerification {
        failureLevel = VerifyPluginTask.FailureLevel.ALL
        ides {
            create(IntelliJPlatformType.IntellijIdea, providers.gradleProperty("platformVersion"))
            create(IntelliJPlatformType.IntellijIdea, "2026.3.1")
            create(IntelliJPlatformType.GoLand, "2026.3.1")
        }
    }
}

val vscodeIcon = layout.projectDirectory.file("../vscode/icon.svg")
val pluginIcons = tasks.register("pluginIcons") {
    val source = vscodeIcon
    val target = layout.buildDirectory.dir("generated/icons")
    inputs.file(source)
    outputs.dir(target)
    doLast {
        val icon = source.asFile
        val svg = icon.readText()
        val root = Regex("<svg\\b[^>]*>").find(svg)
            ?: throw GradleException("$icon has no <svg> element to scale the plugin icons from")
        fun attribute(name: String): String? =
            Regex("""\s$name\s*=\s*(["'])(.*?)\1""").find(root.value)?.groupValues?.get(2)?.trim()
        fun number(value: String?): String? = value?.removeSuffix("px")?.takeIf { it.toDoubleOrNull() != null }
        val viewBox = attribute("viewBox")?.also {
            val parts = it.split(Regex("[\\s,]+"))
            if (parts.size != 4 || parts.any { part -> part.toDoubleOrNull() == null }) {
                throw GradleException("$icon has the viewBox \"$it\", not four numbers, so the plugin icons cannot be scaled from it")
            }
        } ?: run {
            val width = number(attribute("width"))
            val height = number(attribute("height"))
            if (width == null || height == null) {
                throw GradleException("$icon declares neither a viewBox nor a width and height in pixels on its <svg> element, so the plugin icons cannot be scaled from it")
            }
            "0 0 $width $height"
        }
        val attributes = root.value.removePrefix("<svg").replace(Regex("""\s(width|height|viewBox)\s*=\s*(["']).*?\2"""), "")
        listOf("META-INF/pluginIcon.svg" to 40, "icons/shellLsp.svg" to 16).forEach { (path, pixels) ->
            val file = target.get().file(path).asFile
            file.parentFile.mkdirs()
            val sized = """<svg width="$pixels" height="$pixels" viewBox="$viewBox"$attributes"""
            file.writeText(svg.replaceRange(root.range, sized))
        }
    }
}

val servedLanguagesJson = layout.projectDirectory.file("../languages.json")
val servedLanguages = tasks.register("servedLanguages") {
    val source = servedLanguagesJson
    val target = layout.buildDirectory.dir("generated/servedLanguages")
    inputs.file(source)
    outputs.dir(target)
    doLast {
        val json = source.asFile
        fun fail(problem: String): Nothing = throw GradleException("$json: $problem; regenerate it with `go test ./internal/cli -run TestLanguagesJSONIsWhatTheEditorsRead -update`")
        fun kotlinString(value: String) =
            "\"" + value.replace("\\", "\\\\").replace("\"", "\\\"").replace("$", "\\$") + "\""
        val manifest = groovy.json.JsonSlurper().parse(json) as? Map<*, *> ?: fail("not a JSON object")
        val languages = manifest["languages"] as? List<*> ?: fail("no languages list")
        val fields = listOf("fileNames" to "setOf", "extensions" to "listOf", "prefixes" to "listOf", "excludedSuffixes" to "listOf", "interpreters" to "setOf")
        val entries = languages.map { language ->
            val fieldsOf = language as? Map<*, *> ?: fail("the language $language is not an object")
            val id = fieldsOf["languageId"] as? String ?: fail("the language $language has no languageId")
            val name = id.uppercase().replace('-', '_')
            if (!Regex("[A-Z][A-Z0-9_]*").matches(name)) {
                fail("the language id $id does not make a Kotlin enum entry")
            }
            val arguments = fields.map { (field, builder) ->
                val values = fieldsOf[field] as? List<*> ?: fail("the language $id has no $field list")
                values.joinToString(", ", "$field = $builder(", ")") { kotlinString(it as? String ?: fail("the language $id lists $it in $field, not a string")) }
            }
            "    $name(${kotlinString(id)}, ${arguments.joinToString(", ")}),"
        }
        val file = target.get().file("dev/stubbedev/shelllsp/ServedLanguage.kt").asFile
        file.parentFile.mkdirs()
        file.writeText(
            """
            |package dev.stubbedev.shelllsp
            |
            |internal enum class ServedLanguage(
            |    val languageId: String,
            |    val fileNames: Set<String>,
            |    val extensions: List<String>,
            |    val prefixes: List<String>,
            |    val excludedSuffixes: List<String>,
            |    val interpreters: Set<String>,
            |) {
            |${entries.joinToString("\n")}
            |}
            |""".trimMargin(),
        )
    }
}

val pluginVersionSource = tasks.register("pluginVersionSource") {
    val version = pluginVersion
    val target = layout.buildDirectory.dir("generated/pluginVersion")
    inputs.property("version", version)
    outputs.dir(target)
    doLast {
        val file = target.get().file("dev/stubbedev/shelllsp/PluginVersion.kt").asFile
        file.parentFile.mkdirs()
        file.writeText(
            """
            |package dev.stubbedev.shelllsp
            |
            |internal const val PLUGIN_VERSION = "$version"
            |""".trimMargin(),
        )
    }
}

kotlin.sourceSets.main {
    kotlin.srcDir(servedLanguages)
    kotlin.srcDir(pluginVersionSource)
}

sourceSets.main {
    resources.srcDir(pluginIcons)
}

tasks.processResources {
    if (serverDist.isPresent) {
        from(servers) {
            into("server")
        }
    }
}

tasks.test {
    useJUnitPlatform()
    systemProperty("java.awt.headless", "true")
}

tasks.verifyPluginSignature {
    inputArchiveFile = tasks.signPlugin.flatMap { it.signedArchiveFile }
}
