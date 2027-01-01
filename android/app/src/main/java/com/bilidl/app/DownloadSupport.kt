package com.bilidl.app

import android.content.Context
import android.os.Build
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone

object AppPaths {
    fun configPath(context: Context): String = File(context.filesDir, "config.json").absolutePath

    fun builtinFFmpeg(context: Context): String =
        File(context.applicationInfo.nativeLibraryDir, "libffmpeg.so").absolutePath

    fun effectiveFFmpeg(context: Context, settings: JSONObject?): String {
        val custom = settings?.getStr("advanced.ffmpeg", "")?.trim().orEmpty()
        if (custom.isNotEmpty() && File(custom).exists()) return custom
        return builtinFFmpeg(context)
    }

    fun stagingRoot(context: Context): File = File(context.cacheDir, "bilidl-work").apply { mkdirs() }

    fun logsDir(context: Context): File = File(context.filesDir, "logs").apply { mkdirs() }

    fun diagnosticsDir(context: Context): File = File(context.filesDir, "diagnostics").apply { mkdirs() }

    fun queueFile(context: Context): File = File(context.filesDir, "queue.json")
}

object DownloadRequestFactory {
    fun build(
        settings: JSONObject,
        opts: TaskOptions,
        input: String,
        taskIndex: Int,
        taskIndices: List<Int>,
        outputDir: String,
        logDir: String,
        workRoot: String,
        taskAll: Boolean = opts.allPages,
        isLive: Boolean = false,
        durationSec: Int = 0,
        forceAll: Boolean = opts.allPages,
        subDir: String = StoragePublisher.sanitizeSubDir(settings.getStr("naming.default_dir", "")),
    ): JSONObject {
        val audioOnly = if (isLive) false else opts.audioOnly
        var quality = opts.quality.ifBlank { "best" }
        var codec = opts.codec.ifBlank { "auto" }
        var audio = opts.audio.ifBlank { "auto" }
        if (audioOnly) {
            if (audio == "none") audio = "auto"
            quality = "best"
            codec = "auto"
        }
        if (isLive) audio = "auto"
        val container = opts.container.ifBlank { "mp4" }
        // The bundled Android FFmpeg is built without libmp3lame. Keep old saved
        // settings working by falling back to m4a instead of offering a broken mp3 option.
        val requestedFormat = opts.audioFormat.trim().lowercase(Locale.US)
        val audioFormat = if (audioOnly) (if (requestedFormat == "mp3") "m4a" else requestedFormat) else ""
        val subLang = if (!isLive && !audioOnly && (opts.subtitle || opts.embedSubtitle)) {
            opts.subLang.trim()
        } else ""
        val tempRel = StoragePublisher.sanitizeSubDir(opts.tempDir)
        val tempPath = if (tempRel.isEmpty()) "" else File(workRoot, tempRel).absolutePath
        val all = if (isLive) false else taskAll
        val req = JSONObject()
            .put("input", input)
            .put("task_index", taskIndex)
            .put("task_indices", JSONArray(if (isLive) emptyList<Int>() else taskIndices))
            .put("all", all)
            .put("include_extras", !isLive && all && opts.includeExtras)
            .put("audio_only", audioOnly)
            .put("quality", quality)
            .put("codec", if (isLive) codec else codec)
            .put("audio", audio)
            .put("container", container)
            .put("audio_format", audioFormat)
            .put("subtitle", !isLive && opts.subtitle)
            .put("sub_lang", subLang)
            .put("embed_subtitle", !isLive && !audioOnly && opts.embedSubtitle)
            .put("cover", opts.cover)
            .put("danmaku", !isLive && !audioOnly && opts.danmaku)
            .put("danmaku_format", opts.danmakuFormat.ifBlank { "xml" })
            .put("save_info", opts.saveInfo)
            .put("jobs", opts.jobs.coerceIn(1, 8))
            .put("retries", opts.retries.coerceIn(0, 10))
            .put("conflict", opts.conflict.ifBlank { "skip" })
            .put("overwrite", opts.overwrite)
            .put("keep_temp", opts.keepTemp)
            .put("template", opts.template)
            .put("folder_mode", opts.folderMode.ifBlank { "uploader" })
            .put("dedupe", opts.dedupe)
            .put("defer_dedupe", true)
            .put("temp_dir", tempPath)
            .put("segments", opts.segments.coerceIn(1, 16))
            .put("speed_limit_kb", opts.speedLimitKb.coerceAtLeast(0))
            .put("disk_warn_gb", opts.diskWarnGb.coerceAtLeast(0))
            .put("timeout_sec", opts.timeoutSec.coerceAtLeast(5))
            .put("no_quality_fallback", opts.noQualityFallback)
            .put("stop_on_error", opts.stopOnError)
            .put("output_dir", outputDir)
            .put("log_dir", logDir)
            .put("is_live", isLive)
            .put("duration_sec", if (isLive) durationSec else 0)
        // Live-only options are sent exclusively for live tasks; sending them
        // with a VOD request makes the core treat them as explicit live flags
        // and reject normal video downloads.
        if (isLive) {
            req.put("live_format", opts.liveFormat.ifBlank { "ts" })
                .put("wait_live", opts.waitLive)
                .put("segment_minutes", opts.segmentMinutes.coerceAtLeast(0))
                .put("poll_interval_sec", opts.pollIntervalSec.coerceAtLeast(3))
        }
        // forceAll is kept for callers that want explicit full-collection semantics.
        if (forceAll && !isLive) req.put("all", true)
        // subDir is resolved by the publisher; kept here for symmetry / future use.
        if (subDir.isNotEmpty()) req.put("publish_subdir", subDir)
        return req
    }
}

