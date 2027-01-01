package com.bilidl.app

import org.json.JSONArray
import org.json.JSONObject

data class SettingOption(val value: String, val label: String)

data class SettingField(
    val path: String,
    val label: String,
    val type: String, // bool | select | number | text | template
    val options: List<SettingOption> = emptyList(),
    val min: Int? = null,
    val max: Int? = null,
    val desc: String = "",
    val placeholder: String = "",
)

data class SettingSection(
    val id: String,
    val title: String,
    val desc: String,
    val fields: List<SettingField>,
)

private fun bool(path: String, label: String, desc: String) = SettingField(path, label, "bool", desc = desc)
private fun number(path: String, label: String, min: Int, max: Int, desc: String) =
    SettingField(path, label, "number", min = min, max = max, desc = desc)
private fun text(path: String, label: String, desc: String, placeholder: String = "") =
    SettingField(path, label, "text", desc = desc, placeholder = placeholder)
private fun select(path: String, label: String, desc: String, vararg opts: Pair<String, String>) =
    SettingField(path, label, "select", options = opts.map { SettingOption(it.first, it.second) }, desc = desc)
private fun template(path: String, label: String, desc: String, placeholder: String) =
    SettingField(path, label, "template", desc = desc, placeholder = placeholder)

val SETTINGS_SECTIONS: List<SettingSection> = listOf(
    SettingSection(
        "general", "常规", "主题、窗口行为、完成动作与通知。开关即时保存。",
        listOf(
            select("general.theme", "主题", "界面配色；跟随系统会随 Android 深色模式自动切换。", "light" to "浅色", "dark" to "深色", "system" to "跟随系统"),
            bool("general.start_maximized", "启动时最大化", "仅 Windows 桌面版生效；Android 仅保存该值。"),
            bool("general.minimize_to_tray", "最小化到托盘", "仅 Windows 桌面版生效；Android 仅保存该值。"),
            bool("general.single_instance", "单实例", "仅 Windows 桌面版生效；Android 本身为单实例应用。"),
            bool("general.completion_notify", "完成后通知", "任务完成或失败时发送系统通知和页内提示。"),
            bool("general.completion_open_dir", "完成后打开目录", "Android 上为下载成功后自动打开保存的文件；后台定时下载由通知提示。"),
            bool("general.autostart", "开机自启", "仅 Windows 桌面版生效；Android 仅保存该值。"),
            bool("general.clipboard_watch", "剪贴板监听", "开启后在前台定时读取剪贴板，识别到 B 站链接或分享文案时提示，可一键填入；可随时关闭。"),
            text("general.webhook_url", "完成 Webhook", "任务完成或失败时 POST JSON：含每个条目的标题、分P、UP主、位置、状态；直播录制完成也会发送（含房间号、主播、录制时长）。", "https://example.com/webhook（留空关闭）"),
        )
    ),
    SettingSection(
        "download", "下载", "新任务默认的下载参数；下载页可单次修改，显式任务参数优先。",
        listOf(
            select("download.quality", "默认画质", "best 自动选择该视频最高可用画质。",
                "best" to "best · 自动最高", "8k" to "8K", "dolby" to "杜比视界", "hdr" to "HDR 真彩", "sdr" to "SDR 增强",
                "4k" to "4K", "1080p60" to "1080P 60帧", "1080p+" to "1080P 高码率", "1080p" to "1080P",
                "720p60" to "720P 60帧", "720p" to "720P", "480p" to "480P", "360p" to "360P", "240p" to "240P"),
            select("download.codec", "编码偏好", "HEVC / AV1 与 AVC 一样都是常用编码，可按设备兼容性或体积偏好选择。",
                "auto" to "auto · 优先 AVC", "avc" to "AVC / H.264", "hevc" to "HEVC / H.265", "av1" to "AV1"),
            select("download.audio", "音轨偏好", "默认选择最高码率的普通音轨。",
                "auto" to "auto · 自动最高码率", "192k" to "192K", "132k" to "132K", "64k" to "64K", "dolby" to "杜比全景声", "hires" to "Hi-Res 无损", "none" to "none · 不要音频"),
            bool("download.audio_only", "默认仅音频", "新任务默认不下载视频，只提取音频。"),
            bool("download.all_pages", "默认全部 P / 全集", "新任务默认选中全部分 P / 剧集 / UP 主与收藏夹条目。"),
            select("download.container", "视频容器", "默认输出 mp4；mkv 更适合多条字幕/音轨。", "mp4" to "mp4", "mkv" to "mkv"),
            select("download.audio_format", "仅音频格式", "仅音频模式使用的输出格式。",
                "" to "自动（普通 m4a / Hi-Res flac）", "m4a" to "m4a", "flac" to "flac", "aac" to "aac", "wav" to "wav"),
            number("download.jobs", "并发数", 1, 8, "同时处理的任务数（1–8）。"),
            number("download.retries", "失败重试", 0, 10, "单个文件失败后的重试次数（0–10）。"),
            number("download.timeout_sec", "请求超时（秒）", 5, 300, "单次 API 请求超时时间。"),
            number("download.segments", "单文件分片数", 1, 16, "1=关闭；2–16 对支持 Range 的大文件使用并行分片下载。"),
            number("download.speed_limit_kb", "限速（KB/s）", 0, 1048576, "每个文件的下载限速；0=不限速。"),
            number("download.disk_warn_gb", "磁盘不足提醒（GB）", 0, 10240, "目标磁盘剩余空间低于该值时提醒；0=关闭。"),
            bool("download.auto_quality_fallback", "自动清晰度回退", "请求的清晰度不可用时自动选最接近的较低清晰度；关闭后直接报错。"),
            bool("download.stop_on_error", "批量遇错停止", "批量任务遇到第一个失败后停止后续条目；默认继续并汇总失败。"),
        )
    ),
    SettingSection(
        "naming", "保存与命名", "按 UP 主共用同一个文件夹，不按视频再建子文件夹；分 P 用标题/BV号 + P 序号区分。",
        listOf(
            text("naming.default_dir", "默认输出目录", "Android 固定发布到系统 Download/bilidl；此处填写的相对子目录会追加在其后（如 bili-dl/收藏），绝对路径里的 Download/bilidl 前缀会自动识别。留空 = Download/bilidl。", "留空 = Download/bilidl"),
            select("naming.folder_mode", "文件夹模式", "按 UP 主：同一 UP 主的所有视频（包括单个视频）都放进同一个 UP 主文件夹，不按视频再建子文件夹；字幕/封面/弹幕/元数据等附加文件与视频放在同一 UP 主文件夹内。无 UP 主信息时按合集 / 收藏夹 / 来源标题分组。",
                "uploader" to "按 UP 主共用文件夹（推荐）", "source" to "按合集 / 收藏夹 / 来源标题"),
            template("naming.template", "命名模板", "可用变量：{title} {part} {p} {label} {bv} {up} {date} {quality} {type} {cid} {aid} {ep} {season}；用 / 分隔子目录（输出目录为根）。", "如 {up}/{date}/{title} [{bv}]-P{p}（留空使用内置命名）"),
            select("naming.conflict", "同名冲突处理", "输出文件已存在时的处理策略。",
                "skip" to "跳过", "rename" to "自动重命名（加 (1)）", "overwrite" to "覆盖"),
            bool("naming.dedupe", "已下载去重", "记录已完成视频；下次遇到同一视频且文件仍存在时自动跳过。Android 11+ 建议授予“所有文件访问权限”；Android 10 及未授权时通过 MediaStore 校验主文件，附加文件或已删除文件的校验能力有限。"),
            text("naming.temp_dir", "临时目录", "下载中的 .part / 分片 / 混流临时文件位置，成功后自动清理。Android 上相对路径会放在当前任务暂存目录内；留空 = 输出目录/.bilidl-tmp。", "留空 = 输出目录/.bilidl-tmp"),
        )
    ),
    SettingSection(
        "extras", "字幕与附加", "新任务默认的附带文件与弹幕格式。",
        listOf(
            bool("extras.subtitle", "下载字幕", "保存匹配字幕为 SRT。"),
            text("extras.sub_lang", "字幕语言", "勾选下载或内嵌字幕时生效。", "留空 = 默认中文优先，如 zh-CN / en-US / all"),
            bool("extras.embed_subtitle", "内嵌字幕", "将首选字幕内嵌到视频并同时保存 SRT。"),
            bool("extras.cover", "下载封面", "保存视频/直播封面到视频同目录。"),
            bool("extras.danmaku", "下载弹幕", "普通视频 / 番剧 / 课程可用。"),
            select("extras.danmaku_format", "弹幕格式", "ass 会转换为带颜色和滚动效果的 ASS 字幕。", "xml" to "xml", "ass" to "ass · 字幕样式"),
            bool("extras.save_info", "保存元数据", "保存视频信息与所选流信息 JSON。"),
        )
    ),
    SettingSection(
        "network", "网络与账号", "代理、UA、请求节奏、重试退避与账号池策略。",
        listOf(
            text("network.proxy", "代理", "留空直连；支持 http:// 或 socks5://。", "http://127.0.0.1:7890 或 socks5://127.0.0.1:1080"),
            text("network.user_agent", "User-Agent", "自定义 API 请求 UA。", "留空使用内置桌面 Chrome UA"),
            number("network.request_interval_min_ms", "请求间隔下限（ms）", 0, 60000, "每次 API 请求之间的随机间隔下限；0=不等待。"),
            number("network.request_interval_max_ms", "请求间隔上限（ms）", 0, 60000, "随机间隔上限（不能小于下限）。"),
            select("network.retry_backoff", "重试退避方式", "下载失败重试时的等待策略，上限由下一项控制。",
                "exponential" to "指数退避（1s、2s、4s…）", "fixed" to "固定 1 秒"),
            number("network.retry_max_wait_sec", "重试最长等待（秒）", 1, 120, "单次重试等待上限。"),
            number("network.connect_timeout_sec", "连接超时（秒）", 3, 120, "TLS 握手 / 建立连接超时。"),
            number("network.read_timeout_sec", "响应超时（秒）", 5, 600, "等待 API 响应头的超时。"),
            select("accounts.rotation", "账号轮换策略", "账号池遇到风控 / 失效时的切换方式。",
                "round_robin" to "按顺序轮询（默认）", "priority" to "优先第一个可用账号", "least_used" to "最少使用优先"),
            bool("accounts.auto_switch_412", "遇 412 自动切换账号", "遇到 HTTP 412 / 风控码 -412 时自动切换到下一个账号；关闭后直接报错。"),
            bool("accounts.auto_refresh_cookie", "Cookie 自动续期", "登录失效时尝试用已保存的 Refresh Token 自动续期后再继续任务。"),
            bool("accounts.health_check_on_start", "启动时账号健康检查", "应用启动后检测登录状态并提示结果。"),
        )
    ),
    SettingSection(
        "live", "直播", "直播录制等待、分段与临时格式。",
        listOf(
            bool("live.wait_live", "未开播时等待并自动录制", "直播未开播时持续检查，检测到开播后自动开始录制。"),
            number("live.poll_interval_sec", "开播轮询间隔（秒）", 3, 300, "等待开播时每隔多久检查一次（3–300）。"),
            number("live.segment_minutes", "录制分段（分钟）", 0, 1440, "0=单个文件；大于 0 时每 N 分钟切一段，结束后逐段转封装。"),
            select("live.format", "临时录制格式", "录制时的临时封装，结束后自动转封装为最终 mp4。", "ts" to "ts", "flv" to "flv"),
        )
    ),
    SettingSection(
        "advanced", "高级与诊断", "ffmpeg 路径、日志、诊断导出与恢复默认。",
        listOf(
            text("advanced.ffmpeg", "ffmpeg 路径", "Android 默认使用应用内置 ffmpeg；可填写外部可执行文件绝对路径覆盖，留空即用内置。", "留空 = 使用内置 ffmpeg"),
            select("advanced.log_level", "日志级别", "控制下载/直播任务日志：debug 含调试信息，info 默认，warn 仅警告与错误，error 仅错误；进度条与下载结果不受影响。",
                "debug" to "debug", "info" to "info", "warn" to "warn", "error" to "error"),
            number("advanced.log_retention_days", "日志保留天数", 1, 365, "Android 端 logs/ 目录中任务日志的保留天数，启动和保存设置时清理过期日志。"),
        )
    ),
)

