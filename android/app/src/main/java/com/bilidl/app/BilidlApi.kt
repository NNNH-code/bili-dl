package com.bilidl.app

import com.bilidl.mobile.Mobile
import org.json.JSONArray
import org.json.JSONObject

class ApiException(message: String) : Exception(message)

class BilidlApi(
    private val configPath: String,
    var ffmpegPath: String,
) {
    private fun call(raw: String): JSONObject {
        val obj = try {
            JSONObject(raw)
        } catch (e: Exception) {
            throw ApiException("服务返回数据异常")
        }
        if (!obj.optBoolean("ok", false)) {
            throw ApiException(obj.text("error").ifBlank { "操作失败，请稍后重试" })
        }
        return obj
    }

    fun status(): AccountState = call(Mobile.status(configPath, ffmpegPath)).toAccount()

    fun importCookie(raw: String): AccountState =
        call(Mobile.importCookie(configPath, ffmpegPath, raw)).toAccount()

    fun logout(): AccountState = call(Mobile.logout(configPath, ffmpegPath)).toAccount()

    fun refreshCookie(): AccountState = call(Mobile.refreshCookie(configPath, ffmpegPath)).toAccount()

    fun useAccount(ref: String): AccountState =
        call(Mobile.useAccount(configPath, ffmpegPath, ref)).toAccount()

    fun removeAccount(ref: String): AccountState =
        call(Mobile.removeAccount(configPath, ffmpegPath, ref)).toAccount()

    fun logoutAll(): AccountState =
        call(Mobile.logoutAll(configPath, ffmpegPath)).toAccount()

    fun qrStart(): QrData {
        val o = call(Mobile.qrStart(configPath, ffmpegPath))
        return QrData(url = o.text("url"), key = o.text("key"))
    }

    fun qrPoll(key: String): QrPollData {
        val o = call(Mobile.qrPoll(configPath, ffmpegPath, key))
        val acc = if (o.optBoolean("logged_in", false)) o.toAccount() else null
        return QrPollData(
            status = o.optInt("status", -1),
            message = o.text("message"),
            account = acc,
        )
    }

    fun smsCaptcha(): CaptchaData {
        val o = call(Mobile.smsCaptcha(configPath, ffmpegPath))
        return CaptchaData(
            token = o.text("token"),
            gt = o.text("gt"),
            challenge = o.text("challenge"),
        )
    }

    fun smsSend(
        phone: String,
        cid: String,
        token: String,
        challenge: String,
        validate: String,
        seccode: String,
    ): String {
        val o = call(
            Mobile.smsSend(configPath, ffmpegPath, phone, cid, token, challenge, validate, seccode)
        )
        return o.text("captcha_key")
    }

    fun smsVerify(phone: String, cid: String, code: String, captchaKey: String): AccountState {
        val o = call(Mobile.smsVerify(configPath, ffmpegPath, phone, cid, code, captchaKey))
        return o.toAccount()
    }

    fun probe(input: String, taskIndex: Int): ProbeResult {
        val o = call(Mobile.probe(configPath, ffmpegPath, input, taskIndex.toLong()))
        val pages = ArrayList<PageOption>()
        o.optJSONArray("pages")?.let { arr ->
            for (i in 0 until arr.length()) {
                val p = arr.optJSONObject(i) ?: continue
                pages.add(
                    PageOption(
                        index = p.optInt("index", i),
                        label = p.text("label"),
                        partTitle = p.text("part_title"),
                        title = p.text("title"),
                        bvid = p.text("bvid"),
                        url = p.text("url"),
                    )
                )
            }
        }
        val qualities = ArrayList<QualityOption>()
        o.optJSONArray("qualities")?.let { arr ->
            for (i in 0 until arr.length()) {
                val q = arr.optJSONObject(i) ?: continue
                qualities.add(
                    QualityOption(
                        qn = q.optInt("qn", 0),
                        name = q.text("name"),
                        width = q.optInt("width", 0),
                        height = q.optInt("height", 0),
                        fps = q.text("fps"),
                        codec = q.text("codec"),
                        bandwidth = q.optLong("bandwidth", 0L),
                    )
                )
            }
        }
        val notices = ArrayList<String>()
        o.optJSONArray("notices")?.let { arr ->
            for (i in 0 until arr.length()) {
                val n = arr.optString(i, "")
                if (n.isNotBlank()) notices.add(n)
            }
        }
        val notice = o.text("notice")
        if (notice.isNotBlank() && notices.none { it == notice }) notices.add(notice)
        return ProbeResult(
            kind = o.text("kind"),
            title = o.text("title"),
            owner = o.text("owner"),
            cover = o.text("cover"),
            desc = o.text("desc"),
            pages = pages,
            taskIndex = o.optInt("task_index", 0),
            qualities = qualities,
            recommendedQn = o.optInt("recommended_qn", 0),
            supported = o.optBoolean("supported", true),
            isLive = o.optBoolean("is_live", false),
            isDrm = o.optBoolean("is_drm", false),
            isPreview = o.optBoolean("is_preview", false),
            durationMs = o.optLong("duration_ms", 0L),
            notices = notices,
            bvid = o.text("bvid"),
            pageUrl = o.text("page_url"),
            liveRoomId = o.optLong("live_room_id", 0L),
            liveAnchor = o.text("live_anchor"),
            liveTitle = o.text("live_title"),
        )
    }

    fun startDownload(requestJson: String): String {
        val o = call(Mobile.startDownload(configPath, ffmpegPath, requestJson))
        return o.text("job_id")
    }

    fun pollJob(jobId: String): JobSnapshot {
        val o = call(Mobile.pollJob(jobId))
        return JobSnapshot(
            jobId = o.text("job_id").ifBlank { jobId },
            state = o.text("state").ifBlank { "running" },
            stage = o.text("stage"),
            label = o.text("label"),
            percent = o.optInt("percent", 0),
            item = o.optInt("item", 0),
            total = o.optInt("total", 0),
            bytes = o.optLong("bytes", 0L),
            totalBytes = o.optLong("total_bytes", 0L),
            speedBps = o.optLong("speed_bps", 0L),
            elapsedMs = o.optLong("elapsed_ms", 0L),
            error = o.text("error"),
            output = o.text("output"),
            done = o.optBoolean("done", false),
            dedupeSkipped = o.optBoolean("dedupe_skipped", false),
        )
    }

    fun cancelJob(jobId: String) {
        call(Mobile.cancelJob(jobId))
    }

    fun commitHistory(jobId: String, publishedPathsJson: String = "{}") {
        if (jobId.isBlank()) return
        call(Mobile.commitHistory(jobId, publishedPathsJson))
    }

    fun clearHistory(): Int {
        val o = call(Mobile.clearHistory(configPath, ffmpegPath))
        return o.optInt("cleared", 0)
    }

    fun activeJobId(): String {
        val o = call(Mobile.activeJobInfo())
        return if (o.optBoolean("active", false)) o.text("job_id") else ""
    }

    fun jobLog(jobId: String, logDir: String, offset: Long): JobLogChunk {
        val o = call(Mobile.jobLog(jobId, logDir, offset))
        return JobLogChunk(
            text = o.text("text"),
            offset = o.optLong("offset", offset),
            done = o.optBoolean("done", true),
        )
    }

    fun sendWebhook(payloadJson: String) {
        call(Mobile.sendWebhook(configPath, ffmpegPath, payloadJson))
    }

    fun settingsGet(): SettingsBundle = call(Mobile.settingsGet(configPath)).toSettingsBundle()

    fun settingsSave(settingsJson: String): SettingsBundle =
        call(Mobile.settingsSave(configPath, ffmpegPath, settingsJson)).toSettingsBundle()

    fun extractTargets(text: String): List<String> {
        val o = call(Mobile.extractTargets(text))
        val out = ArrayList<String>()
        o.optJSONArray("targets")?.let { arr ->
            for (i in 0 until arr.length()) arr.optString(i, "").takeIf { it.isNotBlank() }?.let { out.add(it) }
        }
        return out
    }

    fun importCookiesBatch(content: String): BatchCookieResult {
        val o = try {
            JSONObject(Mobile.importCookiesBatch(configPath, ffmpegPath, content))
        } catch (e: Exception) {
            throw ApiException("服务返回数据异常")
        }
        val errors = ArrayList<String>()
        o.optJSONArray("results")?.let { arr ->
            for (i in 0 until arr.length()) {
                val r = arr.optJSONObject(i) ?: continue
                if (!r.optBoolean("ok", false)) {
                    errors.add("第 ${r.optInt("index", i + 1)} 个：${r.text("error").ifBlank { "导入失败" }}")
                }
            }
        }
        if (!o.optBoolean("ok", false) && o.optInt("total", 0) == 0) {
            throw ApiException(o.text("error").ifBlank { "导入失败" })
        }
        val account = if (o.has("accounts") || o.has("logged_in")) o.toAccount() else null
        return BatchCookieResult(
            total = o.optInt("total", 0),
            succeeded = o.optInt("succeeded", 0),
            failed = o.optInt("failed", 0),
            errors = errors,
            account = account,
        )
    }

    fun diagnosticsExport(outDir: String, logsDir: String, recentJson: String): DiagnosticsResult {
        val o = call(Mobile.diagnosticsExport(configPath, ffmpegPath, outDir, logsDir, recentJson))
        return DiagnosticsResult(path = o.text("path"), text = o.text("text"))
    }

    fun subsList(): List<SubscriptionItem> = call(Mobile.subsList(configPath)).toSubs()

    fun subsAdd(target: String, intervalMin: Int): List<SubscriptionItem> =
        call(Mobile.subsAdd(configPath, ffmpegPath, target, intervalMin.toLong())).toSubs()

    fun subsSet(id: String, enabled: Boolean, intervalMin: Int): List<SubscriptionItem> =
        call(Mobile.subsSet(configPath, id, enabled, intervalMin.toLong())).toSubs()

    fun subsDelete(id: String): List<SubscriptionItem> =
        call(Mobile.subsDelete(configPath, id)).toSubs()

    fun subsCheck(id: String): SubCheckResult {
        val o = call(Mobile.subsCheck(configPath, ffmpegPath, id))
        val items = ArrayList<SubNewItem>()
        o.optJSONArray("new_items")?.let { arr ->
            for (i in 0 until arr.length()) {
                val it = arr.optJSONObject(i) ?: continue
                items.add(
                    SubNewItem(
                        id = it.text("id"),
                        title = it.text("title"),
                        url = it.text("url"),
                        bvid = it.text("bvid"),
                    )
                )
            }
        }
        return SubCheckResult(
            id = o.text("id").ifBlank { id },
            title = o.text("title"),
            items = items,
            totalFresh = o.optInt("total_fresh", items.size),
            truncated = o.optBoolean("truncated", false),
        )
    }

    fun subsAck(id: String, ids: List<String>, status: String): List<SubscriptionItem> {
        val arr = JSONArray()
        ids.forEach { arr.put(it) }
        return call(Mobile.subsAck(configPath, id, arr.toString(), status)).toSubs()
    }

    fun subsTouch(id: String, error: String): List<SubscriptionItem> =
        call(Mobile.subsTouch(configPath, id, error)).toSubs()

    fun fetchAnnouncement(): AnnouncementData {
        val o = call(Mobile.fetchAnnouncement())
        val a = o.optJSONObject("announcement") ?: JSONObject()
        return AnnouncementData(
            content = a.optString("content", ""),
            sha256 = a.optString("sha256", ""),
            url = a.optString("url", ""),
        )
    }

    fun checkUpdate(currentVersion: String): UpdateInfo {
        val o = call(Mobile.checkUpdate(currentVersion))
        val i = o.optJSONObject("info") ?: JSONObject()
        val assets = ArrayList<UpdateAsset>()
        i.optJSONArray("assets")?.let { arr ->
            for (n in 0 until arr.length()) {
                val a = arr.optJSONObject(n) ?: continue
                assets.add(
                    UpdateAsset(
                        name = a.optString("name", ""),
                        url = a.optString("url", ""),
                        size = a.optLong("size", 0L),
                        sha256 = a.optString("sha256", ""),
                    )
                )
            }
        }
        return UpdateInfo(
            currentVersion = i.optString("current_version", currentVersion),
            latestVersion = i.optString("latest_version", ""),
            hasUpdate = i.optBoolean("has_update", false),
            forceUpdate = i.optBoolean("force_update", false),
            manualUpdate = i.optBoolean("manual_update", false),
            tagName = i.optString("tag_name", ""),
            releaseName = i.optString("release_name", ""),
            htmlUrl = i.optString("html_url", ""),
            notes = i.optString("notes", ""),
            publishedAt = i.optString("published_at", ""),
            assets = assets,
        )
    }
}

