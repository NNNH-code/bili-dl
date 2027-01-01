package com.bilidl.app

import org.json.JSONObject
import java.util.Locale

enum class OutputFileState {
    UNKNOWN,
    PRESENT,
    MISSING,
    PARTIAL,
}

data class AccountItem(
    val id: String = "",
    val name: String = "",
    val label: String = "",
    val active: Boolean = false,
    val loggedIn: Boolean = true,
    val hasRefresh: Boolean = false,
    val savedAt: String = "",
)

data class AccountState(
    val loggedIn: Boolean = false,
    val uname: String = "",
    val mid: Long = 0L,
    val level: Int = 0,
    val vip: String = "",
    val face: String = "",
    val summary: String = "",
    val ffmpegOk: Boolean = false,
    val ffmpegVersion: String = "",
    val version: String = "0.0.1",
    val accounts: List<AccountItem> = emptyList(),
    val activeAccount: String = "",
    val activeLabel: String = "",
)

data class PageOption(
    val index: Int,
    val label: String,
    val partTitle: String,
    val title: String,
    val bvid: String = "",
    val url: String = "",
)

data class QualityOption(
    val qn: Int,
    val name: String,
    val width: Int = 0,
    val height: Int = 0,
    val fps: String = "",
    val codec: String = "",
    val bandwidth: Long = 0L,
) {
    val title: String get() = name.ifBlank { "画质 $qn" }

    val subtitle: String
        get() = buildList {
            if (width > 0 && height > 0) add("${width}×${height}")
            if (codec.isNotBlank()) add(codec)
            val f = fps.filter { it.isDigit() || it == '.' || it == '/' }
            if (f.isNotBlank() && f != "0/1" && f != "0") {
                val fpsText = if (f.contains('/')) {
                    val p = f.split('/')
                    val a = p.getOrNull(0)?.toDoubleOrNull() ?: 0.0
                    val b = p.getOrNull(1)?.toDoubleOrNull() ?: 0.0
                    if (b > 0) String.format(Locale.US, "%.0f fps", a / b) else ""
                } else "${f} fps"
                if (fpsText.isNotBlank()) add(fpsText)
            }
            if (bandwidth > 0) add(formatBitrate(bandwidth))
        }.joinToString(" · ")

    val fullLabel: String
        get() = if (subtitle.isBlank()) title else "$title  ·  $subtitle"
}

data class ProbeResult(
    val kind: String = "",
    val title: String = "",
    val owner: String = "",
    val cover: String = "",
    val desc: String = "",
    val pages: List<PageOption> = emptyList(),
    val taskIndex: Int = 0,
    val qualities: List<QualityOption> = emptyList(),
    val recommendedQn: Int = 0,
    val supported: Boolean = true,
    val isLive: Boolean = false,
    val isDrm: Boolean = false,
    val isPreview: Boolean = false,
    val durationMs: Long = 0L,
    val notices: List<String> = emptyList(),
    val bvid: String = "",
    val pageUrl: String = "",
    val liveRoomId: Long = 0L,
    val liveAnchor: String = "",
    val liveTitle: String = "",
) {
    val selectedPage: PageOption? get() = pages.getOrNull(taskIndex)
    val recommendedQuality: QualityOption?
        get() = qualities.firstOrNull { it.qn == recommendedQn } ?: qualities.firstOrNull()
}

data class ProbeUi(
    val input: String,
    val result: ProbeResult,
)

data class DownloadItem(
    val localId: Int,
    val jobId: String = "",
    val input: String,
    val title: String,
    val cover: String = "",
    val requestJson: String,
    val state: String = "queued",
    val stage: String = "",
    val label: String = "排队中",
    val percent: Int = 0,
    val item: Int = 0,
    val total: Int = 0,
    val bytes: Long = 0L,
    val totalBytes: Long = 0L,
    val speedBps: Long = 0L,
    val error: String = "",
    val output: String = "",
    val outputUri: String = "",
    val outputMime: String = "",
    val outputCount: Int = 0,
    val isLive: Boolean = false,
    val stagingDir: String = "",
    val elapsedMs: Long = 0L,
    val createdAt: Long = System.currentTimeMillis(),
    val cancelling: Boolean = false,
    val metaJson: String = "[]",
    val outputs: List<String> = emptyList(),
    val logPath: String = "",
    val fromSubscription: Boolean = false,
    val dedupeSkipped: Boolean = false,
) {
    val isActive: Boolean get() = state == "queued" || state == "starting" || state == "running"
    val isDone: Boolean get() = state == "done"
    val hasOutput: Boolean get() = outputUri.isNotBlank() || output.isNotBlank()
}

data class CaptchaData(
    val token: String,
    val gt: String,
    val challenge: String,
)

