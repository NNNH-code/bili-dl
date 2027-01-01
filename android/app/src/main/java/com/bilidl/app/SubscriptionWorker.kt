package com.bilidl.app

import android.content.Context
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.io.File
import java.util.concurrent.TimeUnit

object SubscriptionScheduler {
    const val WORK_NAME = "bilidl-subscriptions"

    private fun nextDelaySeconds(context: Context): Long? {
        val api = BilidlApi(AppPaths.configPath(context), AppPaths.builtinFFmpeg(context))
        val subs = runCatching { api.subsList() }.getOrDefault(emptyList())
        val enabled = subs.filter { it.enabled }
        if (enabled.isEmpty()) return null
        val now = System.currentTimeMillis() / 1000L
        var earliest = Long.MAX_VALUE
        for (s in enabled) {
            val due = s.nextDueUnix()
            if (due <= now) return 60L
            if (due < earliest) earliest = due
        }
        if (earliest == Long.MAX_VALUE) return null
        return maxOf(60L, earliest - now)
    }

    /** Call from an IO thread after subscription/settings changes or app start. */
    fun reschedule(context: Context) {
        runCatching {
            val delaySec = nextDelaySeconds(context) ?: run {
                WorkManager.getInstance(context).cancelUniqueWork(WORK_NAME)
                return
            }
            val req = OneTimeWorkRequestBuilder<SubscriptionWorker>()
                .setInitialDelay(delaySec, TimeUnit.SECONDS)
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .build()
            // APPEND_OR_REPLACE never cancels an already-running check when the
            // user changes settings; the new schedule runs after it finishes.
            WorkManager.getInstance(context).beginUniqueWork(WORK_NAME, ExistingWorkPolicy.APPEND_OR_REPLACE, req).enqueue()
        }
    }

    /** Called from the worker itself: schedule after the current work finishes. */
    fun rescheduleAfterWork(context: Context, overrideDelaySec: Long? = null) {
        runCatching {
            val delaySec = overrideDelaySec ?: nextDelaySeconds(context) ?: run {
                WorkManager.getInstance(context).cancelUniqueWork(WORK_NAME)
                return
            }
            val req = OneTimeWorkRequestBuilder<SubscriptionWorker>()
                .setInitialDelay(maxOf(30L, delaySec), TimeUnit.SECONDS)
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .build()
            WorkManager.getInstance(context).beginUniqueWork(
                WORK_NAME, ExistingWorkPolicy.APPEND_OR_REPLACE, req
            ).enqueue()
        }
    }
}

