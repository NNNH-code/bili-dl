package com.bilidl.app

import android.content.Context
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream

/**
 * Single in-process source of truth for the download queue.
 *
 * Both the foreground ViewModel pump and the background subscription Worker
 * read and mutate the same list, persisted to queue.json. Every mutation is
 * serialized and updates [items], so a task started by the background Worker
 * appears live in the foreground download list (and can be cancelled, retried
 * or cleared there just like a manually started task).
 */
object QueueStore {
    private val lock = Any()
    private val _items = MutableStateFlow<List<DownloadItem>>(emptyList())
    val items: StateFlow<List<DownloadItem>> = _items
    private var loadedPath: String? = null
    private var nextIdValue = 0

    fun ensureLoaded(context: Context) {
        val file = AppPaths.queueFile(context)
        val path = file.absolutePath
        synchronized(lock) {
            if (loadedPath == path) return
            loadedPath = path
            val loaded = load(file)
            _items.value = loaded
            nextIdValue = loaded.maxOfOrNull { it.localId } ?: 0
        }
    }

    fun observe(context: Context): StateFlow<List<DownloadItem>> {
        ensureLoaded(context)
        return _items
    }

    fun snapshot(context: Context): List<DownloadItem> {
        ensureLoaded(context)
        return _items.value
    }

    /** Allocates a positive local id shared by foreground and background tasks. */
    fun allocateId(context: Context): Int {
        ensureLoaded(context)
        synchronized(lock) {
            val maxExisting = _items.value.maxOfOrNull { it.localId } ?: 0
            nextIdValue = maxOf(nextIdValue, maxExisting) + 1
            if (nextIdValue <= 0) nextIdValue = 1
            return nextIdValue
        }
    }

    fun mutate(
        context: Context,
        persist: Boolean = true,
        transform: (List<DownloadItem>) -> List<DownloadItem>,
    ): List<DownloadItem> {
        ensureLoaded(context)
        synchronized(lock) {
            val next = transform(_items.value)
            _items.value = next
            nextIdValue = maxOf(nextIdValue, next.maxOfOrNull { it.localId } ?: 0)
            if (persist) {
                loadedPath?.let { save(File(it), next) }
            }
            return next
        }
    }

    fun replace(context: Context, items: List<DownloadItem>, persist: Boolean = true) {
        mutate(context, persist) { items }
    }

    fun add(context: Context, item: DownloadItem, persist: Boolean = true) {
        mutate(context, persist) { listOf(item) + it }
    }

    fun upsert(context: Context, item: DownloadItem, persist: Boolean = true) {
        mutate(context, persist) { existing ->
            val idx = existing.indexOfFirst { it.localId == item.localId }
            if (idx < 0) listOf(item) + existing
            else existing.toMutableList().also { it[idx] = item }
        }
    }

    fun patch(
        context: Context,
        localId: Int,
        persist: Boolean = false,
        transform: (DownloadItem) -> DownloadItem,
    ) {
        mutate(context, persist) { existing ->
            existing.map { if (it.localId == localId) transform(it) else it }
        }
    }

    fun remove(context: Context, localId: Int, persist: Boolean = true) {
        mutate(context, persist) { existing -> existing.filterNot { it.localId == localId } }
    }

    fun saveNow(context: Context) {
        ensureLoaded(context)
        synchronized(lock) {
            loadedPath?.let { save(File(it), _items.value) }
        }
    }
    // Called while holding [lock]. Writes a unique temp file, fsyncs it, keeps
    // the previous queue as .bak, then atomically renames over queue.json.
    // The old file is never deleted before the replacement is durable.
    fun save(file: File, items: List<DownloadItem>) {
        val arr = JSONArray()
        items.forEach { arr.put(itemToJson(it)) }
        val parent = file.parentFile ?: return
        runCatching {
            parent.mkdirs()
            val tmp = File.createTempFile(file.name + ".", ".tmp", parent)
            try {
                FileOutputStream(tmp).use { out ->
                    out.write(arr.toString().toByteArray(Charsets.UTF_8))
                    out.flush()
                    out.fd.sync()
                }
                if (file.exists()) {
                    val bak = File(parent, file.name + ".bak")
                    val bakTmp = File.createTempFile(file.name + ".", ".bak.tmp", parent)
                    file.copyTo(bakTmp, overwrite = true)
                    bakTmp.renameTo(bak)
                }
                // On Android/Linux rename(2) atomically replaces an existing file.
                if (!tmp.renameTo(file)) {
                    // Extremely unlikely on the same filesystem; keep the backup
                    // and only then fall back to delete+rename.
                    if (file.exists() && !file.delete()) error("无法替换队列文件")
                    if (!tmp.renameTo(file)) error("无法写入队列文件")
                }
            } finally {
                if (tmp.exists()) tmp.delete()
            }
        }
    }

    private fun parseQueue(file: File): List<DownloadItem>? {
        if (!file.exists()) return null
        return runCatching {
            val arr = JSONArray(file.readText())
            val out = ArrayList<DownloadItem>()
            for (i in 0 until arr.length()) {
                val o = arr.optJSONObject(i) ?: continue
                out.add(itemFromJson(o))
            }
            out
        }.getOrNull()
    }