data class QrData(
    val url: String,
    val key: String,
)

data class QrPollData(
    val status: Int,
    val message: String,
    val account: AccountState? = null,
)

data class JobSnapshot(
    val jobId: String = "",
    val state: String = "running",
    val stage: String = "",
    val label: String = "",
    val percent: Int = 0,
    val item: Int = 0,
    val total: Int = 0,
    val bytes: Long = 0L,
    val totalBytes: Long = 0L,
    val speedBps: Long = 0L,
    val elapsedMs: Long = 0L,
    val error: String = "",
    val output: String = "",
    val done: Boolean = false,
    val dedupeSkipped: Boolean = false,
)

fun formatBytes(bytes: Long): String {
    if (bytes <= 0) return "0 B"
    val units = arrayOf("B", "KB", "MB", "GB", "TB")
    var v = bytes.toDouble()
    var i = 0
    while (v >= 1024.0 && i < units.lastIndex) {
        v /= 1024.0
        i++
    }
    return if (i == 0) "${bytes} B" else String.format(Locale.US, "%.1f %s", v, units[i])
}

fun formatBitrate(bps: Long): String {
    if (bps <= 0) return ""
    return if (bps >= 1_000_000) String.format(Locale.US, "%.1f Mbps", bps / 1_000_000.0)
    else String.format(Locale.US, "%.0f kbps", bps / 1000.0)
}

fun formatSpeed(bps: Long): String = if (bps <= 0) "" else "${formatBytes(bps)}/s"

fun formatDuration(ms: Long): String {
    if (ms <= 0) return ""
    val total = ms / 1000
    val h = total / 3600
    val m = (total % 3600) / 60
    val s = total % 60
    return if (h > 0) String.format(Locale.US, "%d:%02d:%02d", h, m, s)
    else String.format(Locale.US, "%02d:%02d", m, s)
}


data class MetaItem(
    val index: Int = 0,
    val kind: String = "video",
    val title: String = "",
    val label: String = "",
    val partTitle: String = "",
    val owner: String = "",
    val bvid: String = "",
    val url: String = "",
    val liveRoomId: Long = 0L,
    val liveAnchor: String = "",
    val liveTitle: String = "",
)

data class SettingsBundle(
    val settings: JSONObject,
    val defaults: JSONObject,
    val path: String,
)

data class SubscriptionItem(
    val id: String,
    val target: String,
    val title: String,
    val kind: String,
    val intervalMin: Int,
    val enabled: Boolean,
    val seenCount: Int,
    val lastCheckedUnix: Long,
    val lastStatus: String,
    val lastError: String,
    val lastNewCount: Int,
    val createdAtUnix: Long,
) {
    fun nextDueUnix(): Long = if (lastCheckedUnix <= 0L) 0L else lastCheckedUnix + intervalMin * 60L
    fun isDue(nowSec: Long = System.currentTimeMillis() / 1000L): Boolean =
        enabled && (lastCheckedUnix <= 0L || nowSec >= nextDueUnix())
}

data class SubNewItem(
    val id: String,
    val title: String,
    val url: String,
    val bvid: String = "",
)

data class SubCheckResult(
    val id: String,
    val title: String,
    val items: List<SubNewItem>,
    val totalFresh: Int,
    val truncated: Boolean,
)

data class BatchCookieResult(
    val total: Int,
    val succeeded: Int,
    val failed: Int,
    val errors: List<String>,
    val account: AccountState?,
)

data class JobLogChunk(
    val text: String,
    val offset: Long,
    val done: Boolean,
)

data class DiagnosticsResult(
    val path: String,
    val text: String,
)

data class LiveResidue(
    val id: String,
    val name: String,
    val dir: String,
    val root: String,
    val files: List<String>,
    val size: Long,
    val segments: Int,
    val modified: Long,
    val outputs: List<String> = emptyList(),
)

data class LiveResidueResult(
    val id: String,
    val name: String,
    val ok: Boolean,
    val outputs: List<String> = emptyList(),
    val error: String = "",
)

data class UpdateAsset(
    val name: String = "",
    val url: String = "",
    val size: Long = 0L,
    val sha256: String = "",
)

data class UpdateInfo(
    val currentVersion: String = "",
    val latestVersion: String = "",
    val hasUpdate: Boolean = false,
    val forceUpdate: Boolean = false,
    val manualUpdate: Boolean = false,
    val tagName: String = "",
    val releaseName: String = "",
    val htmlUrl: String = "",
    val notes: String = "",
    val publishedAt: String = "",
    val assets: List<UpdateAsset> = emptyList(),
)

data class AnnouncementData(
    val content: String = "",
    val sha256: String = "",
    val url: String = "",
)