val SETTINGS_PRESETS_DESC =
    "预设会保存「下载 / 保存与命名 / 字幕与附加」三组的完整快照。应用预设会直接覆盖这三组设置。所有校验在 Go 核心层完成。"

// JSON helpers

fun JSONObject.deepCopy(): JSONObject = JSONObject(toString())
fun JSONArray.deepCopy(): JSONArray = JSONArray(toString())

fun jsonGetPath(root: JSONObject, path: String): Any? {
    val parts = path.split('.')
    var cur: Any = root
    for (p in parts) {
        if (cur !is JSONObject) return null
        cur = cur.opt(p) ?: return null
    }
    return if (cur == JSONObject.NULL) null else cur
}

fun JSONObject.deepPutPath(path: String, value: Any?): JSONObject {
    val copy = deepCopy()
    val parts = path.split('.')
    var cur = copy
    for (i in 0 until parts.size - 1) {
        val key = parts[i]
        var next = cur.optJSONObject(key)
        if (next == null) {
            next = JSONObject()
            cur.put(key, next)
        }
        cur = next
    }
    cur.put(parts.last(), value ?: JSONObject.NULL)
    return copy
}

fun JSONObject.getStr(path: String, def: String = ""): String {
    val v = jsonGetPath(this, path) ?: return def
    return if (v == JSONObject.NULL) def else v.toString()
}

