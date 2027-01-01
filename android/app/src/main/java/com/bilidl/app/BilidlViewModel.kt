package com.bilidl.app

import android.app.Application
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.IOException

class BilidlViewModel(app: Application) : AndroidViewModel(app) {
    private val configPath: String = AppPaths.configPath(app)
    private val builtinFFmpeg: String = AppPaths.builtinFFmpeg(app)
    private val stagingRoot: File = AppPaths.stagingRoot(app)
    private val logsDir: File = AppPaths.logsDir(app)
    private val diagnosticsDir: File = AppPaths.diagnosticsDir(app)
    private val appContext: Application = app
    private val api = BilidlApi(configPath, builtinFFmpeg)
    private var healthChecked = false

    var account by mutableStateOf(AccountState())
        private set
    var accountLoading by mutableStateOf(true)
        private set
    var loginBusy by mutableStateOf(false)
        private set
    var uiMessage by mutableStateOf<String?>(null)

    // Settings
    var settings by mutableStateOf(JSONObject())
        private set
    var settingsDefaults by mutableStateOf(JSONObject())
        private set
    var settingsPath by mutableStateOf("")
        private set
    var settingsLoaded by mutableStateOf(false)
        private set
    var settingsSaving by mutableStateOf(false)
        private set
    var settingsRevision by mutableIntStateOf(0)
    private var settingsSaveJob: Job? = null
    private var pendingSettingsDraft: JSONObject? = null
    private var pendingSettingsToast: String? = null
    private var pendingSettingsForceReset: Boolean = false
        private set

    // Probe / task options
    var input by mutableStateOf("")
        private set
    var probe by mutableStateOf<ProbeUi?>(null)
        private set
    var probing by mutableStateOf(false)
        private set
    var pageSwitching by mutableStateOf(false)
        private set
    var taskOptions by mutableStateOf(TaskOptions())
        private set
    var taskDefaults by mutableStateOf(TaskOptions())
        private set
    var selectedPages by mutableStateOf<Set<Int>>(emptySet())
        private set
    var liveDurationSec by mutableStateOf(0)
        private set

    // Downloads
    var downloads by mutableStateOf<List<DownloadItem>>(emptyList())
        private set
    private var pumpJob: Job? = null
    private var persistJob: Job? = null

    // Storage access / published-file verification
    var allFilesAccess by mutableStateOf(StorageAccess.hasAllFilesAccess(appContext))
        private set
    var outputFileStates by mutableStateOf<Map<Int, OutputFileState>>(emptyMap())
        private set
    private var fileStateJob: Job? = null

    // Subscriptions
    var subscriptions by mutableStateOf<List<SubscriptionItem>>(emptyList())
        private set
    var subsLoading by mutableStateOf(false)
        private set
    var subsCheckingId by mutableStateOf<String?>(null)
        private set

    // Announcement
    private val announcementPrefs = appContext.getSharedPreferences("bilidl_announcement", android.content.Context.MODE_PRIVATE)
    var announcementContent by mutableStateOf("")
        private set
    var announcementSha by mutableStateOf("")
        private set
    var showAnnouncement by mutableStateOf(false)
        private set

    // Update check
    var updateInfo by mutableStateOf<UpdateInfo?>(null)
    var showUpdateDialog by mutableStateOf(false)
        private set
    var updateChecking by mutableStateOf(false)
        private set
    var updateError by mutableStateOf<String?>(null)
        private set
    var updateDownloading by mutableStateOf(false)
        private set
    var updateDownloadProgress by mutableStateOf(-1f)
        private set
    var updateStagedPath by mutableStateOf<String?>(null)
        private set
    var updateStatus by mutableStateOf("")
        private set

    // Clipboard recognition
    var clipboardPreview by mutableStateOf<String?>(null)
        private set
    var clipboardTargets by mutableStateOf<List<String>>(emptyList())
        private set
    private var clipboardLastText: String? = null
    private var clipboardDismissed: String? = null

    // Live recording residues
    var liveResidues by mutableStateOf<List<LiveResidue>>(emptyList())
        private set
    var residueBusy by mutableStateOf(false)
        private set
    var showResidueDialog by mutableStateOf(false)
        private set

    // Backwards-compatible computed option properties
    val downloadVideo: Boolean
        get() = probe?.result?.isLive == true || !taskOptions.audioOnly
    val downloadAll: Boolean get() = taskOptions.allPages
    val selectedCodec: String get() = taskOptions.codec
    val selectedAudio: String get() = taskOptions.audio
    val subtitle: Boolean get() = taskOptions.subtitle
    val embedSubtitle: Boolean get() = taskOptions.embedSubtitle
    val cover: Boolean get() = taskOptions.cover
    val danmaku: Boolean get() = taskOptions.danmaku
    val selectedQualityQn: Int?
        get() {
            val r = probe?.result ?: return null
            return qnForQualityString(taskOptions.quality, r.qualities, r.recommendedQn) ?: r.recommendedQn
        }
    val taskModifiedCount: Int get() = taskModifiedKeys(taskOptions, taskDefaults).size
    val isTaskModified: Boolean get() = taskModifiedCount > 0

    init {
        QueueStore.observe(appContext)
        viewModelScope.launch {
            QueueStore.items.collect { downloads = it }
        }
        viewModelScope.launch {
            loadSettingsInternal()
            refreshStatusInternal(silent = true, health = true)
            restoreQueue()
            refreshStorageAccess()
            scanLiveResidues(show = true)
            loadSubscriptionsInternal()
            SubscriptionScheduler.reschedule(getApplication())
        }
        startSubscriptionTicker()
        viewModelScope.launch { checkAnnouncementInternal() }
    }

    fun consumeMessage() {
        uiMessage = null
    }

    private fun friendly(t: Throwable?): String {
        val msg = t?.message?.trim().orEmpty()
        return msg.ifBlank { "操作失败，请检查网络后重试" }
    }

    // ---------- Settings ----------

    private suspend fun loadSettingsInternal() {
        try {
            val b = withContext(Dispatchers.IO) { api.settingsGet() }
            applySettingsBundle(b, resetTask = true)
            withContext(Dispatchers.IO) {
                LogsManager.cleanup(getApplication(), settings.getInt("advanced.log_retention_days", 30))
            }
        } catch (e: Exception) {
            settingsLoaded = true
            uiMessage = "读取设置失败：${friendly(e)}"
        }
    }

    private fun applySettingsBundle(b: SettingsBundle, resetTask: Boolean) {
        val wasModified = probe != null && isTaskModified
        settings = b.settings
        settingsDefaults = b.defaults
        settingsPath = b.path
        settingsLoaded = true
        api.ffmpegPath = AppPaths.effectiveFFmpeg(getApplication(), settings)
        taskDefaults = TaskOptions.fromSettings(settings)
        if (resetTask || probe == null || !wasModified) {
            taskOptions = taskDefaults
            applyTaskConstraints()
            syncPagesFromTaskAll(reset = true)
        }
    }

    private fun saveSettingsDraft(draft: JSONObject, toast: String? = null, forceTaskReset: Boolean = false) {
        // Coalesce rapid edits: only the newest draft is sent next, and all
        // saves run through one coroutine so older responses never overwrite
        // newer settings and no edit is silently dropped.
        pendingSettingsDraft = draft
        pendingSettingsToast = toast
        pendingSettingsForceReset = forceTaskReset
        if (settingsSaveJob?.isActive == true) return
        settingsSaving = true
        settingsSaveJob = viewModelScope.launch {
            var lastToast: String? = null
            var hadSuccess = false
            while (true) {
                val next = pendingSettingsDraft ?: break
                val nextToast = pendingSettingsToast
                val nextForce = pendingSettingsForceReset
                pendingSettingsDraft = null
                pendingSettingsToast = null
                pendingSettingsForceReset = false
                lastToast = nextToast
                val result = runCatching {
                    withContext(Dispatchers.IO) { api.settingsSave(next.toString()) }
                }
                result.onSuccess { b ->
                    hadSuccess = true
                    val wasModified = probe != null && isTaskModified && !nextForce
                    settings = b.settings
                    settingsDefaults = b.defaults
                    settingsPath = b.path
                    settingsLoaded = true
                    api.ffmpegPath = AppPaths.effectiveFFmpeg(getApplication(), settings)
                    taskDefaults = TaskOptions.fromSettings(settings)
                    if (!wasModified) {
                        taskOptions = taskDefaults
                        applyTaskConstraints()
                        syncPagesFromTaskAll(reset = true)
                    } else {
                        applyTaskConstraints()
                    }
                    settingsRevision++
                    withContext(Dispatchers.IO) {
                        LogsManager.cleanup(getApplication(), settings.getInt("advanced.log_retention_days", 30))
                        SubscriptionScheduler.reschedule(getApplication())
                    }
                }.onFailure {
                    settingsRevision++
                    uiMessage = "保存设置失败：${friendly(it)}"
                }
            }
            if (hadSuccess && lastToast != null) uiMessage = lastToast
            settingsSaving = false
        }
    }

    fun updateSetting(path: String, value: Any?) {
        saveSettingsDraft(settings.deepPutPath(path, value))
    }