    fun load(file: File): List<DownloadItem> {
        parseQueue(file)?.let { return it }
        val bak = File(file.parentFile, file.name + ".bak")
        parseQueue(bak)?.let { return it }
        // Preserve an unreadable queue for manual recovery instead of silently
        // overwriting it with an empty list on the next save.
        if (file.exists() && file.length() > 0) {
            runCatching {
                val quarantine = File(file.parentFile, file.name + ".corrupt-" + System.currentTimeMillis())
                file.copyTo(quarantine, overwrite = true)
            }
        }
        return emptyList()
    }

    fun itemToJson(it: DownloadItem): JSONObject = JSONObject()
        .put("localId", it.localId)
        .put("jobId", it.jobId)
        .put("input", it.input)
        .put("title", it.title)
        .put("cover", it.cover)
        .put("requestJson", it.requestJson)
        .put("state", it.state)
        .put("stage", it.stage)
        .put("label", it.label)
        .put("percent", it.percent)
        .put("item", it.item)
        .put("total", it.total)
        .put("bytes", it.bytes)
        .put("totalBytes", it.totalBytes)
        .put("speedBps", it.speedBps)
        .put("error", it.error)
        .put("output", it.output)
        .put("outputUri", it.outputUri)
        .put("outputMime", it.outputMime)
        .put("outputCount", it.outputCount)
        .put("isLive", it.isLive)
        .put("stagingDir", it.stagingDir)
        .put("elapsedMs", it.elapsedMs)
        .put("createdAt", it.createdAt)
        .put("cancelling", it.cancelling)
        .put("metaJson", it.metaJson)
        .put("outputs", JSONArray(it.outputs))
        .put("logPath", it.logPath)
        .put("fromSubscription", it.fromSubscription)
        .put("dedupeSkipped", it.dedupeSkipped)

    fun itemFromJson(o: JSONObject): DownloadItem {
        val outputs = ArrayList<String>()
        o.optJSONArray("outputs")?.let { arr ->
            for (i in 0 until arr.length()) arr.optString(i, "").takeIf { it.isNotBlank() }?.let { outputs.add(it) }
        }
        return DownloadItem(
            localId = o.optInt("localId", 0),
            jobId = o.optString("jobId", ""),
            input = o.optString("input", ""),
            title = o.optString("title", ""),
            cover = o.optString("cover", ""),
            requestJson = o.optString("requestJson", "{}"),
            state = o.optString("state", "queued"),
            stage = o.optString("stage", ""),
            label = o.optString("label", "排队中"),
            percent = o.optInt("percent", 0),
            item = o.optInt("item", 0),
            total = o.optInt("total", 0),
            bytes = o.optLong("bytes", 0L),
            totalBytes = o.optLong("totalBytes", 0L),
            speedBps = o.optLong("speedBps", 0L),
            error = o.optString("error", ""),
            output = o.optString("output", ""),
            outputUri = o.optString("outputUri", ""),
            outputMime = o.optString("outputMime", ""),
            outputCount = o.optInt("outputCount", 0),
            isLive = o.optBoolean("isLive", false),
            stagingDir = o.optString("stagingDir", ""),
            elapsedMs = o.optLong("elapsedMs", 0L),
            createdAt = o.optLong("createdAt", System.currentTimeMillis()),
            cancelling = o.optBoolean("cancelling", false),
            metaJson = o.optString("metaJson", "[]"),
            outputs = outputs,
            logPath = o.optString("logPath", ""),
            fromSubscription = o.optBoolean("fromSubscription", false),
            dedupeSkipped = o.optBoolean("dedupeSkipped", false),
        )
    }

    fun metaToJson(items: List<MetaItem>): String {
        val arr = JSONArray()
        items.forEach { m ->
            arr.put(
                JSONObject()
                    .put("index", m.index)
                    .put("kind", m.kind)
                    .put("title", m.title)
                    .put("label", m.label)
                    .put("partTitle", m.partTitle)
                    .put("owner", m.owner)
                    .put("bvid", m.bvid)
                    .put("url", m.url)
                    .put("liveRoomId", m.liveRoomId)
                    .put("liveAnchor", m.liveAnchor)
                    .put("liveTitle", m.liveTitle)
            )
        }
        return arr.toString()
    }

    fun metaFromJson(raw: String): List<MetaItem> {
        return runCatching {
            val arr = JSONArray(raw.ifBlank { "[]" })
            val out = ArrayList<MetaItem>()
            for (i in 0 until arr.length()) {
                val o = arr.optJSONObject(i) ?: continue
                out.add(
                    MetaItem(
                        index = o.optInt("index", i + 1),
                        kind = o.optString("kind", "video"),
                        title = o.optString("title", ""),
                        label = o.optString("label", ""),
                        partTitle = o.optString("partTitle", ""),
                        owner = o.optString("owner", ""),
                        bvid = o.optString("bvid", ""),
                        url = o.optString("url", ""),
                        liveRoomId = o.optLong("liveRoomId", 0L),
                        liveAnchor = o.optString("liveAnchor", ""),
                        liveTitle = o.optString("liveTitle", ""),
                    )
                )
            }
            out
        }.getOrDefault(emptyList())
    }
}