fun JSONObject.getBool(path: String, def: Boolean = false): Boolean {
    val v = jsonGetPath(this, path) ?: return def
    return when (v) {
        is Boolean -> v
        is String -> v.equals("true", true) || v == "1"
        is Number -> v.toInt() != 0
        else -> def
    }
}

fun JSONObject.getInt(path: String, def: Int = 0): Int {
    val v = jsonGetPath(this, path) ?: return def
    return when (v) {
        is Number -> v.toInt()
        is String -> v.trim().toIntOrNull() ?: def
        else -> def
    }
}

fun JSONObject.setBool(path: String, value: Boolean): JSONObject = deepPutPath(path, value)
fun JSONObject.setInt(path: String, value: Int): JSONObject = deepPutPath(path, value)
fun JSONObject.setStr(path: String, value: String): JSONObject = deepPutPath(path, value)

fun settingsSummary(raw: JSONObject): String {
    val q = raw.getStr("download.quality", "best")
    val c = raw.getStr("download.codec", "auto")
    val container = raw.getStr("download.container", "mp4")
    val jobs = raw.getInt("download.jobs", 1)
    val folder = raw.getStr("naming.folder_mode", "uploader")
    val conflict = raw.getStr("naming.conflict", "skip")
    return "画质 $q · 编码 $c · 容器 $container · 并发 $jobs · 文件夹 $folder · 冲突 $conflict"
}

