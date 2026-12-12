package dev.stubbedev.shelllsp

import com.intellij.openapi.fileEditor.FileDocumentManager
import com.intellij.openapi.vfs.VirtualFile
import java.io.IOException
import java.io.UncheckedIOException
import java.nio.charset.StandardCharsets

private const val SHEBANG_LIMIT = 256

internal fun servedLanguage(file: VirtualFile): ServedLanguage? {
    if (file.isDirectory || !file.isInLocalFileSystem) {
        return null
    }
    return ServedFiles.of(file.name) { firstLine(file) }
}

private fun firstLine(file: VirtualFile): String {
    val document = FileDocumentManager.getInstance().getCachedDocument(file)
    val head = if (document != null) {
        document.charsSequence.let { it.subSequence(0, minOf(it.length, SHEBANG_LIMIT)).toString() }
    } else {
        readHead(file)
    }
    return head.substringBefore('\n').removeSuffix("\r")
}

private fun readHead(file: VirtualFile): String = try {
    file.inputStream.use { String(it.readNBytes(SHEBANG_LIMIT), StandardCharsets.UTF_8) }
} catch (e: IOException) {
    throw UncheckedIOException("reading the first line of ${file.path} to look for a shell shebang", e)
}