    fun resetSetting(path: String) {
        val dv = jsonGetPath(settingsDefaults, path) ?: return
        saveSettingsDraft(settings.deepPutPath(path, dv), toast = "已恢复默认值")
    }

    fun resetSettingsSection(sectionId: String) {
        val defGroup = settingsDefaults.optJSONObject(sectionId) ?: return
        val draft = settings.deepCopy()
        draft.put(sectionId, defGroup.deepCopy())
        saveSettingsDraft(draft, toast = "已恢复该组默认值")
    }

    fun resetAllSettings() {
        val draft = settingsDefaults.deepCopy()
        draft.put("presets", settings.optJSONArray("presets")?.deepCopy() ?: JSONArray())
        saveSettingsDraft(draft, toast = "已恢复全部默认设置", forceTaskReset = true)
    }

    fun presets(): List<JSONObject> {
        val arr = settings.optJSONArray("presets") ?: return emptyList()
        val out = ArrayList<JSONObject>()
        for (i in 0 until arr.length()) arr.optJSONObject(i)?.let { out.add(it) }
        return out
    }

    fun savePreset(nameRaw: String) {
        val name = nameRaw.trim()
        if (name.isEmpty()) { uiMessage = "请输入预设名称"; return }
        if (name.length > 40) { uiMessage = "预设名称最多 40 个字符"; return }
        val draft = settings.deepCopy()
        val arr = draft.optJSONArray("presets")?.deepCopy() ?: JSONArray()
        val snap = JSONObject()
            .put("name", name)
            .put("download", (draft.optJSONObject("download") ?: JSONObject()).deepCopy())
            .put("naming", (draft.optJSONObject("naming") ?: JSONObject()).deepCopy())
            .put("extras", (draft.optJSONObject("extras") ?: JSONObject()).deepCopy())
        var replaced = false
        for (i in 0 until arr.length()) {
            val p = arr.optJSONObject(i) ?: continue
            if (p.getStr("name").equals(name, ignoreCase = true)) {
                arr.put(i, snap)
                replaced = true
                break
            }
        }
        if (!replaced) arr.put(snap)
        draft.put("presets", arr)
        saveSettingsDraft(draft, toast = "已保存预设：$name")
    }

    fun applyPreset(name: String) {
        val p = presets().firstOrNull { it.getStr("name") == name } ?: return
        val draft = settings.deepCopy()
        listOf("download", "naming", "extras").forEach { key ->
            p.optJSONObject(key)?.let { draft.put(key, it.deepCopy()) }
        }
        saveSettingsDraft(draft, toast = "已应用预设：$name", forceTaskReset = true)
    }

    fun deletePreset(name: String) {
        val draft = settings.deepCopy()
        val arr = draft.optJSONArray("presets") ?: JSONArray()
        val next = JSONArray()
        for (i in 0 until arr.length()) {
            val p = arr.optJSONObject(i) ?: continue
            if (p.getStr("name") != name) next.put(p)
        }
        draft.put("presets", next)
        saveSettingsDraft(draft, toast = "已删除预设：$name")
    }

    fun exportDiagnostics(onDone: (DiagnosticsResult?) -> Unit) {
        viewModelScope.launch {
            val result = runCatching {
                withContext(Dispatchers.IO) {
                    api.diagnosticsExport(
                        diagnosticsDir.absolutePath,
                        logsDir.absolutePath,
                        LogsManager.recentLines(getApplication(), downloads),
                    )
                }
            }
            result.onSuccess { onDone(it) }.onFailure {
                uiMessage = "导出诊断信息失败：${friendly(it)}"
                onDone(null)
            }
        }
    }

    // ---------- Account ----------

    fun refreshStatus(silent: Boolean = true) {
        viewModelScope.launch { refreshStatusInternal(silent, health = false) }
    }

    private suspend fun refreshStatusInternal(silent: Boolean, health: Boolean) {
        if (!silent) accountLoading = true
        try {
            val acc = withContext(Dispatchers.IO) { api.status() }
            account = acc
            if (health && !healthChecked && settingsLoaded && settings.getBool("accounts.health_check_on_start", true)) {
                healthChecked = true
                uiMessage = if (acc.loggedIn) {
                    "账号健康检查：已登录 ${acc.uname}，账号池 ${acc.accounts.size} 个"
                } else {
                    "账号健康检查：未登录，当前只能使用免登录画质"
                }
            }
        } catch (e: Exception) {
            if (!silent) uiMessage = friendly(e)
        } finally {
            accountLoading = false
        }
    }

    fun importCookie(raw: String, onSuccess: () -> Unit, onError: (String) -> Unit) {
        if (loginBusy) return
        loginBusy = true
        viewModelScope.launch {
            try {
                val acc = withContext(Dispatchers.IO) { api.importCookie(raw) }
                account = acc
                uiMessage = "登录成功：${acc.summary.ifBlank { acc.uname }}"
                onSuccess()
            } catch (e: Exception) {
                onError(friendly(e))
            } finally {
                loginBusy = false
            }
        }
    }

    fun importCookiesBatch(raw: String, onDone: (BatchCookieResult?, String?) -> Unit) {
        if (loginBusy) return
        loginBusy = true
        viewModelScope.launch {
            val r = runCatching { withContext(Dispatchers.IO) { api.importCookiesBatch(raw) } }
            r.onSuccess { res ->
                res.account?.let { account = it }
                if (res.account == null) refreshStatus(true)
                val msg = "Cookie 批量导入完成：成功 ${res.succeeded} 个，失败 ${res.failed} 个"
                uiMessage = msg
                onDone(res, null)
            }.onFailure {
                val msg = friendly(it)
                uiMessage = "Cookie 批量导入失败：$msg"
                onDone(null, msg)
            }
            loginBusy = false
        }
    }

    fun logout(onDone: () -> Unit = {}) {
        if (loginBusy) return
        loginBusy = true
        viewModelScope.launch {
            try {
                val acc = withContext(Dispatchers.IO) { api.logout() }
                account = acc
                uiMessage = if (acc.loggedIn) "已退出当前账号，已切换到 ${acc.activeLabel.ifBlank { acc.summary }}" else "已退出登录"
            } catch (e: Exception) {
                uiMessage = friendly(e)
            } finally {
                loginBusy = false
                onDone()
            }
        }
    }

    fun useAccount(ref: String) {
        if (loginBusy || ref.isBlank()) return
        loginBusy = true
        viewModelScope.launch {
            try {
                val acc = withContext(Dispatchers.IO) { api.useAccount(ref) }
                account = acc
                uiMessage = "已切换账号：${acc.activeLabel.ifBlank { acc.summary }}"
            } catch (e: Exception) {
                uiMessage = friendly(e)
            } finally {
                loginBusy = false
            }
        }
    }

    fun removeAccount(ref: String) {
        if (loginBusy || ref.isBlank()) return
        loginBusy = true
        viewModelScope.launch {
            try {
                val acc = withContext(Dispatchers.IO) { api.removeAccount(ref) }
                account = acc
                uiMessage = if (acc.loggedIn) "账号已移除，当前账号：${acc.activeLabel.ifBlank { acc.summary }}" else "账号已移除"
            } catch (e: Exception) {
                uiMessage = friendly(e)
            } finally {
                loginBusy = false
            }
        }
    }

    fun refreshCookie(onError: (String) -> Unit = {}) {
        if (loginBusy) return
        loginBusy = true
        viewModelScope.launch {
            try {
                val acc = withContext(Dispatchers.IO) { api.refreshCookie() }
                account = acc
                uiMessage = "Cookie 刷新成功"
            } catch (e: Exception) {
                val msg = friendly(e)
                uiMessage = msg
                onError(msg)
            } finally {
                loginBusy = false
            }
        }
    }

    fun qrStart(onResult: (Result<QrData>) -> Unit) {
        viewModelScope.launch {
            val r = runCatching { withContext(Dispatchers.IO) { api.qrStart() } }
            onResult(r)
        }
    }

    fun qrPoll(key: String, onResult: (Result<QrPollData>) -> Unit) {
        viewModelScope.launch {
            val r = runCatching { withContext(Dispatchers.IO) { api.qrPoll(key) } }
            r.getOrNull()?.let { poll ->
                if (poll.status == 0 && poll.account != null) {
                    account = poll.account
                    uiMessage = "扫码登录成功：${poll.account.summary.ifBlank { poll.account.uname }}"
                }
            }
            onResult(r)
        }
    }

    fun smsCaptcha(onResult: (Result<CaptchaData>) -> Unit) {
        if (loginBusy) return
        viewModelScope.launch {
            val r = runCatching { withContext(Dispatchers.IO) { api.smsCaptcha() } }
            onResult(r)
        }
    }

    private fun normalizePhone(raw: String, cid: String): String {
        var digits = raw.filter { it.isDigit() }
        var explicit = raw.trim().startsWith("+")
        if (digits.length >= 2 && digits.startsWith("00")) {
            digits = digits.substring(2)
            explicit = true
        }
        val code = cid.trim()
        if (code.isNotEmpty() && (explicit || (code == "86" && digits.length == 13)) && digits.startsWith(code)) {
            digits = digits.removePrefix(code)
        }
        if (digits.length !in 6..15) throw IllegalArgumentException("手机号格式不正确，请输入 6–15 位数字")
        return digits
    }