fun templatePreviewText(tpl: String, defaultDir: String = ""): String {
    val raw = tpl.trim()
    if (raw.isEmpty()) return "留空：使用内置默认命名（遵循「文件夹模式」规则，例如输出目录/UP主名/视频标题.mp4）"
    val sample = raw
        .replace("{up}", "某UP主").replace("{owner}", "某UP主")
        .replace("{date}", "20261224").replace("{title}", "视频标题")
        .replace("{bv}", "BV1GJ411x7h7").replace("{bvid}", "BV1GJ411x7h7")
        .replace("{p}", "1").replace("{part}", "分P标题").replace("{label}", "P1")
        .replace("{quality}", "1080p").replace("{type}", "video")
        .replace("{cid}", "123456789").replace("{aid}", "12345678")
        .replace("{ep}", "1").replace("{season}", "1")
    val base = StoragePublisher.displayRoot(defaultDir).trimEnd('/')
    return "预览：$base/$sample.mp4"
}

// Task-level options (defaults come from settings, overridden per task)

data class TaskOptions(
    val quality: String = "best",
    val codec: String = "auto",
    val audio: String = "auto",
    val audioOnly: Boolean = false,
    val allPages: Boolean = false,
    val includeExtras: Boolean = false,
    val container: String = "mp4",
    val audioFormat: String = "",
    val subtitle: Boolean = false,
    val subLang: String = "",
    val embedSubtitle: Boolean = false,
    val cover: Boolean = false,
    val danmaku: Boolean = false,
    val danmakuFormat: String = "xml",
    val saveInfo: Boolean = false,
    val jobs: Int = 1,
    val retries: Int = 3,
    val conflict: String = "skip",
    val keepTemp: Boolean = false,
    val template: String = "",
    val folderMode: String = "uploader",
    val dedupe: Boolean = false,
    val tempDir: String = "",
    val segments: Int = 1,
    val speedLimitKb: Int = 0,
    val diskWarnGb: Int = 2,
    val timeoutSec: Int = 45,
    val noQualityFallback: Boolean = false,
    val stopOnError: Boolean = false,
    val liveFormat: String = "ts",
    val waitLive: Boolean = false,
    val segmentMinutes: Int = 0,
    val pollIntervalSec: Int = 10,
) {
    val overwrite: Boolean get() = conflict == "overwrite"

    fun toRequestMap(): Map<String, Any> = mapOf(
        "quality" to quality,
        "codec" to codec,
        "audio" to audio,
        "audio_only" to audioOnly,
        "all" to allPages,
        "include_extras" to includeExtras,
        "container" to container,
        "audio_format" to audioFormat,
        "subtitle" to subtitle,
        "sub_lang" to subLang,
        "embed_subtitle" to embedSubtitle,
        "cover" to cover,
        "danmaku" to danmaku,
        "danmaku_format" to danmakuFormat,
        "save_info" to saveInfo,
        "jobs" to jobs,
        "retries" to retries,
        "conflict" to conflict,
        "overwrite" to overwrite,
        "keep_temp" to keepTemp,
        "template" to template,
        "folder_mode" to folderMode,
        "dedupe" to dedupe,
        "temp_dir" to tempDir,
        "segments" to segments,
        "speed_limit_kb" to speedLimitKb,
        "disk_warn_gb" to diskWarnGb,
        "timeout_sec" to timeoutSec,
        "no_quality_fallback" to noQualityFallback,
        "stop_on_error" to stopOnError,
        "live_format" to liveFormat,
        "wait_live" to waitLive,
        "segment_minutes" to segmentMinutes,
        "poll_interval_sec" to pollIntervalSec,
    )

    companion object {
        fun fromSettings(s: JSONObject): TaskOptions {
            val conflict = s.getStr("naming.conflict", "skip")
            return TaskOptions(
                quality = s.getStr("download.quality", "best").ifBlank { "best" },
                codec = s.getStr("download.codec", "auto").ifBlank { "auto" },
                audio = s.getStr("download.audio", "auto").ifBlank { "auto" },
                audioOnly = s.getBool("download.audio_only", false),
                allPages = s.getBool("download.all_pages", false),
                includeExtras = false,
                container = s.getStr("download.container", "mp4").ifBlank { "mp4" },
                audioFormat = s.getStr("download.audio_format", ""),
                subtitle = s.getBool("extras.subtitle", false),
                subLang = s.getStr("extras.sub_lang", ""),
                embedSubtitle = s.getBool("extras.embed_subtitle", false),
                cover = s.getBool("extras.cover", false),
                danmaku = s.getBool("extras.danmaku", false),
                danmakuFormat = s.getStr("extras.danmaku_format", "xml").ifBlank { "xml" },
                saveInfo = s.getBool("extras.save_info", false),
                jobs = s.getInt("download.jobs", 1).coerceIn(1, 8),
                retries = s.getInt("download.retries", 3).coerceIn(0, 10),
                conflict = conflict.ifBlank { "skip" },
                keepTemp = false,
                template = s.getStr("naming.template", ""),
                folderMode = s.getStr("naming.folder_mode", "uploader").ifBlank { "uploader" },
                dedupe = s.getBool("naming.dedupe", false),
                tempDir = s.getStr("naming.temp_dir", ""),
                segments = s.getInt("download.segments", 1).coerceIn(1, 16),
                speedLimitKb = s.getInt("download.speed_limit_kb", 0).coerceAtLeast(0),
                diskWarnGb = s.getInt("download.disk_warn_gb", 2).coerceAtLeast(0),
                timeoutSec = s.getInt("download.timeout_sec", 45).coerceAtLeast(5),
                noQualityFallback = !s.getBool("download.auto_quality_fallback", true),
                stopOnError = s.getBool("download.stop_on_error", false),
                liveFormat = s.getStr("live.format", "ts").ifBlank { "ts" },
                waitLive = s.getBool("live.wait_live", false),
                segmentMinutes = s.getInt("live.segment_minutes", 0).coerceAtLeast(0),
                pollIntervalSec = s.getInt("live.poll_interval_sec", 10).coerceAtLeast(3),
            )
        }
    }
}

