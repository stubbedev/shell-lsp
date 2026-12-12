import org.jetbrains.changelog.markdownToHTML
import org.jetbrains.intellij.platform.gradle.IntelliJPlatformType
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

version = pluginVersion

repositories {
    mavenCentral()
    intellijPlatform {
        defaultRepositories()
    }
}

dependencies {
    intellijPlatform {
        intellijIdeaUltimate(providers.gradleProperty("platformVersion"))
    }
    testImplementation(platform("org.junit:junit-bom:6.1.3"))
    testImplementation("org.junit.jupiter:junit-jupiter")
    testRuntimeOnly("org.junit.platform:junit-platform-launcher")
    testRuntimeOnly("junit:junit:4.13.2")
}

kotlin {
    jvmToolchain(21)
    compilerOptions {
        apiVersion = KotlinVersion.KOTLIN_2_1
        languageVersion = KotlinVersion.KOTLIN_2_2
        jvmDefault = JvmDefaultMode.NO_COMPATIBILITY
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
        ides {
            create(IntelliJPlatformType.IntellijIdeaUltimate, providers.gradleProperty("platformVersion"))
            create(IntelliJPlatformType.IntellijIdea, "2025.3")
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

sourceSets.main {
    resources.srcDir(pluginIcons)
}

tasks.test {
    useJUnitPlatform()
    systemProperty("java.awt.headless", "true")
}
