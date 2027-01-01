package com.bilidl.app

import android.content.ContentUris
import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import androidx.core.content.FileProvider
import java.io.File
import java.io.IOException
import java.util.Locale
import org.json.JSONObject

data class PublishedFile(
    val uri: String,
    val displayPath: String,
    val mime: String,
    val name: String,
    val isMedia: Boolean,
    val relativePath: String = "",
    val absolutePath: String = "",
)

/**
 * Publishes finished downloads from the app's private staging cache into the
 * public system Download/bilidl folder.
 *
 * Android 10+ uses MediaStore (scoped storage friendly, no extra permissions);
 * Android 7-9 copies directly to the public Download directory.
 */
object StoragePublisher {
    const val SUBDIR = "bilidl"
    const val DISPLAY_ROOT = "Download/$SUBDIR"

    // Core writes live capture intermediates as record.ts / record.flv or
    // record001.ts / ... inside its temp dir. Match only those exact names so
    // legitimate outputs such as "recording.mp4" or "records.ts" are kept.
    private val liveTempNameRe = Regex("""^record(\d+)?\.(ts|flv)$""", RegexOption.IGNORE_CASE)

    internal fun isLiveTempFileName(name: String): Boolean = liveTempNameRe.matches(name)

    /** Normalizes conflict policy to the two modes supported by Android publishing. */
    fun normalizeConflict(raw: String?): String =
        if (raw?.trim()?.lowercase(Locale.US) == "overwrite") "overwrite" else "skip"

    /**
     * Resolves the publish-stage conflict policy. A request-level overwrite
     * (explicit "重新下载" or a per-task overwrite choice) must win over the
     * current global setting; otherwise a retried task would reuse the old
     * public file instead of replacing it.
     */
    fun conflictForRequest(requestJson: String?, configuredConflict: String?): String {
        val requested = runCatching { JSONObject(requestJson.orEmpty()) }.getOrNull()
        val overwrite = requested?.optBoolean("overwrite", false) == true ||
            requested?.optString("conflict", "").orEmpty().trim().equals("overwrite", ignoreCase = true)
        return effectiveConflict(overwrite, configuredConflict)
    }

    internal fun effectiveConflict(requestOverwrite: Boolean, configuredConflict: String?): String =
        normalizeConflict(if (requestOverwrite) "overwrite" else configuredConflict)

    /** Whether a duplicate public entry may be reused instead of overwritten. */
    internal fun shouldReuseExisting(existingFound: Boolean, conflict: String, fileReadable: Boolean): Boolean =
        existingFound && conflict != "overwrite" && fileReadable

    /** Normalizes a user configured default directory to a safe relative subdir. */
    fun sanitizeSubDir(raw: String): String {
        var p = raw.trim().replace('\\', '/')
        if (p.isEmpty() || p.contains('\u0000')) return ""
        p = p.trim('/')
        val lower = p.lowercase(Locale.US)
        for (prefix in listOf("storage/emulated/0/", "download/bilidl/", "download/", "bilidl/")) {
            if (lower.startsWith(prefix)) {
                p = p.substring(prefix.length).trim('/')
                break
            }
        }
        val segs = p.split('/').filter { it.isNotEmpty() && it != "." }
        if (segs.isEmpty() || segs.any { it == ".." || it.contains(':') }) return ""
        val clean = segs.joinToString("/")
        return if (clean.length > 180) clean.substring(0, 180) else clean
    }

    fun displayRoot(subDir: String = ""): String {
        val clean = sanitizeSubDir(subDir)
        return if (clean.isEmpty()) DISPLAY_ROOT else "$DISPLAY_ROOT/$clean"
    }