    fun smsSend(
        phone: String,
        cid: String,
        captcha: CaptchaData,
        validate: String,
        seccode: String,
        onResult: (Result<String>) -> Unit,
    ) {
        if (loginBusy) return
        loginBusy = true
        viewModelScope.launch {
            val r = runCatching {
                withContext(Dispatchers.IO) {
                    api.smsSend(normalizePhone(phone, cid), cid.trim(), captcha.token, captcha.challenge, validate, seccode)
                }
            }
            loginBusy = false
            onResult(r)
        }
    }

    fun smsVerify(
        phone: String,
        cid: String,
        code: String,
        captchaKey: String,
        onResult: (Result<AccountState>) -> Unit,
    ) {
        if (loginBusy) return
        loginBusy = true
        viewModelScope.launch {
            val r = runCatching {
                withContext(Dispatchers.IO) { api.smsVerify(normalizePhone(phone, cid), cid.trim(), code.trim(), captchaKey) }
            }
            r.getOrNull()?.let {
                account = it
                uiMessage = "登录成功：${it.summary.ifBlank { it.uname }}"
            }
            loginBusy = false
            onResult(r)
        }
    }

    // ---------- Clipboard / share ----------

    fun applyClipboardText(raw: String, manual: Boolean, onFilled: () -> Unit = {}) {
        val text = raw.trim()
        if (text.isEmpty()) {
            if (manual) uiMessage = "剪贴板为空"
            return
        }
        viewModelScope.launch {
            val targets = withContext(Dispatchers.IO) {
                runCatching { api.extractTargets(text) }.getOrDefault(emptyList())
            }
            if (targets.isEmpty()) {
                if (manual) uiMessage = "剪贴板未识别到 B 站链接、BV/av 号或直播间号"
                else { clipboardPreview = null; clipboardTargets = emptyList() }
                return@launch
            }
            if (manual) {
                clipboardPreview = null
                clipboardTargets = emptyList()
                updateInput(targets.first())
                onFilled()
                uiMessage = if (targets.size > 1) "已识别 ${targets.size} 个链接，已填入第 1 个" else "已粘贴识别到的 B 站链接"
            } else {
                clipboardTargets = targets
                clipboardPreview = targets.first()
            }
        }
    }

    fun onClipboardPoll(raw: String?) {
        if (!settingsLoaded || !settings.getBool("general.clipboard_watch", false)) return
        val text = raw?.trim().orEmpty()
        if (text.isEmpty()) return
        if (text == clipboardLastText || text == clipboardDismissed) return
        clipboardLastText = text
        applyClipboardText(text, manual = false)
    }

    fun fillClipboardPreview() {
        val target = clipboardPreview ?: return
        updateInput(target)
        clipboardPreview = null
        uiMessage = if (clipboardTargets.size > 1) {
            "已填入识别到的第 1 个链接（共 ${clipboardTargets.size} 个）"
        } else "已填入识别到的 B 站链接"
        clipboardTargets = emptyList()
    }

    fun dismissClipboardPreview() {
        clipboardDismissed = clipboardLastText
        clipboardPreview = null
        clipboardTargets = emptyList()
    }

    fun importSharedText(raw: String) {
        val text = raw.trim()
        if (text.isEmpty()) return
        viewModelScope.launch {
            val targets = withContext(Dispatchers.IO) {
                runCatching { api.extractTargets(text) }.getOrDefault(emptyList())
            }
            val target = targets.firstOrNull()
            if (target == null) {
                uiMessage = "分享内容中未识别到 B 站链接"
                return@launch
            }
            updateInput(target)
            uiMessage = "已从分享内容识别并填入 B 站链接"
        }
    }

    // ---------- Probe / task options ----------

    fun updateInput(v: String) {
        if (v == input) return
        input = v
        val current = probe
        if (current != null && current.input != v.trim()) {
            probe = null
            selectedPages = emptySet()
            liveDurationSec = 0
        }
    }

    private fun syncPagesFromTaskAll(reset: Boolean) {
        val r = probe?.result ?: run { selectedPages = emptySet(); return }
        if (r.isLive) { selectedPages = emptySet(); return }
        if (taskOptions.allPages && r.pages.size > 1) {
            selectedPages = r.pages.indices.toSet()
        } else if (reset || taskOptions.allPages) {
            selectedPages = emptySet()
        }
    }

    private fun applyTaskConstraints() {
        val r = probe?.result
        if (r?.isLive == true) {
            taskOptions = taskOptions.copy(
                audioOnly = false, allPages = false, includeExtras = false,
                subtitle = false, embedSubtitle = false, danmaku = false, audio = "auto",
            )
        } else if (taskOptions.audioOnly) {
            taskOptions = taskOptions.copy(
                embedSubtitle = false, danmaku = false,
                audio = if (taskOptions.audio == "none") "auto" else taskOptions.audio,
            )
        }
        if (taskOptions.includeExtras && !taskOptions.allPages) {
            taskOptions = taskOptions.copy(includeExtras = false)
        }
    }

    private fun mutateTask(transform: (TaskOptions) -> TaskOptions) {
        taskOptions = transform(taskOptions)
        applyTaskConstraints()
    }

    fun resetTaskOptions() {
        taskOptions = taskDefaults
        applyTaskConstraints()
        syncPagesFromTaskAll(reset = true)
        uiMessage = "已恢复默认下载选项"
    }

    fun parseVideo(pageIndex: Int? = null) {
        val target = input.trim()
        if (target.isEmpty()) {
            uiMessage = "请输入视频链接、BV 号或 av 号"
            return
        }
        if (probing) return
        val isSwitch = pageIndex != null
        viewModelScope.launch {
            probing = true
            if (isSwitch) pageSwitching = true
            try {
                val res = withContext(Dispatchers.IO) { api.probe(target, pageIndex ?: -1) }
                probe = ProbeUi(target, res)
                liveDurationSec = if (res.isLive) liveDurationSec else 0
                applyTaskConstraints()
                syncPagesFromTaskAll(reset = true)
                if (!res.supported) {
                    uiMessage = res.notices.firstOrNull() ?: "当前内容暂不支持下载"
                } else if (res.qualities.isNotEmpty()) {
                    uiMessage = if (res.isLive) "解析成功，直播可用清晰度 ${res.qualities.size} 种"
                    else "解析成功，可用清晰度 ${res.qualities.size} 种"
                } else {
                    uiMessage = "解析成功"
                }
            } catch (e: Exception) {
                if (!isSwitch) {
                    probe = null
                    selectedPages = emptySet()
                }
                uiMessage = friendly(e)
            } finally {
                probing = false
                pageSwitching = false
            }
        }
    }

    fun selectPage(index: Int) {
        val p = probe ?: return
        if (index == p.result.taskIndex || probing) return
        parseVideo(index)
    }

    fun togglePageSelection(index: Int) {
        val p = probe ?: return
        if (probing || p.result.isLive) return
        if (index !in p.result.pages.indices) return
        val next = if (index in selectedPages) selectedPages - index else selectedPages + index
        selectedPages = next
        taskOptions = taskOptions.copy(allPages = p.result.pages.size > 1 && next.size == p.result.pages.size)
    }

    fun selectAllPages() {
        val p = probe ?: return
        if (probing || p.result.isLive || p.result.pages.isEmpty()) return
        selectedPages = p.result.pages.indices.toSet()
        taskOptions = taskOptions.copy(allPages = p.result.pages.size > 1)
    }

    fun clearPageSelection() {
        selectedPages = emptySet()
        taskOptions = taskOptions.copy(allPages = false)
    }

    fun applyDownloadAll(checked: Boolean) {
        val p = probe ?: return
        if (p.result.isLive || p.result.pages.size <= 1) return
        taskOptions = taskOptions.copy(allPages = checked, includeExtras = checked && taskOptions.includeExtras)
        selectedPages = if (checked) p.result.pages.indices.toSet() else emptySet()
    }

    fun applyDownloadVideo(checked: Boolean) {
        if (probe?.result?.isLive == true) return
        mutateTask { it.copy(audioOnly = !checked) }
    }

    fun selectQuality(qn: Int) {
        val r = probe?.result ?: return
        if (!downloadVideo) return
        val q = r.qualities.firstOrNull { it.qn == qn } ?: return
        val valStr = if (!r.isLive && qn == r.recommendedQn) "best" else qn.toString()
        mutateTask { it.copy(quality = valStr) }
    }

    fun selectCodec(codec: String) {
        if (!downloadVideo) return
        mutateTask { it.copy(codec = codec) }
    }

    fun selectAudio(audio: String) {
        if (probe?.result?.isLive == true) return
        if (taskOptions.audioOnly && audio == "none") return
        mutateTask { it.copy(audio = audio) }
    }

    fun applySubtitle(checked: Boolean) {
        if (probe?.result?.isLive == true) return
        mutateTask { it.copy(subtitle = checked) }
    }

    fun applyEmbedSubtitle(checked: Boolean) {
        if (probe?.result?.isLive == true || !downloadVideo) return
        mutateTask { it.copy(embedSubtitle = checked) }
    }

