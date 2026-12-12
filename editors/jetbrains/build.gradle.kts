import org.jetbrains.changelog.markdownToHTML
import org.jetbrains.intellij.platform.gradle.IntelliJPlatformType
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
        val svg = source.asFile.readText()
        val size = """width="256" height="256""""
        if (size !in svg) {
            throw GradleException("${source.asFile} no longer declares $size; update the icon sizes in build.gradle.kts")
        }
        listOf("META-INF/pluginIcon.svg" to 40, "icons/shellLsp.svg" to 16).forEach { (path, pixels) ->
            val file = target.get().file(path).asFile
            file.parentFile.mkdirs()
            file.writeText(svg.replace(size, """width="$pixels" height="$pixels""""))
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