private fun JSONObject.toSettingsBundle(): SettingsBundle = SettingsBundle(
    settings = optJSONObject("settings") ?: JSONObject(),
    defaults = optJSONObject("defaults") ?: JSONObject(),
    path = text("path"),
)

private fun JSONObject.toSubs(): List<SubscriptionItem> {
    val out = ArrayList<SubscriptionItem>()
    optJSONArray("subscriptions")?.let { arr ->
        for (i in 0 until arr.length()) {
            val o = arr.optJSONObject(i) ?: continue
            out.add(
                SubscriptionItem(
                    id = o.text("id"),
                    target = o.text("target"),
                    title = o.text("title"),
                    kind = o.text("kind"),
                    intervalMin = o.optInt("interval_min", 30),
                    enabled = o.optBoolean("enabled", true),
                    seenCount = o.optInt("seen_count", 0),
                    lastCheckedUnix = o.optLong("last_checked_unix", 0L),
                    lastStatus = o.text("last_status"),
                    lastError = o.text("last_error"),
                    lastNewCount = o.optInt("last_new_count", 0),
                    createdAtUnix = o.optLong("created_at_unix", 0L),
                )
            )
        }
    }
    return out
}

private fun JSONObject.text(key: String): String {
    val v = opt(key)
    return if (v == null || v == JSONObject.NULL) "" else v.toString()
}