    fun applyCover(checked: Boolean) {
        mutateTask { it.copy(cover = checked) }
    }

    fun applyDanmaku(checked: Boolean) {
        if (probe?.result?.isLive == true || !downloadVideo) return
        mutateTask { it.copy(danmaku = checked) }
    }

    fun selectLiveDuration(seconds: Int) {
        if (probe?.result?.isLive != true) return
        liveDurationSec = seconds.coerceAtLeast(0)
    }

    fun updateTaskAdvanced(
        container: String? = null,
        audioFormat: String? = null,
        subLang: String? = null,
        danmakuFormat: String? = null,
        saveInfo: Boolean? = null,
        includeExtras: Boolean? = null,
        jobs: Int? = null,
        retries: Int? = null,
        conflict: String? = null,
        liveFormat: String? = null,
        waitLive: Boolean? = null,
        segmentMinutes: Int? = null,
        pollIntervalSec: Int? = null,
        keepTemp: Boolean? = null,
        segments: Int? = null,
        speedLimitKb: Int? = null,
        diskWarnGb: Int? = null,
        timeoutSec: Int? = null,
        noQualityFallback: Boolean? = null,
        stopOnError: Boolean? = null,
        template: String? = null,
        folderMode: String? = null,
        dedupe: Boolean? = null,
        tempDir: String? = null,
    ) {
        mutateTask { t ->
            t.copy(
                container = container ?: t.container,
                audioFormat = audioFormat ?: t.audioFormat,
                subLang = subLang ?: t.subLang,
                danmakuFormat = danmakuFormat ?: t.danmakuFormat,
                saveInfo = saveInfo ?: t.saveInfo,
                includeExtras = if (includeExtras == true && t.allPages) true else if (includeExtras == false) false else t.includeExtras,
                jobs = (jobs ?: t.jobs).coerceIn(1, 8),
                retries = (retries ?: t.retries).coerceIn(0, 10),
                conflict = conflict ?: t.conflict,
                liveFormat = liveFormat ?: t.liveFormat,
                waitLive = waitLive ?: t.waitLive,
                segmentMinutes = (segmentMinutes ?: t.segmentMinutes).coerceIn(0, 1440),
                pollIntervalSec = (pollIntervalSec ?: t.pollIntervalSec).coerceIn(3, 300),
                keepTemp = keepTemp ?: t.keepTemp,
                segments = (segments ?: t.segments).coerceIn(1, 16),
                speedLimitKb = (speedLimitKb ?: t.speedLimitKb).coerceAtLeast(0),
                diskWarnGb = (diskWarnGb ?: t.diskWarnGb).coerceAtLeast(0),
                timeoutSec = (timeoutSec ?: t.timeoutSec).coerceAtLeast(5),
                noQualityFallback = noQualityFallback ?: t.noQualityFallback,
                stopOnError = stopOnError ?: t.stopOnError,
                template = template ?: t.template,
                folderMode = folderMode ?: t.folderMode,
                dedupe = dedupe ?: t.dedupe,
                tempDir = tempDir ?: t.tempDir,
            )
        }
    }

    fun canStartDownload(): Boolean {
        val p = probe ?: return false
        return p.result.supported && p.input == input.trim() && !probing
    }

    // ---------- Download queue ----------

    private fun publishSubdir(): String =
        StoragePublisher.sanitizeSubDir(settings.getStr("naming.default_dir", ""))

    private fun publishConflict(requestJson: String = ""): String =
        StoragePublisher.conflictForRequest(requestJson, settings.getStr("naming.conflict", "skip"))

    private fun buildMetaForProbe(p: ProbeUi, taskAll: Boolean, selected: List<Int>): List<MetaItem> {
        val r = p.result
        if (r.isLive) {
            return listOf(
                MetaItem(
                    index = 1, kind = "live",
                    title = r.liveTitle.ifBlank { r.title.ifBlank { p.input } },
                    owner = r.liveAnchor.ifBlank { r.owner },
                    url = r.pageUrl.ifBlank { p.input },
                    liveRoomId = r.liveRoomId,
                    liveAnchor = r.liveAnchor.ifBlank { r.owner },
                    liveTitle = r.liveTitle.ifBlank { r.title },
                )
            )
        }
        val pages = when {
            taskAll || selected.isEmpty() && r.pages.size <= 1 -> r.pages
            selected.isNotEmpty() -> selected.mapNotNull { r.pages.getOrNull(it) }
            else -> listOfNotNull(r.pages.getOrNull(r.taskIndex) ?: r.pages.firstOrNull())
        }
        val list = if (pages.isEmpty()) {
            listOf(MetaItem(index = 1, kind = r.kind.ifBlank { "video" }, title = r.title.ifBlank { p.input }, owner = r.owner, bvid = r.bvid, url = r.pageUrl.ifBlank { p.input }))
        } else {
            pages.mapIndexed { i, pg ->
                val isCollection = r.kind == "up" || r.kind == "fav"
                val kind = if (r.kind == "up" || r.kind == "fav" || r.kind.isBlank()) "video" else r.kind
                val title = if (isCollection) pg.title.ifBlank { r.title } else r.title.ifBlank { pg.title }
                MetaItem(
                    index = i + 1, kind = kind, title = title,
                    label = pg.label, partTitle = pg.partTitle.ifBlank { if (!isCollection && pg.title != title) pg.title else "" },
                    owner = r.owner,
                    bvid = pg.bvid.ifBlank { r.bvid },
                    url = pg.url.ifBlank { r.pageUrl.ifBlank { p.input } },
                )
            }
        }
        return list
    }

    private fun enqueueSubscriptionItem(sub: SubscriptionItem, newItem: SubNewItem) {
        if (!settingsLoaded) return
        val localId = QueueStore.allocateId(appContext)
        val workDir = File(stagingRoot, "job-$localId-${System.currentTimeMillis()}").apply { mkdirs() }
        val opts = TaskOptions.fromSettings(settings).copy(allPages = false, includeExtras = false)
        val target = newItem.url.ifBlank { newItem.bvid.ifBlank { sub.target } }
        val req = DownloadRequestFactory.build(
            settings = settings, opts = opts, input = target, taskIndex = 0, taskIndices = emptyList(),
            outputDir = workDir.absolutePath, logDir = logsDir.absolutePath, workRoot = workDir.absolutePath,
            taskAll = false, isLive = false, forceAll = false, subDir = publishSubdir(),
        )
        val meta = QueueStore.metaToJson(
            listOf(
                MetaItem(
                    index = 1, kind = "video", title = newItem.title.ifBlank { target },
                    owner = if (sub.kind == "up") sub.title else "",
                    bvid = newItem.bvid, url = newItem.url.ifBlank { target },
                )
            )
        )
        val item = DownloadItem(
            localId = localId, input = target, title = "订阅更新 · ${newItem.title.ifBlank { target }}",
            requestJson = req.toString(), state = "queued", label = "订阅更新排队中",
            isLive = false, stagingDir = workDir.absolutePath, metaJson = meta, fromSubscription = true,
        )
        QueueStore.add(appContext, item)
    }

    fun startDownload() {
        val p = probe ?: run {
            uiMessage = "请先解析视频"
            return
        }
        val r = p.result
        if (p.input != input.trim()) {
            uiMessage = "链接已修改，请重新解析"
            return
        }
        if (!r.supported) {
            uiMessage = r.notices.firstOrNull() ?: "当前内容暂不支持下载"
            return
        }
        val localId = QueueStore.allocateId(appContext)
        val workDir = File(stagingRoot, "job-$localId-${System.currentTimeMillis()}").apply { mkdirs() }
        val selected = if (r.isLive) emptyList() else selectedPages.filter { it in r.pages.indices }.sorted()
        val taskAll = !r.isLive && taskOptions.allPages && r.pages.size > 1
        val selectedQuality = selectedQualityQn
        var optsForRequest = taskOptions
        if (r.isLive) {
            optsForRequest = optsForRequest.copy(
                audioOnly = false, allPages = false, includeExtras = false,
                subtitle = false, embedSubtitle = false, danmaku = false,
                quality = selectedQuality?.takeIf { it > 0 }?.toString() ?: "best",
            )
        }
        val taskIndexArg = when {
            r.isLive -> r.taskIndex
            taskAll -> -1
            selected.isNotEmpty() -> selected.first()
            else -> r.taskIndex
        }
        val taskIndices = if (r.isLive || taskAll) emptyList() else selected
        val request = DownloadRequestFactory.build(
            settings = settings,
            opts = optsForRequest,
            input = p.input,
            taskIndex = taskIndexArg,
            taskIndices = taskIndices,
            outputDir = workDir.absolutePath,
            logDir = logsDir.absolutePath,
            workRoot = workDir.absolutePath,
            taskAll = taskAll,
            isLive = r.isLive,
            durationSec = if (r.isLive) liveDurationSec else 0,
            forceAll = taskAll,
            subDir = publishSubdir(),
        )
        val meta = buildMetaForProbe(p, taskAll, selected)
        val previewIndex = selected.firstOrNull() ?: r.taskIndex
        val page = r.pages.getOrNull(previewIndex)
        val singlePage = !taskAll && selected.size <= 1
        val baseTitle = listOfNotNull(
            r.title.ifBlank { p.input },
            page?.label?.takeIf { it.isNotBlank() && singlePage && !r.isLive },
            page?.partTitle?.takeIf { it.isNotBlank() && it != r.title && singlePage && !r.isLive },
        ).distinct().joinToString(" · ")
        val title = when {
            r.isLive -> "直播 · $baseTitle"
            taskAll || selected.size > 1 -> "${r.title.ifBlank { p.input }} · ${if (taskAll) "全部 ${r.pages.size} 项" else "已选 ${selected.size} 项"}"
            taskOptions.audioOnly -> "音频 · $baseTitle"
            else -> baseTitle
        }
        val item = DownloadItem(
            localId = localId,
            input = p.input,
            title = title,
            cover = r.cover,
            requestJson = request.toString(),
            state = "queued",
            label = "排队中",
            isLive = r.isLive,
            stagingDir = workDir.absolutePath,
            metaJson = QueueStore.metaToJson(meta),
        )
        QueueStore.add(appContext, item)
        val busy = QueueStore.snapshot(appContext).any { it.jobId.isNotBlank() && (it.state == "running" || it.state == "starting") }
        uiMessage = when {
            r.isLive && busy -> "已加入直播录制队列"
            r.isLive -> "开始录制直播"
            busy -> "已加入下载队列，可在「下载列表」查看"
            else -> "已开始下载，可在「下载列表」查看"
        }
        ensurePump()
    }