    /** Maps a public "Download/bilidl/..." display path back to its absolute path. */
    @Suppress("DEPRECATION")
    fun absolutePathFromDisplay(displayPath: String): String {
        val root = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS).absolutePath
        return joinDownloadPath(root, displayPath)
    }

    /** Pure path join used by [absolutePathFromDisplay]; kept testable on the JVM. */
    fun joinDownloadPath(downloadRoot: String, displayPath: String): String {
        var rel = displayPath.trim().replace('\\', '/').trimStart('/')
        if (rel.startsWith("Download/", ignoreCase = true)) {
            rel = rel.substring("Download/".length)
        } else if (rel.equals("Download", ignoreCase = true)) {
            rel = ""
        }
        return if (rel.isEmpty()) downloadRoot else File(downloadRoot, rel).path
    }

    /**
     * Builds the staging-relative -> public-absolute mapping handed to the Go
     * core when committing deferred download history. Returns "{}" when the
     * host cannot verify published paths (Android 11+ without all-files access).
     */
    fun historyPathJson(context: android.content.Context, published: List<PublishedFile>): String {
        if (published.isEmpty() || !StorageAccess.canVerifyPublishedPaths(context)) return "{}"
        val obj = JSONObject()
        for (p in published) {
            if (p.relativePath.isNotBlank() && p.absolutePath.isNotBlank()) {
                obj.put(p.relativePath, p.absolutePath)
            }
        }
        return obj.toString()
    }

    /**
     * Checks whether the published output file(s) of a finished task still
     * exist. With all-files access every published path is checked directly;
     * otherwise only the app-owned MediaStore URI can be queried.
     */
    fun outputFileState(
        context: android.content.Context,
        primaryDisplayPath: String,
        allDisplayPaths: List<String>,
        primaryUri: String,
    ): OutputFileState {
        val primary = primaryDisplayPath.trim()
        val distinct = (listOf(primary) + allDisplayPaths).map { it.trim() }.filter { it.isNotEmpty() }.distinct()
        if (distinct.isEmpty()) return OutputFileState.UNKNOWN
        if (StorageAccess.canVerifyPublishedPaths(context)) {
            val primaryPath = primary.ifBlank { distinct.first() }
            if (!File(absolutePathFromDisplay(primaryPath)).exists()) return OutputFileState.MISSING
            if (distinct.any { it != primaryPath && !File(absolutePathFromDisplay(it)).exists() }) {
                return OutputFileState.PARTIAL
            }
            return OutputFileState.PRESENT
        }
        val uri = primaryUri.trim()
        if (uri.isNotEmpty()) {
            val exists = queryUriExists(context, Uri.parse(uri)) ?: return OutputFileState.UNKNOWN
            return if (exists) OutputFileState.PRESENT else OutputFileState.MISSING
        }
        return OutputFileState.UNKNOWN
    }

    private fun queryUriExists(context: android.content.Context, uri: Uri): Boolean? {
        return runCatching {
            context.contentResolver.query(uri, arrayOf(MediaStore.Downloads._ID), null, null, null)?.use {
                it.moveToFirst()
            } ?: false
        }.getOrNull()
    }

    fun publishDirectory(
        context: Context,
        sourceDir: File,
        subDir: String = "",
        conflict: String = "skip",
    ): List<PublishedFile> {
        if (!sourceDir.exists() || !sourceDir.isDirectory) {
            throw IOException("暂存目录不存在，未找到可保存的文件")
        }
        val files = collectFiles(sourceDir)
        if (files.isEmpty()) throw IOException("没有可保存到 Download 的文件")
        val cleanSub = sanitizeSubDir(subDir)
        val policy = normalizeConflict(conflict)
        val published = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            publishWithMediaStore(context, sourceDir, files, cleanSub, policy)
        } else {
            publishLegacy(context, sourceDir, files, cleanSub, policy)
        }
        if (published.isEmpty()) throw IOException("导出文件失败")
        sourceDir.deleteRecursively()
        return published
    }

    private fun collectFiles(sourceDir: File): List<File> {
        val list = ArrayList<File>()
        fun walk(dir: File) {
            val entries = dir.listFiles() ?: return
            for (f in entries) {
                if (f.isDirectory) {
                    // Core writes its resumable segments and `.bilidl-manifest.json`
                    // inside the temp directory. Skip both the default hidden name
                    // and any user-configured temp dir inside staging.
                    if (f.name == ".bilidl-tmp" || File(f, ".bilidl-manifest.json").isFile) continue
                    walk(f)
                    continue
                }
                if (!f.isFile) continue
                val name = f.name
                val lower = name.lowercase(Locale.US)
                // Skip program intermediates, while preserving legitimate hidden
                // user output paths such as `.archive/video.mp4` or `.hack__SIGN.mp4`.
                if (name == ".bilidl-manifest.json" || name == "concat.txt" || name.startsWith(".bilidl-")) continue
                if (lower.endsWith(".part") || lower.endsWith(".tmp") || lower.endsWith(".ytdl") || lower.endsWith(".m4s")) continue
                if (isLiveTempFileName(name)) continue
                if (f.length() <= 0L) continue
                list.add(f)
            }
        }
        walk(sourceDir)
        return list.sortedBy { it.relativeTo(sourceDir).path }
    }

    private data class ExistingDownload(val uri: Uri, val name: String)

    private fun findExistingDownload(resolver: android.content.ContentResolver, name: String, relativePath: String): ExistingDownload? {
        val collection = MediaStore.Downloads.EXTERNAL_CONTENT_URI
        val projection = arrayOf(MediaStore.Downloads._ID, MediaStore.Downloads.DISPLAY_NAME)
        val selection = "${MediaStore.Downloads.DISPLAY_NAME}=? AND ${MediaStore.Downloads.RELATIVE_PATH}=?"
        return resolver.query(collection, projection, selection, arrayOf(name, relativePath), null)?.use { c ->
            if (!c.moveToFirst()) return@use null
            val id = c.getLong(0)
            ExistingDownload(ContentUris.withAppendedId(collection, id), c.getString(1) ?: name)
        }
    }

    private fun publishWithMediaStore(
        context: Context,
        sourceDir: File,
        files: List<File>,
        subDir: String,
        conflict: String,
    ): List<PublishedFile> {
        val resolver = context.contentResolver
        val published = ArrayList<PublishedFile>()
        val createdNew = ArrayList<PublishedFile>()
        val displayRoot = displayRoot(subDir)
        try {
            for (file in files) {
                val rel = file.relativeTo(sourceDir).path.replace(File.separatorChar, '/')
                val parent = rel.substringBeforeLast('/', "")
                val mime = mimeOf(file.name)
                val relativePath = buildString {
                    append(Environment.DIRECTORY_DOWNLOADS).append('/').append(SUBDIR).append('/')
                    if (subDir.isNotEmpty()) append(subDir).append('/')
                    if (parent.isNotEmpty()) append(parent).append('/')
                }
                // Android's MediaStore auto-renames duplicates. Honor the user's
                // skip/overwrite policy against files already in public Download.
                // A row whose backing file was deleted outside the app is stale:
                // verify it can actually be opened before treating it as a skip,
                // otherwise an explicit re-download would reuse a dead entry.
                val existing = findExistingDownload(resolver, file.name, relativePath)
                val existingReadable = existing != null && mediaStoreFileReadable(context, existing.uri)
                if (existing != null && shouldReuseExisting(true, conflict, existingReadable)) {
                    val display = buildString {
                        append(displayRoot).append('/')
                        if (parent.isNotEmpty()) append(parent).append('/')
                        append(existing.name)
                    }
                    published.add(
                        PublishedFile(
                            uri = existing.uri.toString(),
                            displayPath = display,
                            mime = mimeOf(existing.name).ifBlank { mime },
                            name = existing.name,
                            isMedia = isMediaMime(mime),
                            relativePath = rel,
                            absolutePath = absolutePathFromDisplay(display),
                        )
                    )
                    continue
                }
                val reusing = existing != null
                val staleExisting = reusing && !existingReadable
                // Always insert a fresh pending entry and write the new content
                // first. Only after the write is complete do we delete the old
                // entry and publish the replacement, so failures never touch the
                // pre-existing public Download file.
                val values = ContentValues().apply {
                    put(MediaStore.Downloads.DISPLAY_NAME, file.name)
                    put(MediaStore.Downloads.MIME_TYPE, mime)
                    put(MediaStore.Downloads.RELATIVE_PATH, relativePath)
                    put(MediaStore.Downloads.IS_PENDING, 1)
                }
                val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                    ?: throw IOException("无法在系统 Download 中创建文件：${file.name}")
                var oldRemoved = false
                try {
                    resolver.openOutputStream(uri, "w")?.use { out ->
                        file.inputStream().use { input -> input.copyTo(out) }
                    } ?: throw IOException("无法写入系统 Download：${file.name}")
                    if (reusing) {
                        val deleted = resolver.delete(existing!!.uri, null, null)
                        if (deleted <= 0 && !staleExisting) throw IOException("无法替换已有文件：${file.name}")
                        oldRemoved = true
                        // MediaStore may have auto-renamed the new pending entry
                        // while the old file still existed; restore the exact
                        // requested name now that the old entry is gone.
                        runCatching {
                            val current = queryDisplayName(resolver, uri)
                            if (current != null && current != file.name) {
                                resolver.update(
                                    uri,
                                    ContentValues().apply { put(MediaStore.Downloads.DISPLAY_NAME, file.name) },
                                    null,
                                    null,
                                )
                            }
                        }
                        // The new content is complete and the old entry is gone;
                        // finalization failures must not roll back or delete it.
                        runCatching {
                            resolver.update(
                                uri,
                                ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) },
                                null,
                                null,
                            )
                        }
                    } else {
                        val done = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
                        val rows = resolver.update(uri, done, null, null)
                        if (rows <= 0) throw IOException("无法完成写入：${file.name}")
                    }
                } catch (t: Throwable) {
                    if (!oldRemoved) runCatching { resolver.delete(uri, null, null) }
                    else runCatching {
                        resolver.update(
                            uri,
                            ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) },
                            null,
                            null,
                        )
                    }
                    throw t
                }
                val actualName = queryDisplayName(resolver, uri) ?: file.name
                val display = buildString {
                    append(displayRoot).append('/')
                    if (parent.isNotEmpty()) append(parent).append('/')
                    append(actualName)
                }
                val result = PublishedFile(
                    uri = uri.toString(),
                    displayPath = display,
                    mime = mime,
                    name = actualName,
                    isMedia = isMediaMime(mime),
                    relativePath = rel,
                    absolutePath = absolutePathFromDisplay(display),
                )
                published.add(result)
                if (!reusing) createdNew.add(result)
            }
        } catch (t: Throwable) {
            // Remove entries newly inserted during this failed batch, but never
            // delete pre-existing skipped files or completed overwrite replacements
            // whose old versions have already been removed.
            for (p in createdNew) runCatching { resolver.delete(Uri.parse(p.uri), null, null) }
            throw t
        }
        return published
    }

    private fun mediaStoreFileReadable(context: Context, uri: Uri): Boolean {
        return try {
            context.contentResolver.openFileDescriptor(uri, "r")?.use { true } ?: false
        } catch (_: java.io.FileNotFoundException) {
            // MediaStore row exists but the backing file was removed (e.g. adb rm).
            false
        } catch (_: Throwable) {
            // Be conservative on transient/provider errors: do not overwrite a
            // possibly intact file when we simply could not inspect it.
            true
        }
    }

    private fun queryDisplayName(
        resolver: android.content.ContentResolver,
        uri: Uri,
    ): String? {
        return runCatching {
            resolver.query(uri, arrayOf(MediaStore.Downloads.DISPLAY_NAME), null, null, null)?.use { c ->
                if (c.moveToFirst()) c.getString(0) else null
            }
        }.getOrNull()
    }

    private fun publishLegacy(
        context: Context,
        sourceDir: File,
        files: List<File>,
        subDir: String,
        conflict: String,
    ): List<PublishedFile> {
        @Suppress("DEPRECATION")
        val root = File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS), SUBDIR)
        val base = if (subDir.isEmpty()) root else File(root, subDir)
        if (!base.exists() && !base.mkdirs()) {
            throw IOException("无法创建 Download/bilidl，请在系统设置中允许本应用访问存储")
        }
        val displayRoot = displayRoot(subDir)
        val published = ArrayList<PublishedFile>()
        val created = ArrayList<File>()
        try {
            for (file in files) {
                val rel = file.relativeTo(sourceDir).path.replace(File.separatorChar, '/')
                val requested = File(base, rel)
                if (requested.exists() && conflict != "overwrite") {
                    val mime = mimeOf(requested.name)
                    val uri = FileProvider.getUriForFile(context, context.packageName + ".fileprovider", requested).toString()
                    published.add(
                        PublishedFile(
                            uri = uri,
                            displayPath = "$displayRoot/${requested.relativeTo(base).path.replace(File.separatorChar, '/')}",
                            mime = mime,
                            name = requested.name,
                            isMedia = isMediaMime(mime),
                            relativePath = rel,
                            absolutePath = requested.absolutePath,
                        )
                    )
                    continue
                }
                val overwriting = requested.exists()
                val dest = if (overwriting) requested else uniqueDest(requested)
                dest.parentFile?.mkdirs()
                if (overwriting) {
                    // Stage next to the target, then replace atomically; on failure
                    // the previously published file stays intact.
                    val tmp = File(dest.parentFile, ".${dest.name}.overwrite-${System.nanoTime()}")
                    try {
                        file.copyTo(tmp, overwrite = false)
                        if (!tmp.renameTo(dest)) {
                            throw IOException("无法替换已有文件：${dest.name}")
                        }
                    } finally {
                        runCatching { tmp.delete() }
                    }
                } else {
                    file.copyTo(dest, overwrite = false)
                    created.add(dest)
                }
                val mime = mimeOf(dest.name)
                val uri = FileProvider.getUriForFile(
                    context,
                    context.packageName + ".fileprovider",
                    dest,
                ).toString()
                published.add(
                    PublishedFile(
                        uri = uri,
                        displayPath = "$displayRoot/${dest.relativeTo(base).path.replace(File.separatorChar, '/')}",
                        mime = mime,
                        name = dest.name,
                        isMedia = isMediaMime(mime),
                        relativePath = rel,
                        absolutePath = dest.absolutePath,
                    )
                )
            }
        } catch (t: Throwable) {
            // Atomic publish semantics for Android 7-9 too: remove every file
            // created by this failed batch so no half-published download remains.
            for (f in created) runCatching { f.delete() }
            throw t
        }
        return published
    }

    private fun uniqueDest(dest: File): File {
        if (!dest.exists()) return dest
        val parent = dest.parentFile ?: return File(dest.absolutePath + "_1")
        val name = dest.name
        val dot = name.lastIndexOf('.')
        val stem = if (dot > 0) name.substring(0, dot) else name
        val ext = if (dot > 0) name.substring(dot) else ""
        var i = 1
        while (true) {
            val candidate = File(parent, "$stem ($i)$ext")
            if (!candidate.exists()) return candidate
            i++
        }
    }

    fun isMediaMime(mime: String): Boolean =
        mime.startsWith("video/") || mime.startsWith("audio/")

    fun mimeOf(fileName: String): String {
        val ext = fileName.substringAfterLast('.', "").lowercase(Locale.US)
        return when (ext) {
            "mp4", "m4v" -> "video/mp4"
            "mkv" -> "video/x-matroska"
            "webm" -> "video/webm"
            "flv" -> "video/x-flv"
            "ts" -> "video/mp2t"
            "mov" -> "video/quicktime"
            "m4a" -> "audio/mp4"
            "mp3" -> "audio/mpeg"
            "flac" -> "audio/flac"
            "aac" -> "audio/aac"
            "wav" -> "audio/wav"
            "srt" -> "application/x-subrip"
            "ass" -> "text/x-ssa"
            "vtt" -> "text/vtt"
            "json" -> "application/json"
            "xml" -> "application/xml"
            "jpg", "jpeg" -> "image/jpeg"
            "png" -> "image/png"
            "webp" -> "image/webp"
            "nfo", "txt" -> "text/plain"
            else -> "application/octet-stream"
        }
    }
}