class SubscriptionWorker(
    appContext: Context,
    params: WorkerParameters,
) : CoroutineWorker(appContext, params) {
    override suspend fun doWork(): Result = withContext(Dispatchers.IO) {
        val ctx = applicationContext
        runCatching {
            val api = BilidlApi(AppPaths.configPath(ctx), AppPaths.builtinFFmpeg(ctx))
            val bundle = api.settingsGet()
            val settings = bundle.settings
            api.ffmpegPath = AppPaths.effectiveFFmpeg(ctx, settings)
            LogsManager.cleanup(ctx, settings.getInt("advanced.log_retention_days", 30))
            val subs = api.subsList()
            val now = System.currentTimeMillis() / 1000L
            val due = subs.filter { it.enabled && it.isDue(now) }
            if (due.isEmpty()) {
                SubscriptionScheduler.rescheduleAfterWork(ctx)
                return@runCatching
            }
            // Do not compete with a foreground download; retry shortly.
            if (api.activeJobId().isNotBlank()) {
                SubscriptionScheduler.rescheduleAfterWork(ctx, 60L)
                return@runCatching
            }
            setForegroundSafe(ctx, "正在检查 ${due.size} 个订阅…")
            val subDir = StoragePublisher.sanitizeSubDir(settings.getStr("naming.default_dir", ""))
            val configuredConflict = settings.getStr("naming.conflict", "skip")
            SubscriptionGate.withLock {
            for ((idx, sub) in due.withIndex()) {
                if (api.activeJobId().isNotBlank()) break
                setForegroundSafe(ctx, "检查订阅 ${idx + 1}/${due.size}：${sub.title.take(24)}")
                val res = runCatching { api.subsCheck(sub.id) }.getOrNull() ?: continue
                if (res.items.isEmpty()) {
                    runCatching { api.subsTouch(sub.id, "") }
                    continue
                }
                val acked = ArrayList<String>()
                var failedStart = 0
                for ((j, item) in res.items.withIndex()) {
                    if (api.activeJobId().isNotBlank()) break
                    val target = item.url.ifBlank { item.bvid.ifBlank { sub.target } }
                    val localId = QueueStore.allocateId(ctx)
                    val workDir = File(AppPaths.stagingRoot(ctx), "job-$localId-${System.currentTimeMillis()}-$idx-$j").apply { mkdirs() }
                    val opts = TaskOptions.fromSettings(settings).copy(allPages = false, includeExtras = false)
                    val req = DownloadRequestFactory.build(
                        settings = settings,
                        opts = opts,
                        input = target,
                        taskIndex = 0,
                        taskIndices = emptyList(),
                        outputDir = workDir.absolutePath,
                        logDir = AppPaths.logsDir(ctx).absolutePath,
                        workRoot = workDir.absolutePath,
                        taskAll = false,
                        isLive = false,
                        forceAll = false,
                        subDir = subDir,
                    )
                    val meta = QueueStore.metaToJson(
                        listOf(
                            MetaItem(
                                index = 1,
                                kind = "video",
                                title = item.title,
                                owner = if (sub.kind == "up") sub.title else "",
                                bvid = item.bvid,
                                url = item.url.ifBlank { target },
                            )
                        )
                    )
                    val title = "订阅更新 · ${item.title}"
                    val placeholder = DownloadItem(
                        localId = localId,
                        input = target,
                        title = title,
                        requestJson = req.toString(),
                        state = "starting",
                        stage = "resolving",
                        label = "正在启动订阅下载…",
                        isLive = false,
                        stagingDir = workDir.absolutePath,
                        metaJson = meta,
                        fromSubscription = true,
                    )
                    // Publish the task into the shared queue before starting, so
                    // the foreground download list sees and can control it live.
                    QueueStore.upsert(ctx, placeholder, persist = true)
                    val started = runCatching { api.startDownload(req.toString()) }
                    if (started.isFailure) {
                        QueueStore.remove(ctx, localId, persist = true)
                        runCatching { workDir.deleteRecursively() }
                        if (SubscriptionAutomation.isBusyError(started.exceptionOrNull())) break
                        failedStart++
                        continue
                    }
                    val jobId = started.getOrThrow()
                    val logFile = File(AppPaths.logsDir(ctx), "$jobId.log").absolutePath
                    val afterStart = QueueStore.snapshot(ctx).firstOrNull { it.localId == localId }
                    if (afterStart == null || afterStart.state == "cancelled" || afterStart.cancelling) {
                        // User cancelled while the Worker was still starting the job.
                        runCatching { api.cancelJob(jobId) }
                        QueueStore.patch(ctx, localId, persist = true) {
                            it.copy(
                                state = "cancelled", stage = "cancelled", label = "已取消",
                                jobId = jobId, cancelling = false, speedBps = 0, logPath = logFile,
                            )
                        }
                        // Keep staging files so the user can retry/resume later.
                        continue
                    }
                    QueueStore.patch(ctx, localId, persist = true) {
                        it.copy(
                            jobId = jobId,
                            state = "running",
                            stage = "resolving",
                            label = "正在准备下载…",
                            error = "",
                            cancelling = false,
                            logPath = logFile,
                        )
                    }
                    val snap = pollJob(api, ctx, jobId, "下载订阅视频：${item.title.take(20)}") { progress ->
                        QueueStore.patch(ctx, localId, persist = false) { cur ->
                            if (cur.cancelling || cur.state == "cancelled") cur
                            else cur.copy(
                                state = if (progress.state == "running") "running" else cur.state,
                                stage = progress.stage,
                                label = progress.label.ifBlank { if (progress.stage == "recording") "录制直播中" else "下载中…" },
                                percent = if (progress.stage == "recording" && progress.percent < 0) 0 else progress.percent.coerceIn(0, 100),
                                item = progress.item,
                                total = progress.total,
                                bytes = progress.bytes,
                                totalBytes = progress.totalBytes,
                                speedBps = progress.speedBps,
                                elapsedMs = progress.elapsedMs,
                                error = "",
                            )
                        }
                    }
                    val latest = QueueStore.snapshot(ctx).firstOrNull { it.localId == localId } ?: placeholder
                    when (snap.state) {
                        "done" -> {
                            if (snap.dedupeSkipped) {
                                // Already in dedupe history: nothing was staged, so
                                // skip publishing and mark the subscription item seen.
                                runCatching { workDir.deleteRecursively() }
                                val skipped = latest.copy(
                                    state = "done", stage = "done", label = "已下载过，已跳过",
                                    percent = 100, bytes = snap.bytes, elapsedMs = snap.elapsedMs,
                                    speedBps = 0, error = "", output = "", outputUri = "",
                                    outputMime = "", outputCount = 0, outputs = emptyList(),
                                    cancelling = false, dedupeSkipped = true,
                                    logPath = logFile, jobId = jobId,
                                )
                                QueueStore.upsert(ctx, skipped, persist = true)
                                acked.add(item.id)
                            } else {
                            QueueStore.patch(ctx, localId, persist = true) {
                                it.copy(
                                    state = "running", stage = "publishing", label = "正在保存到系统 Download…",
                                    percent = 100, bytes = snap.bytes, elapsedMs = snap.elapsedMs,
                                    speedBps = 0, cancelling = false,
                                )
                            }
                            val conflict = StoragePublisher.conflictForRequest(req.toString(), configuredConflict)
                            val pubResult = runCatching { StoragePublisher.publishDirectory(ctx, workDir, subDir, conflict) }
                            val pub = pubResult.getOrNull()
                            if (!pub.isNullOrEmpty()) {
                                val primary = pub.firstOrNull { it.isMedia } ?: pub.first()
                                val paths = pub.map { it.displayPath }
                                val doneItem = latest.copy(
                                    state = "done", stage = "done", label = "下载完成",
                                    percent = 100, bytes = snap.bytes, elapsedMs = snap.elapsedMs,
                                    speedBps = 0, error = "",
                                    output = primary.displayPath, outputUri = primary.uri,
                                    outputMime = primary.mime, outputCount = pub.size,
                                    cancelling = false, outputs = paths, logPath = logFile,
                                    jobId = jobId,
                                )
                                QueueStore.upsert(ctx, doneItem, persist = true)
                                runCatching { api.commitHistory(jobId, StoragePublisher.historyPathJson(ctx, pub)) }
                                // Only acknowledge an entry after its files were
                                // atomically published; failures stay unseen and retry.
                                acked.add(item.id)
                                WebhookSender.send(
                                    api, settings, doneItem, "download_complete", true, paths, "",
                                    snap.elapsedMs / 1000L,
                                )
                                Notifications.notifyDone(
                                    ctx, "订阅更新已下载", item.title, primary.uri, primary.mime,
                                )
                            } else {
                                val err = "保存到系统 Download 失败：" + (pubResult.exceptionOrNull()?.message ?: "未生成文件")
                                val failed = latest.copy(
                                    state = "failed", stage = "error", label = "保存失败", error = err,
                                    elapsedMs = snap.elapsedMs, bytes = snap.bytes, cancelling = false,
                                    logPath = logFile, jobId = jobId,
                                )
                                QueueStore.upsert(ctx, failed, persist = true)
                                // Keep staging files so the user can retry the publish step.
                                WebhookSender.send(api, settings, failed, "download_failed", false, emptyList(), err)
                                Notifications.notifyDone(ctx, "订阅更新保存失败", "$item.title\n$err", error = true)
                            }
                            }
                        }
                        "failed" -> {
                            val err = snap.error.ifBlank { "下载失败" }
                            val failed = latest.copy(
                                state = "failed", stage = snap.stage, label = snap.label.ifBlank { "下载失败" },
                                error = err, elapsedMs = snap.elapsedMs, bytes = snap.bytes,
                                cancelling = false, logPath = logFile, jobId = jobId,
                            )
                            QueueStore.upsert(ctx, failed, persist = true)
                            // Preserve staging for retry/resume; user can remove the task to clean it.
                            WebhookSender.send(api, settings, failed, "download_failed", false, emptyList(), err)
                            Notifications.notifyDone(ctx, "订阅更新下载失败", "${item.title}\n${err.take(120)}", error = true)
                        }
                        "cancelled" -> {
                            acked.add(item.id)
                            val cancelled = latest.copy(
                                state = "cancelled", stage = "cancelled", label = "已取消", error = "",
                                elapsedMs = snap.elapsedMs, bytes = snap.bytes, speedBps = 0,
                                cancelling = false, outputs = emptyList(), logPath = logFile, jobId = jobId,
                            )
                            QueueStore.upsert(ctx, cancelled, persist = true)
                            // Preserve staging for retry/resume; explicit removal deletes it.
                            runCatching {
                                WebhookSender.send(api, settings, cancelled, "download_failed", false, emptyList(), "已取消下载")
                            }
                        }
                        else -> {
                            val err = snap.error.ifBlank { "任务已结束" }
                            val failed = latest.copy(
                                state = "failed", stage = snap.stage, label = snap.label.ifBlank { "任务已结束" },
                                error = err, elapsedMs = snap.elapsedMs, bytes = snap.bytes,
                                cancelling = false, logPath = logFile, jobId = jobId,
                            )
                            QueueStore.upsert(ctx, failed, persist = true)
                            // Preserve staging for retry/resume; user can remove the task to clean it.
                            WebhookSender.send(api, settings, failed, "download_failed", false, emptyList(), err)
                            Notifications.notifyDone(ctx, "订阅更新下载失败", "${item.title}\n${err.take(120)}", error = true)
                        }
                    }
                }
                if (acked.isNotEmpty()) {
                    val extra = if (failedStart > 0) "；${failedStart} 个启动失败，稍后重试" else ""
                    val status = "发现 ${res.totalFresh} 个新视频，已加入 ${acked.size} 个$extra"
                    runCatching { api.subsAck(sub.id, acked, status) }
                }
            }
            }
            SubscriptionScheduler.rescheduleAfterWork(ctx)
        }.onFailure {
            SubscriptionScheduler.rescheduleAfterWork(ctx, 120L)
        }
        Result.success()
    }

    private suspend fun setForegroundSafe(ctx: Context, text: String) {
        runCatching { setForeground(Notifications.foregroundInfo(ctx, text)) }
    }

    private suspend fun pollJob(
        api: BilidlApi,
        ctx: Context,
        jobId: String,
        label: String,
        onProgress: (JobSnapshot) -> Unit = {},
    ): JobSnapshot {
        var lastForeground = 0L
        var failures = 0
        var lastError = ""
        suspend fun pollOnce(): JobSnapshot? = runCatching { api.pollJob(jobId) }
            .onSuccess { failures = 0 }
            .onFailure { failures++; lastError = it.message ?: "无法连接任务服务" }
            .getOrNull()

        var initial = pollOnce()
        while (initial == null && failures < 8) {
            delay(500)
            initial = pollOnce()
        }
        val first = initial ?: return JobSnapshot(
            jobId = jobId, state = "poll_failed", stage = "error",
            label = "任务状态查询失败", error = "$lastError（临时文件已保留，可重试）",
        )
        var snap: JobSnapshot = first
        onProgress(snap)
        while (snap.state == "running") {
            delay(450)
            val now = System.currentTimeMillis()
            if (now - lastForeground > 2500) {
                lastForeground = now
                val pct = snap.percent.coerceIn(0, 100)
                val text = "$label ${if (pct > 0) "$pct%" else snap.label}"
                setForegroundSafe(ctx, text)
            }
            val next = pollOnce()
            if (next == null) {
                if (failures >= 8) {
                    return JobSnapshot(
                        jobId = jobId, state = "poll_failed", stage = "error",
                        label = "任务状态查询失败", error = "$lastError（临时文件已保留，可重试）",
                        bytes = snap.bytes, elapsedMs = snap.elapsedMs,
                    )
                }
                continue
            }
            snap = next
            onProgress(snap)
        }
        return snap
    }
}

object SubscriptionAutomation {
    fun isBusyError(t: Throwable?): Boolean {
        val msg = t?.message.orEmpty()
        return msg.contains("已有下载任务") || msg.contains("正在进行")
    }
}

/** Serializes foreground subscription checks with the background WorkManager worker. */
object SubscriptionGate {
    private val mutex = Mutex()
    suspend fun <T> withLock(block: suspend () -> T): T = mutex.withLock { block() }
    fun tryLock(): Boolean = mutex.tryLock()
    fun unlock() {
        if (mutex.isLocked) mutex.unlock()
    }
}