private fun JSONObject.toAccount(): AccountState {
    val ff = text("ffmpeg_version")
    // ffmpeg_version may be "path (version)"; show only version part when possible.
    val ffShort = Regex("\\(([^()]*)\\)\\s*$").find(ff)?.groupValues?.getOrNull(1) ?: ff
    val accounts = ArrayList<AccountItem>()
    optJSONArray("accounts")?.let { arr ->
        for (i in 0 until arr.length()) {
            val item = arr.optJSONObject(i) ?: continue
            accounts.add(
                AccountItem(
                    id = item.text("id"),
                    name = item.text("name"),
                    label = item.text("label"),
                    active = item.optBoolean("active", false),
                    loggedIn = item.optBoolean("logged_in", true),
                    hasRefresh = item.optBoolean("has_refresh", false),
                    savedAt = item.text("saved_at"),
                )
            )
        }
    }
    return AccountState(
        loggedIn = optBoolean("logged_in", false),
        uname = text("uname"),
        mid = optLong("mid", 0L),
        level = optInt("level", 0),
        vip = text("vip"),
        face = text("face"),
        summary = text("summary"),
        ffmpegOk = optBoolean("ffmpeg_ok", false),
        ffmpegVersion = ffShort,
        version = text("version").ifBlank { "0.0.10" },
        accounts = accounts,
        activeAccount = text("active_account"),
        activeLabel = text("active_label"),
    )
}