    private fun updateItem(localId: Int, transform: (DownloadItem) -> DownloadItem) {
        QueueStore.patch(appContext, localId, persist = false) { transform(it) }
    }

    private fun schedulePersist() {
        persistJob?.cancel()
        persistJob = viewModelScope.launch {
            withContext(Dispatchers.IO) { QueueStore.saveNow(appContext) }
        }
    }

    private suspend fun restoreQueue() {
        val saved = QueueStore.snapshot(appContext)
        if (saved.isEmpty()) return
        val activeGoJob = runCatching { withContext(Dispatchers.IO) { api.activeJobId() } }.getOrDefault("").trim()
        val restored = saved.map { raw ->
            var it = raw
            if (it.isActive) {
                // A task driven by the background subscription Worker (or still
                // running in the Go bridge) must not be reset/duplicated just
                // because the Activity started while it was active.
                val backedByCurrentJob = activeGoJob.isNotBlank() &&
                    (it.jobId == activeGoJob ||
                        (it.state == "starting" && it.jobId.isBlank() && it.fromSubscription))
                if (it.state == "starting" && it.jobId.isBlank() && activeGoJob.isNotBlank() && !it.fromSubscription) {
                    // The foreground pump had just started this Go job when the
                    // ViewModel was recreated. Attach a driver to the active job.
                    it = it.copy(
                        jobId = activeGoJob,
                        state = "running",
                        stage = "resolving",
                        label = if (it.isLive) "正在获取直播流…" else "正在准备下载…",
                        logPath = File(logsDir, "$activeGoJob.log").absolutePath,
                        cancelling = false,
                    )
                } else if (it.state != "queued" && !backedByCurrentJob) {
                    if (it.isLive) {
                        it = it.copy(
                            state = "failed", stage = "interrupted", label = "直播录制中断（请处理启动残留）",
                            jobId = "", logPath = "", error = "上次直播录制未正常结束，已保留临时分段供恢复", speedBps = 0, cancelling = false,
                        )
                    } else {
                        it = it.copy(
                            state = "queued", jobId = "", logPath = "", stage = "", label = "等待恢复下载…", percent = 0,
                            speedBps = 0, cancelling = false, error = "",
                        )
                    }
                }
            }
            it
        }
        QueueStore.replace(appContext, restored, persist = true)
        val hasQueued = restored.any { it.state == "queued" && !it.isLive }
        val hasRunning = restored.any { it.state == "running" && it.jobId.isNotBlank() && !it.fromSubscription }
        if (hasQueued) {
            uiMessage = "已恢复上次未完成的下载队列"
        }
        if (hasQueued || hasRunning) ensurePump()
    }

    private fun cleanupStaging(dirPath: String) {
        if (dirPath.isBlank()) return
        runCatching { File(dirPath).deleteRecursively() }
    }

    private fun finishEffects(
        item: DownloadItem,
        event: String,
        success: Boolean,
        outputs: List<String>,
        error: String,
        primary: PublishedFile?,
        message: String,
    ) {
        val st = settings
        val liveDur = if (item.isLive) item.elapsedMs / 1000L else 0L
        viewModelScope.launch(Dispatchers.IO) {
            WebhookSender.send(api, st, item, event, success, outputs, error, liveDur)
        }
        if (st.getBool("general.completion_notify", true)) {
            Notifications.notifyDone(
                getApplication(),
                if (item.isLive) (if (success) "直播录制完成" else "直播录制失败") else (if (success) "bili-dl 下载完成" else "bili-dl 下载失败"),
                message,
                primary?.uri,
                primary?.mime,
                error = !success,
            )
        }
        if (success && primary != null && st.getBool("general.completion_open_dir", false)) {
            val err = openDownloadedFile(getApplication(), primary.uri, primary.mime)
            if (err != null) uiMessage = err
        }
    }

    private fun ensurePump() {
        if (pumpJob?.isActive == true) return
        pumpJob = viewModelScope.launch {
            try {
                while (isActive) {
                    val snapshot = QueueStore.snapshot(appContext)
                    val detached = snapshot.firstOrNull {
                        it.state == "running" && it.jobId.isNotBlank() && !it.fromSubscription
                    }
                    if (detached != null) {
                        // A restored foreground job is still running in the Go
                        // bridge; attach polling/publishing to it instead of
                        // leaving the queue entry stuck forever.
                        val jobId = detached.jobId
                        val logFile = detached.logPath.ifBlank { File(logsDir, "$jobId.log").absolutePath }
                        driveJob(detached, jobId, logFile)
                        continue
                    }
                    val next = snapshot.firstOrNull { it.state == "queued" } ?: break
                    updateItem(next.localId) {
                        it.copy(
                            state = "starting",
                            label = if (it.isLive) "正在启动直播录制…" else "正在启动任务…",
                            error = "", cancelling = false,
                        )
                    }
                    schedulePersist()
                    val workDir = File(next.stagingDir).apply { mkdirs() }
                    val startRequest = runCatching {
                        JSONObject(next.requestJson)
                            .put("output_dir", workDir.absolutePath)
                            .put("log_dir", logsDir.absolutePath)
                            .toString()
                    }.getOrDefault(next.requestJson)
                    val started = runCatching {
                        withContext(Dispatchers.IO) { api.startDownload(startRequest) }
                    }
                    val jobId = started.getOrNull()
                    if (jobId.isNullOrBlank()) {
                        val startError = started.exceptionOrNull()
                        if (SubscriptionAutomation.isBusyError(startError)) {
                            updateItem(next.localId) {
                                it.copy(state = "queued", label = "等待其他任务完成…", error = "", cancelling = false)
                            }
                            schedulePersist()
                            delay(2000)
                            continue
                        }
                        val err = friendly(startError)
                        // Keep the staging directory so retry can resume any
                        // previously downloaded segments.
                        val failed = next.copy(state = "failed", label = "启动失败", error = err, cancelling = false)
                        updateItem(next.localId) { failed }
                        schedulePersist()
                        uiMessage = "启动下载失败：$err"
                        val stForHook = settings
                        viewModelScope.launch(Dispatchers.IO) {
                            WebhookSender.send(api, stForHook, failed, "download_failed", false, emptyList(), err)
                        }
                        if (settings.getBool("general.completion_notify", true)) {
                            Notifications.notifyDone(getApplication(), "bili-dl 启动失败", "${failed.title}\n$err", error = true)
                        }
                        continue
                    }
                    val afterStart = QueueStore.snapshot(appContext).firstOrNull { it.localId == next.localId }
                    if (afterStart == null || afterStart.state == "cancelled" || afterStart.cancelling) {
                        // User cancelled while startDownload was in flight; cancel
                        // the Go job immediately and never flip it back to running.
                        runCatching { withContext(Dispatchers.IO) { api.cancelJob(jobId) } }
                        if (afterStart != null) {
                            updateItem(next.localId) {
                                it.copy(
                                    state = "cancelled", stage = "cancelled", label = "已取消",
                                    jobId = jobId, cancelling = false, speedBps = 0,
                                )
                            }
                            schedulePersist()
                        }
                        // Preserve staging so the task remains resumable on retry.
                        continue
                    }
                    val logFile = File(logsDir, "$jobId.log").absolutePath
                    val runningItem = next.copy(
                        jobId = jobId, state = "running", stage = "resolving",
                        label = if (next.isLive) "正在获取直播流…" else "正在准备下载…",
                        logPath = logFile, cancelling = false,
                    )
                    updateItem(next.localId) { runningItem }
                    schedulePersist()
                    driveJob(runningItem, jobId, logFile)
                }
            } finally {
                pumpJob = null
                if (isActive && QueueStore.snapshot(appContext).any {
                        it.state == "queued" || (it.state == "running" && it.jobId.isNotBlank() && !it.fromSubscription)
                    }
                ) ensurePump()
            }
        }
    }