/** Fields exposed in the download task card that count towards "已修改". */
val TASK_OVERRIDE_KEYS = listOf(
    "quality", "codec", "audio", "audio_only", "all", "include_extras", "container", "audio_format",
    "subtitle", "sub_lang", "embed_subtitle", "cover", "danmaku", "danmaku_format", "save_info",
    "jobs", "retries", "conflict", "overwrite", "keep_temp", "template", "folder_mode", "dedupe", "temp_dir",
    "segments", "speed_limit_kb", "disk_warn_gb", "timeout_sec", "no_quality_fallback", "stop_on_error",
    "live_format", "wait_live", "segment_minutes", "poll_interval_sec",
)

fun taskModifiedKeys(current: TaskOptions, defaults: TaskOptions): List<String> {
    val a = current.toRequestMap()
    val b = defaults.toRequestMap()
    return TASK_OVERRIDE_KEYS.filter { key ->
        val va = a[key]
        val vb = b[key]
        // Treat "best"/default quality as modified only if explicitly different.
        (va?.toString() ?: "") != (vb?.toString() ?: "")
    }
}

fun qnForQualityString(q: String, qualities: List<QualityOption>, recommendedQn: Int): Int? {
    val s = q.trim().lowercase()
    if (s.isEmpty() || s == "best") return qualities.firstOrNull { it.qn == recommendedQn }?.qn ?: recommendedQn.takeIf { it > 0 }
    s.toIntOrNull()?.let { n -> return qualities.firstOrNull { it.qn == n }?.qn ?: n }
    val aliases = mapOf(
        "8k" to listOf(127),
        "dolby" to listOf(126),
        "dolbyvision" to listOf(126),
        "hdr" to listOf(125),
        "sdr" to listOf(122),
        "4k" to listOf(120, 116),
        "1080p60" to listOf(116),
        "1080p+" to listOf(112),
        "1080pplus" to listOf(112),
        "1080p" to listOf(80),
        "720p60" to listOf(74, 64),
        "720p" to listOf(64),
        "480p" to listOf(32),
        "360p" to listOf(16),
        "240p" to listOf(6),
    )
    val wanted = aliases[s] ?: return null
    return qualities.firstOrNull { it.qn in wanted }?.qn
}