object WebhookSender {
    fun isEnabled(settings: JSONObject): Boolean =
        settings.getStr("general.webhook_url", "").trim().isNotEmpty()

    private fun isMediaPath(path: String): Boolean {
        val ext = path.substringAfterLast('.', "").lowercase(Locale.US)
        return ext in setOf("mp4", "mkv", "webm", "flv", "ts", "mov", "m4a", "mp3", "flac", "aac", "wav")
    }

    fun buildPayload(
        item: DownloadItem,
        event: String,
        success: Boolean,
        outputs: List<String>,
        error: String,
        durationSec: Long = 0L,
    ): JSONObject {
        var metas = QueueStore.metaFromJson(item.metaJson)
        if (metas.isEmpty()) {
            val kind = if (item.isLive) "live" else "video"
            metas = listOf(
                MetaItem(
                    index = 1, kind = kind, title = item.title.ifBlank { item.input },
                    url = item.input,
                )
            )
        }
        val total = metas.size
        val failed = if (success) 0 else total
        val kinds = metas.map { it.kind.ifBlank { if (item.isLive) "live" else "video" } }.distinct()
        val payloadKind = when {
            kinds.size == 1 -> kinds.first()
            kinds.isNotEmpty() -> "mixed"
            else -> if (item.isLive) "live" else "video"
        }
        val mediaOutputs = outputs.filter { isMediaPath(it) }
        val itemsArr = JSONArray()
        metas.forEachIndexed { i, m ->
            val o = JSONObject()
            o.put("index", m.index.takeIf { it > 0 } ?: (i + 1))
            val kind = m.kind.ifBlank { if (item.isLive) "live" else "video" }
            o.put("kind", kind)
            val title = m.title.ifBlank { item.title.ifBlank { item.input } }
            o.put("title", title)
            var part = m.label.trim()
            if (part == "LIVE" || (m.bvid.isNotBlank() && part.equals(m.bvid, true))) part = ""
            if (part.isNotEmpty()) o.put("part", part)
            if (m.partTitle.isNotBlank() && m.partTitle != title) o.put("part_title", m.partTitle)
            if (m.owner.isNotBlank()) o.put("owner", m.owner)
            if (m.bvid.isNotBlank()) o.put("bvid", m.bvid)
            if (m.url.isNotBlank()) o.put("url", m.url) else if (item.input.isNotBlank()) o.put("url", item.input)
            val paths = when {
                outputs.isEmpty() -> emptyList()
                total == 1 -> outputs
                mediaOutputs.size >= total -> listOf(mediaOutputs.getOrNull(i) ?: "")
                outputs.size >= total -> listOf(outputs.getOrNull(i) ?: "")
                else -> outputs
            }.filter { it.isNotBlank() }
            if (paths.isNotEmpty()) {
                o.put("paths", JSONArray(paths))
                o.put("path", paths.first())
            }
            o.put("status", if (success) "success" else "failed")
            if (!success && error.isNotBlank()) o.put("error", error)
            if (kind == "live") {
                val live = JSONObject()
                if (m.liveRoomId > 0) live.put("room_id", m.liveRoomId)
                val anchor = m.liveAnchor.ifBlank { m.owner }
                if (anchor.isNotBlank()) live.put("anchor", anchor)
                val liveTitle = m.liveTitle.ifBlank { title }
                if (liveTitle.isNotBlank()) live.put("title", liveTitle)
                if (durationSec > 0) live.put("duration_sec", durationSec)
                o.put("live", live)
            }
            itemsArr.put(o)
        }
        val sdf = SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ssXXX", Locale.US).apply {
            timeZone = TimeZone.getDefault()
        }
        val payload = JSONObject()
            .put("event", event)
            .put("tool", "bili-dl")
            .put("success", success)
            .put("kind", payloadKind)
            .put("total", total)
            .put("failed", failed)
            .put("items", itemsArr)
            .put("timestamp", sdf.format(Date()))
        if (total == 1) payload.put("title", metas.first().title.ifBlank { item.title })
        if (!success && error.isNotBlank()) payload.put("error", error)
        return payload
    }

    /** Blocking send; call from an IO dispatcher. Failures are best-effort. */
    fun send(
        api: BilidlApi,
        settings: JSONObject,
        item: DownloadItem,
        event: String,
        success: Boolean,
        outputs: List<String>,
        error: String = "",
        durationSec: Long = 0L,
    ): Result<Unit> {
        if (!isEnabled(settings)) return Result.success(Unit)
        return runCatching {
            api.sendWebhook(buildPayload(item, event, success, outputs, error, durationSec).toString())
        }
    }
}

object LogsManager {
    fun cleanup(context: Context, retentionDays: Int) {
        val days = retentionDays.coerceIn(1, 365)
        val cutoff = System.currentTimeMillis() - days * 24L * 60L * 60L * 1000L
        val dir = AppPaths.logsDir(context)
        dir.listFiles()?.forEach { f ->
            if (f.isFile && f.lastModified() < cutoff) runCatching { f.delete() }
        }
    }

    fun clear(context: Context) {
        val dir = AppPaths.logsDir(context)
        dir.listFiles()?.forEach { f -> if (f.isFile) runCatching { f.delete() } }
    }

    fun recentLines(context: Context, items: List<DownloadItem>): String {
        val arr = JSONArray()
        var count = 0
        for (it in items) {
            arr.put(
                "[${it.localId}] ${it.title} | 状态=${it.state} | ${it.output.ifBlank { it.error.ifBlank { it.input } }}"
            )
            count++
            if (count >= 20) break
        }
        return arr.toString()
    }
}