    private suspend fun driveJob(base: DownloadItem, jobId: String, logFile: String) {
        val localId = base.localId
        var pollFailures = 0
        while (kotlinx.coroutines.currentCoroutineContext().isActive) {
            delay(300)
            val snapResult = runCatching {
                withContext(Dispatchers.IO) { api.pollJob(jobId) }
            }
            val snap = snapResult.getOrNull()
            if (snap == null) {
                pollFailures++
                val err = friendly(snapResult.exceptionOrNull())
                if (pollFailures < 8) {
                    updateItem(localId) {
                        it.copy(label = "暂时无法获取任务状态，正在重试（$pollFailures/8）…")
                    }
                    delay(500)
                    continue
                }
                // Transient bridge errors must not delete resumable files.
                val failed = base.copy(
                    state = "failed", stage = "error", label = "任务状态查询失败",
                    jobId = jobId, error = "$err（临时文件已保留，可重试）", cancelling = false,
                    logPath = logFile,
                )
                updateItem(localId) { failed }
                schedulePersist()
                uiMessage = "任务状态查询失败：$err"
                return
            }
            pollFailures = 0
            if (snap.state == "running") {
                val recording = snap.stage == "recording"
                updateItem(localId) {
                    it.copy(
                        state = "running", stage = snap.stage,
                        label = snap.label.ifBlank { if (recording) "录制直播中" else "下载中…" },
                        percent = if (recording && snap.percent < 0) 0 else snap.percent.coerceIn(0, 100),
                        item = snap.item, total = snap.total, bytes = snap.bytes,
                        totalBytes = snap.totalBytes, speedBps = snap.speedBps,
                        elapsedMs = snap.elapsedMs, error = "", cancelling = it.cancelling,
                    )
                }
                continue
            }
            when (snap.state) {
                "done" -> {
                    if (snap.dedupeSkipped) {
                        // Core matched the dedupe history and wrote no files; do
                        // not try to publish an empty staging directory.
                        val skippedItem = base.copy(
                            state = "done", stage = "done", label = "已下载过，已跳过",
                            percent = 100, bytes = snap.bytes, elapsedMs = snap.elapsedMs,
                            speedBps = 0, error = "", output = "", outputUri = "",
                            outputMime = "", outputCount = 0, outputs = emptyList(),
                            cancelling = false, dedupeSkipped = true,
                            logPath = logFile, jobId = jobId,
                        )
                        updateItem(localId) { skippedItem }
                        schedulePersist()
                        uiMessage = "已下载过，按去重记录跳过：${base.title}"
                        return
                    }
                    updateItem(localId) {
                        it.copy(
                            state = "running", stage = "publishing", label = "正在保存到系统 Download…",
                            percent = 100, bytes = snap.bytes, elapsedMs = snap.elapsedMs,
                            speedBps = 0, cancelling = false,
                        )
                    }
                    val pubResult = runCatching {
                        withContext(Dispatchers.IO) {
                            StoragePublisher.publishDirectory(getApplication(), File(base.stagingDir), publishSubdir(), publishConflict(base.requestJson))
                        }
                    }
                    val pub = pubResult.getOrNull()
                    if (!pub.isNullOrEmpty()) {
                        val primary = pub.firstOrNull { it.isMedia } ?: pub.first()
                        val outputs = pub.map { it.displayPath }
                        val userStoppedLive = base.isLive && QueueStore.snapshot(appContext).firstOrNull { it.localId == localId }?.cancelling == true
                        var doneItem = base.copy(
                            state = "done", stage = "done",
                            label = when {
                                userStoppedLive -> "已结束录制"
                                base.isLive -> "录制完成"
                                else -> "下载完成"
                            },
                            percent = 100, bytes = snap.bytes, elapsedMs = snap.elapsedMs,
                            speedBps = 0, error = "",
                            output = primary.displayPath, outputUri = primary.uri,
                            outputMime = primary.mime, outputCount = pub.size,
                            cancelling = false, outputs = outputs, logPath = logFile,
                            jobId = jobId,
                        )
                        updateItem(localId) { doneItem }
                        schedulePersist()
                        runCatching {
                            val pathMap = StoragePublisher.historyPathJson(getApplication(), pub)
                            withContext(Dispatchers.IO) { api.commitHistory(jobId, pathMap) }
                        }.onFailure { uiMessage = "已保存文件，但写入下载历史失败：${friendly(it)}" }
                        refreshFileStatus()
                        val msg = when {
                            userStoppedLive -> "已结束录制并保存：${primary.displayPath}"
                            base.isLive -> "直播录制已保存：${primary.displayPath}"
                            pub.size > 1 -> "已保存 ${pub.size} 个文件到 ${StoragePublisher.displayRoot(publishSubdir())}"
                            else -> "下载完成：${primary.displayPath}"
                        }
                        uiMessage = msg
                        finishEffects(doneItem, "download_complete", true, outputs, "", primary, msg)
                    } else {
                        val msg = friendly(pubResult.exceptionOrNull())
                        var failed = base.copy(
                            state = "failed", stage = "error", label = "保存失败",
                            error = "下载已完成，但保存到系统 Download 失败：$msg", cancelling = false,
                            logPath = logFile, jobId = jobId,
                        )
                        updateItem(localId) { failed }
                        schedulePersist()
                        uiMessage = "保存到系统 Download 失败：$msg"
                        finishEffects(failed, "download_failed", false, emptyList(), failed.error, null, "保存失败：${failed.title}")
                    }
                    return
                }
                "failed" -> {
                    // Preserve staging so retry can reuse completed segments.
                    val err = snap.error.ifBlank { "下载失败" }
                    var failed = base.copy(
                        state = "failed", stage = snap.stage, label = snap.label.ifBlank { "下载失败" },
                        error = err, elapsedMs = snap.elapsedMs, bytes = snap.bytes,
                        cancelling = false, logPath = logFile, jobId = jobId,
                    )
                    updateItem(localId) { failed }
                    schedulePersist()
                    uiMessage = "下载失败：${err.take(140)}"
                    finishEffects(failed, "download_failed", false, emptyList(), err, null, "下载失败：${failed.title}\n${err.take(120)}")
                    return
                }
                "cancelled" -> {
                    var partial: List<PublishedFile>? = null
                    if (base.isLive) {
                        updateItem(localId) { it.copy(label = "正在保存已录制部分到系统 Download…", cancelling = true) }
                        partial = runCatching {
                            withContext(Dispatchers.IO) {
                                StoragePublisher.publishDirectory(getApplication(), File(base.stagingDir), publishSubdir(), publishConflict(base.requestJson))
                            }
                        }.getOrNull()
                    }
                    if (!partial.isNullOrEmpty()) {
                        val primary = partial.firstOrNull { it.isMedia } ?: partial.first()
                        val outputs = partial.map { it.displayPath }
                        var cancelledItem = base.copy(
                            state = "cancelled", stage = "cancelled",
                            label = "已结束录制，已保存录制片段",
                            percent = 0, speedBps = 0, bytes = snap.bytes,
                            elapsedMs = snap.elapsedMs, error = "",
                            output = primary.displayPath, outputUri = primary.uri,
                            outputMime = primary.mime, outputCount = partial.size,
                            cancelling = false, outputs = outputs, logPath = logFile, jobId = jobId,
                        )
                        updateItem(localId) { cancelledItem }
                        schedulePersist()
                        val msg = "已结束录制并保存：${primary.displayPath}"
                        uiMessage = msg
                        finishEffects(cancelledItem, "download_complete", true, outputs, "", primary, msg)
                    } else {
                        // Preserve staging for both VOD resume and unsaved live
                        // segments; only explicit task removal deletes it.
                        var cancelledItem = base.copy(
                            state = "cancelled", stage = "cancelled", label = "已取消",
                            error = "", elapsedMs = snap.elapsedMs, bytes = snap.bytes,
                            speedBps = 0, cancelling = false, outputs = emptyList(), logPath = logFile, jobId = jobId,
                        )
                        updateItem(localId) { cancelledItem }
                        schedulePersist()
                        uiMessage = if (base.isLive) "已取消直播录制" else "已取消下载"
                        if (base.isLive) {
                            finishEffects(cancelledItem, "download_failed", false, emptyList(), "已取消直播录制，未保存内容", null, "已取消直播录制：${base.title}")
                        } else {
                            val stForHook = settings
                            viewModelScope.launch(Dispatchers.IO) {
                                WebhookSender.send(api, stForHook, base, "download_failed", false, emptyList(), "已取消下载")
                            }
                        }
                    }
                    return
                }
                else -> {
                    // Preserve staging for unknown terminal states as well; the
                    // user can retry or remove the task explicitly.
                    updateItem(localId) {
                        it.copy(state = "failed", label = "任务已结束", error = snap.error, cancelling = false, jobId = jobId)
                    }
                    schedulePersist()
                    return
                }
            }
        }
    }

    fun cancelDownload(localId: Int) {
        val item = QueueStore.snapshot(appContext).firstOrNull { it.localId == localId } ?: return
        if (!item.isActive) return
        if (item.jobId.isBlank()) {
            // If a background task is between "starting" and receiving a jobId,
            // leave cancellation to the Worker which will cancel the Go job
            // itself. Always keep staging so a retry can resume.
            QueueStore.patch(appContext, localId, persist = true) {
                it.copy(state = "cancelled", stage = "cancelled", label = "已取消", cancelling = false, speedBps = 0)
            }
            return
        }
        if (item.cancelling) return
        updateItem(localId) { it.copy(cancelling = true, label = "正在停止并封装…") }
        viewModelScope.launch {
            runCatching { withContext(Dispatchers.IO) { api.cancelJob(item.jobId) } }
                .onFailure { uiMessage = "取消任务失败：${friendly(it)}" }
        }
    }

    fun retryDownload(localId: Int) {
        val item = QueueStore.snapshot(appContext).firstOrNull { it.localId == localId } ?: return
        if (item.isActive) return
        // Reuse the existing staging directory so completed .m4s segments and
        // .part files can resume after a failure or a publish error.
        val oldDir = item.stagingDir.takeIf { it.isNotBlank() }?.let { File(it) }
        val workDir = if (oldDir != null && oldDir.exists()) oldDir.apply { mkdirs() }
        else File(stagingRoot, "job-${item.localId}-${System.currentTimeMillis()}").apply { mkdirs() }
        val reDownloadMissing = outputFileStates[localId].let {
            it == OutputFileState.MISSING || it == OutputFileState.PARTIAL
        } || item.dedupeSkipped
        val newReq = runCatching {
            val json = JSONObject(item.requestJson)
                .put("output_dir", workDir.absolutePath)
                .put("log_dir", logsDir.absolutePath)
            // Bypass dedupe and conflict-skip for an explicit re-download of a
            // missing/partially deleted file or a dedupe-skipped entry.
            if (reDownloadMissing) json.put("overwrite", true)
            json.toString()
        }.getOrDefault(item.requestJson)
        outputFileStates = outputFileStates - localId
        QueueStore.patch(appContext, localId, persist = true) {
            it.copy(
                state = "queued", jobId = "", logPath = "", stage = "", label = "排队中", percent = 0,
                error = "", output = "", outputUri = "", outputMime = "", outputCount = 0,
                requestJson = newReq, stagingDir = workDir.absolutePath,
                bytes = 0, totalBytes = 0, speedBps = 0, elapsedMs = 0, cancelling = false,
                outputs = emptyList(), dedupeSkipped = false,
            )
        }
        uiMessage = if (item.isLive) "已重新加入直播录制队列" else "已重新加入下载队列"
        ensurePump()
    }

    fun removeDownload(localId: Int) {
        val item = QueueStore.snapshot(appContext).firstOrNull { it.localId == localId } ?: return
        if (item.isActive) return
        cleanupStaging(item.stagingDir)
        QueueStore.remove(appContext, localId, persist = true)
    }

    fun clearFinished() {
        val current = QueueStore.snapshot(appContext)
        val finished = current.filter { !it.isActive }
        if (finished.isEmpty()) return
        finished.forEach { cleanupStaging(it.stagingDir) }
        QueueStore.mutate(appContext, persist = true) { list -> list.filter { it.isActive } }
        uiMessage = "已清理已结束的任务"
    }

    fun fetchJobLog(item: DownloadItem, offset: Long, onResult: (JobLogChunk?) -> Unit) {
        val job = item.jobId
        if (job.isBlank()) {
            onResult(null)
            return
        }
        viewModelScope.launch {
            val r = runCatching {
                withContext(Dispatchers.IO) { api.jobLog(job, logsDir.absolutePath, offset) }
            }
            onResult(r.getOrNull())
        }
    }

    fun clearLogs() {
        viewModelScope.launch {
            withContext(Dispatchers.IO) { LogsManager.clear(getApplication()) }
            uiMessage = "已清空任务日志"
        }
    }

    // ---------- Storage access & download history ----------

    fun refreshStorageAccess() {
        allFilesAccess = StorageAccess.hasAllFilesAccess(appContext)
        refreshFileStatus()
    }

    fun openAllFilesAccessSettings() {
        if (!StorageAccess.openAllFilesAccessSettings(appContext)) {
            notify("无法打开系统权限设置，请手动在系统设置中授予“所有文件访问权限”")
        }
    }

    /** Re-checks whether finished tasks' published files still exist. */
    fun refreshFileStatus() {
        fileStateJob?.cancel()
        val finished = QueueStore.snapshot(appContext).filter {
            (it.state == "done" || (it.state == "cancelled" && it.hasOutput)) && it.hasOutput
        }
        if (finished.isEmpty()) {
            outputFileStates = emptyMap()
            return
        }
        fileStateJob = viewModelScope.launch {
            val result = withContext(Dispatchers.IO) {
                finished.associate { item ->
                    item.localId to StoragePublisher.outputFileState(
                        appContext,
                        item.output,
                        item.outputs,
                        item.outputUri,
                    )
                }
            }
            outputFileStates = result
        }
    }

    fun clearDownloadHistory() {
        viewModelScope.launch {
            val r = runCatching { withContext(Dispatchers.IO) { api.clearHistory() } }
            r.onSuccess { n ->
                uiMessage = if (n > 0) "已清除 $n 条下载历史记录" else "下载历史记录已为空"
            }.onFailure {
                uiMessage = "清除下载历史失败：${friendly(it)}"
            }
        }
    }

    // ---------- Subscriptions ----------

    private suspend fun loadSubscriptionsInternal() {
        subsLoading = true
        try {
            subscriptions = withContext(Dispatchers.IO) { api.subsList() }
        } catch (e: Exception) {
            uiMessage = "读取订阅失败：${friendly(e)}"
        } finally {
            subsLoading = false
        }
    }

    fun reloadSubscriptions() {
        viewModelScope.launch { loadSubscriptionsInternal() }
    }

    private fun startSubscriptionTicker() {
        viewModelScope.launch {
            while (isActive) {
                delay(30000)
                if (!settingsLoaded || subsCheckingId != null) continue
                val now = System.currentTimeMillis() / 1000L
                val due = subscriptions.firstOrNull { it.isDue(now) } ?: continue
                checkSubscription(due.id, silent = true)
            }
        }
    }

    fun addSubscription(target: String, intervalMin: Int, onDone: (Boolean, String?) -> Unit = { _, _ -> }) {
        val t = target.trim()
        if (t.isEmpty()) { onDone(false, "请输入 UP 主空间、收藏夹或合集链接"); return }
        viewModelScope.launch {
            val r = runCatching { withContext(Dispatchers.IO) { api.subsAdd(t, intervalMin) } }
            r.onSuccess {
                subscriptions = it
                uiMessage = "订阅已添加，已记录现有视频为基线"
                onDone(true, null)
                withContext(Dispatchers.IO) { SubscriptionScheduler.reschedule(getApplication()) }
            }.onFailure {
                val msg = friendly(it)
                uiMessage = "添加订阅失败：$msg"
                onDone(false, msg)
            }
        }
    }

    fun setSubscriptionEnabled(id: String, enabled: Boolean) {
        viewModelScope.launch {
            runCatching { withContext(Dispatchers.IO) { api.subsSet(id, enabled, 0) } }
                .onSuccess {
                    subscriptions = it
                    withContext(Dispatchers.IO) { SubscriptionScheduler.reschedule(getApplication()) }
                }
                .onFailure { uiMessage = "更新订阅失败：${friendly(it)}" }
        }
    }

    fun updateSubscriptionInterval(id: String, intervalMin: Int) {
        val sub = subscriptions.firstOrNull { it.id == id } ?: return
        viewModelScope.launch {
            runCatching { withContext(Dispatchers.IO) { api.subsSet(id, sub.enabled, intervalMin) } }
                .onSuccess {
                    subscriptions = it
                    uiMessage = "检查间隔已更新为 $intervalMin 分钟"
                    withContext(Dispatchers.IO) { SubscriptionScheduler.reschedule(getApplication()) }
                }
                .onFailure { uiMessage = "更新间隔失败：${friendly(it)}" }
        }
    }

    fun deleteSubscription(id: String) {
        viewModelScope.launch {
            runCatching { withContext(Dispatchers.IO) { api.subsDelete(id) } }
                .onSuccess {
                    subscriptions = it
                    uiMessage = "订阅已删除"
                    withContext(Dispatchers.IO) { SubscriptionScheduler.reschedule(getApplication()) }
                }
                .onFailure { uiMessage = "删除订阅失败：${friendly(it)}" }
        }
    }

    fun checkSubscription(id: String, silent: Boolean = false) {
        if (subsCheckingId != null) {
            if (!silent) uiMessage = "正在检查其他订阅，请稍候…"
            return
        }
        if (!SubscriptionGate.tryLock()) {
            if (!silent) uiMessage = "后台定时订阅任务正在运行，请稍后再试"
            return
        }
        subsCheckingId = id
        viewModelScope.launch {
            try {
                val res = withContext(Dispatchers.IO) { api.subsCheck(id) }
                if (res.items.isEmpty()) {
                    subscriptions = withContext(Dispatchers.IO) { api.subsAck(id, emptyList(), "已检查，无更新") }
                    uiMessage = "订阅检查完成，无更新"
                } else {
                    val sub = subscriptions.firstOrNull { it.id == id }
                    if (sub != null) {
                        res.items.forEach { enqueueSubscriptionItem(sub, it) }
                    }
                    val ids = res.items.map { it.id }
                    val extra = if (res.truncated) "；本轮最多入队 30 条，其余稍后继续" else ""
                    val status = "发现 ${res.totalFresh} 个新视频，已加入下载队列${extra}"
                    subscriptions = withContext(Dispatchers.IO) { api.subsAck(id, ids, status) }
                    uiMessage = "发现 ${res.totalFresh} 个新视频，已加入下载队列"
                    ensurePump()
                }
            } catch (e: Exception) {
                val msg = friendly(e)
                uiMessage = "检查订阅失败：$msg"
                runCatching { withContext(Dispatchers.IO) { subscriptions = api.subsList() } }
            } finally {
                SubscriptionGate.unlock()
                subsCheckingId = null
                runCatching { withContext(Dispatchers.IO) { SubscriptionScheduler.reschedule(getApplication()) } }
            }
        }
    }

    // ---------- Live residues ----------

    fun scanLiveResidues(show: Boolean = true) {
        viewModelScope.launch {
            val found = withContext(Dispatchers.IO) { LiveRecovery.scan(getApplication()) }
            liveResidues = found
            if (show && found.isNotEmpty()) showResidueDialog = true
            if (found.isEmpty()) showResidueDialog = false
        }
    }

    fun convertResidues(ids: Set<String>) {
        if (residueBusy) return
        val selected = liveResidues.filter { it.id in ids }
        if (selected.isEmpty()) { uiMessage = "请选择要封装的录制文件"; return }
        residueBusy = true
        viewModelScope.launch {
            val ff = AppPaths.effectiveFFmpeg(getApplication(), settings)
            val sub = publishSubdir()
            val results = withContext(Dispatchers.IO) {
                selected.map { LiveRecovery.convert(getApplication(), ff, it, sub, publishConflict()) }
            }
            val ok = results.count { it.ok }
            val failed = results.filter { !it.ok }
            liveResidues = withContext(Dispatchers.IO) { LiveRecovery.scan(getApplication()) }
            residueBusy = false
            if (liveResidues.isEmpty()) showResidueDialog = false
            uiMessage = if (ok > 0) {
                val paths = results.filter { it.ok }.flatMap { it.outputs }
                if (paths.isNotEmpty()) "已封装并保存 ${paths.size} 个文件：${paths.first()}" else "已封装 $ok 个录制文件"
            } else {
                failed.firstOrNull()?.error?.let { "封装失败：$it" } ?: "封装失败"
            }
            if (ok > 0 && settings.getBool("general.completion_notify", true)) {
                Notifications.notifyDone(
                    getApplication(), "直播残留封装完成",
                    results.filter { it.ok }.flatMap { it.outputs }.firstOrNull()?.let { "已保存：$it" } ?: "已封装 $ok 个文件",
                )
            }
        }
    }

    fun deleteResidues(ids: Set<String>) {
        if (residueBusy) return
        val selected = liveResidues.filter { it.id in ids }
        if (selected.isEmpty()) { uiMessage = "请选择要清理的录制文件"; return }
        residueBusy = true
        viewModelScope.launch {
            val results = withContext(Dispatchers.IO) { selected.map { LiveRecovery.delete(it) } }
            liveResidues = withContext(Dispatchers.IO) { LiveRecovery.scan(getApplication()) }
            residueBusy = false
            if (liveResidues.isEmpty()) showResidueDialog = false
            val failed = results.firstOrNull { !it.ok }
            uiMessage = if (failed != null) failed.error.ifBlank { "清理失败" } else "已清理 ${results.count { it.ok }} 个残留录制目录"
        }
    }

    fun dismissResidueDialog() {
        showResidueDialog = false
    }

    fun notify(msg: String) {
        uiMessage = msg
    }

    // ---------- Announcement ----------

    private suspend fun checkAnnouncementInternal() {
        val result = runCatching {
            withContext(Dispatchers.IO) { api.fetchAnnouncement() }
        }
        val data = result.getOrNull() ?: return
        if (data.content.isBlank() || data.sha256.isBlank()) return
        val dismissed = announcementPrefs.getString("dismissed_sha256", "").orEmpty()
        withContext(Dispatchers.IO) {
            announcementPrefs.edit().putString("last_sha256", data.sha256).commit()
        }
        if (data.sha256 == dismissed) return
        announcementContent = data.content
        announcementSha = data.sha256
        showAnnouncement = true
    }

    fun closeAnnouncement() {
        showAnnouncement = false
    }

    fun dismissAnnouncementUntilNew() {
        val sha = announcementSha.trim()
        if (sha.isNotEmpty()) {
            announcementPrefs.edit().putString("dismissed_sha256", sha).apply()
        }
        showAnnouncement = false
    }

    // ---------- Update check ----------

    fun checkUpdate() {
        if (updateChecking) return
        updateChecking = true
        updateError = null
        viewModelScope.launch {
            val result = runCatching {
                withContext(Dispatchers.IO) { api.checkUpdate(BuildConfig.VERSION_NAME) }
            }
            result.onSuccess { fresh ->
                val sameStaged = fresh.latestVersion == updateInfo?.latestVersion &&
                    !updateStagedPath.isNullOrBlank() && File(updateStagedPath!!).exists()
                if (!sameStaged) {
                    updateStagedPath = null
                    updateStatus = ""
                    updateDownloadProgress = -1f
                    File(File(appContext.cacheDir, "updates"), "bilidl-update.apk").delete()
                }
                updateInfo = fresh
                updateError = null
                if (fresh.hasUpdate) showUpdateDialog = true
            }.onFailure {
                updateError = friendly(it)
            }
            updateChecking = false
        }
    }

    fun openUpdateDialog() {
        if (updateInfo?.hasUpdate == true) showUpdateDialog = true
    }

    fun closeUpdateDialog() {
        val info = updateInfo
        if (info != null && info.forceUpdate) return
        showUpdateDialog = false
    }

    /** Manual update: open the mirrored direct asset link. */
    private fun openManualUpdate(info: UpdateInfo) {
        val url = UpdateSupport.manualDownloadUrl(info)
        if (url.isBlank() || !UpdateSupport.openUrl(appContext, url)) {
            notify(if (url.isBlank()) "手动更新链接为空，请稍后重试" else "无法打开浏览器，请手动访问 $url")
        } else {
            updateStatus = "已打开镜像下载直链，请手动下载并安装/替换文件"
        }
    }

    /** Primary update action: start download, request install permission, or
     * launch the system package installer, depending on current state. */
    fun startOrInstallUpdate() {
        val info = updateInfo ?: return
        if (updateDownloading) return
        val staged = updateStagedPath
        if (staged != null && File(staged).exists()) {
            if (!UpdateSupport.canInstallPackages(appContext)) {
                updateStatus = "请允许本应用安装未知应用，返回后再次点击“安装更新”"
                if (!UpdateSupport.openInstallPermissionSettings(appContext)) {
                    notify("无法打开安装权限设置，请在系统设置中允许本应用安装未知应用")
                }
                return
            }
            if (UpdateSupport.installApk(appContext, File(staged))) {
                updateStatus = "已调起系统安装器，请按系统提示完成安装"
                if (!info.forceUpdate) showUpdateDialog = false
            } else {
                updateStatus = "无法调起系统安装器，请检查安装权限后重试"
                notify(updateStatus)
            }
            return
        }
        if (!UpdateSupport.canAutoUpdate(info)) {
            openManualUpdate(info)
            return
        }
        val asset = UpdateSupport.selectAndroidAsset(info) ?: run {
            openManualUpdate(info)
            return
        }
        updateDownloading = true
        updateDownloadProgress = 0f
        updateStatus = "正在下载更新包…"
        updateError = null
        viewModelScope.launch {
            var lastPercent = -1
            val result = runCatching {
                withContext(Dispatchers.IO) {
                    UpdateSupport.downloadUpdateApk(appContext, asset) { done, total ->
                        if (total > 0) {
                            val pct = ((done * 100) / total).toInt().coerceIn(0, 100)
                            if (pct != lastPercent) {
                                lastPercent = pct
                                viewModelScope.launch(Dispatchers.Main.immediate) {
                                    updateDownloadProgress = pct / 100f
                                    updateStatus = "正在下载更新包… $pct%"
                                }
                            }
                        } else if (done > 0 && done % (2 * 1024 * 1024) < 64 * 1024) {
                            viewModelScope.launch(Dispatchers.Main.immediate) {
                                updateStatus = "正在下载更新包… ${"%.1f".format(done / 1048576.0)} MB"
                            }
                        }
                    }
                }
            }
            updateDownloading = false
            result.onSuccess { file ->
                updateStagedPath = file.absolutePath
                updateDownloadProgress = 1f
                updateStatus = "更新包下载并校验完成"
                startOrInstallUpdate()
            }.onFailure { e ->
                updateDownloadProgress = -1f
                updateStatus = "自动更新失败：${friendly(e)}"
                notify(updateStatus)
            }
        }
    }
}
