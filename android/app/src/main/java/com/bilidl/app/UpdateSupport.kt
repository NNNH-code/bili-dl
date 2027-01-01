package com.bilidl.app

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest
import java.util.Locale
import java.util.concurrent.atomic.AtomicLong

/** In-app update helpers: asset selection, download + SHA-256 verification and
 * Android package installer launch through FileProvider. */
object UpdateSupport {
    const val MAX_UPDATE_APK_BYTES = 512L * 1024 * 1024
    private val nextRef = AtomicLong()

    /** Only these hosts may be opened in the browser / downloader. Anything
     * else (javascript:, file:, intent:, arbitrary web pages from a tampered
     * mirror response) is rejected. */
    private val allowedUpdateHosts = setOf(
        "github.com",
        "v4.gh-proxy.org",
        "objects.githubusercontent.com",
        "release-assets.githubusercontent.com",
        "github-releases.githubusercontent.com",
    )

    private fun isRepoPath(host: String, path: String): Boolean {
        val h = host.lowercase(Locale.ROOT)
        return when (h) {
            "github.com" -> path.startsWith("/NNNH-code/bili-dl/")
            "v4.gh-proxy.org" -> path.startsWith("/https://github.com/NNNH-code/bili-dl/")
            else -> false
        }
    }

    fun isAllowedUpdateUrl(raw: String): Boolean {
        val u = runCatching { URL(raw.trim()) }.getOrNull() ?: return false
        if (!u.protocol.equals("https", ignoreCase = true)) return false
        val host = u.host?.lowercase(Locale.ROOT) ?: return false
        val path = u.path ?: ""
        return if (host == "github.com" || host == "v4.gh-proxy.org") {
            isRepoPath(host, path)
        } else {
            host in allowedUpdateHosts
        }
    }

    private fun isAllowedRedirectUrl(raw: String): Boolean {
        val u = runCatching { URL(raw) }.getOrNull() ?: return false
        if (!u.protocol.equals("https", ignoreCase = true)) return false
        val host = u.host?.lowercase(Locale.ROOT) ?: return false
        if (host == "github.com" || host == "v4.gh-proxy.org") {
            return isRepoPath(host, u.path ?: "")
        }
        return host in allowedUpdateHosts
    }

    fun normalizeSha(value: String): String {
        val s = value.trim().lowercase().removePrefix("sha256:").trim()
        return if (s.length == 64 && s.all { it in "0123456789abcdef" }) s else ""
    }

    fun sha256(context: Context, uri: Uri): String {
        val md = MessageDigest.getInstance("SHA-256")
        val input = context.contentResolver.openInputStream(uri)
            ?: throw IllegalStateException("无法打开所选文件")
        input.use { stream ->
            val buf = ByteArray(64 * 1024)
            while (true) {
                val n = stream.read(buf)
                if (n <= 0) break
                md.update(buf, 0, n)
            }
        }
        return md.digest().joinToString("") { "%02x".format(it) }
    }

    fun sha256File(file: File): String {
        val md = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { stream ->
            val buf = ByteArray(64 * 1024)
            while (true) {
                val n = stream.read(buf)
                if (n <= 0) break
                md.update(buf, 0, n)
            }
        }
        return md.digest().joinToString("") { "%02x".format(it) }
    }

    fun openUrl(context: Context, url: String): Boolean {
        if (url.isBlank() || !isAllowedUpdateUrl(url)) return false
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(url.trim())).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        return runCatching { context.startActivity(intent) }.isSuccess
    }

    /** Prefer the official APK matching the device primary ABI (arm64-v8a or x86_64). */
    fun selectAndroidAsset(info: UpdateInfo): UpdateAsset? {
        val supportedAbis = runCatching { Build.SUPPORTED_ABIS.toList() }.getOrDefault(emptyList())
        return selectAndroidAssetFor(info, supportedAbis)
    }

    internal fun selectAndroidAssetFor(info: UpdateInfo, supportedAbis: List<String>): UpdateAsset? {
        val apks = info.assets.filter {
            it.name.lowercase(Locale.ROOT).endsWith(".apk") && it.url.isNotBlank()
        }
        val preferred = if (supportedAbis.any { it.equals("x86_64", ignoreCase = true) }) "x86_64" else "arm64"
        return apks.firstOrNull {
            val n = it.name.lowercase(Locale.ROOT)
            n.contains("android") && n.contains(preferred)
        } ?: apks.firstOrNull {
            val n = it.name.lowercase(Locale.ROOT)
            n.contains("android") && n.contains("arm64")
        } ?: apks.firstOrNull { it.name.lowercase(Locale.ROOT).contains("android") }
            ?: apks.firstOrNull()
    }

    fun canAutoUpdate(info: UpdateInfo): Boolean {
        if (info.manualUpdate) return false
        val asset = selectAndroidAsset(info) ?: return false
        return asset.url.isNotBlank() && normalizeSha(asset.sha256).isNotEmpty()
    }

    fun manualDownloadUrl(info: UpdateInfo): String {
        val asset = selectAndroidAsset(info)
        return if (asset != null && asset.url.isNotBlank()) asset.url else info.htmlUrl
    }

    private fun openFollowing(startUrl: String): HttpURLConnection {
        if (!isAllowedUpdateUrl(startUrl)) throw IllegalStateException("更新下载地址不在允许的 HTTPS 白名单内")
        var current = URL(startUrl)
        repeat(6) {
            val conn = (current.openConnection() as HttpURLConnection).apply {
                connectTimeout = 20_000
                readTimeout = 60_000
                instanceFollowRedirects = false
                setRequestProperty("User-Agent", "bili-dl-android-updater")
            }
            val code = conn.responseCode
            if (code in 300..399 && code != HttpURLConnection.HTTP_NOT_MODIFIED) {
                val location = conn.getHeaderField("Location")
                conn.disconnect()
                if (location.isNullOrBlank()) throw IllegalStateException("下载更新失败：HTTP $code（缺少跳转地址）")
                val next = URL(current, location)
                // Never downgrade to HTTP and never follow a redirect off the
                // allowlist.
                if (!isAllowedRedirectUrl(next.toString())) {
                    throw IllegalStateException("下载更新失败：重定向目标不在允许的 HTTPS 域名内")
                }
                current = next
                return@repeat
            }
            if (code !in 200..299) {
                conn.disconnect()
                throw IllegalStateException("下载更新失败：HTTP $code")
            }
            return conn
        }
        throw IllegalStateException("下载更新失败：重定向次数过多")
    }

    /** Download the APK into cacheDir/updates, reporting progress, and delete it
     * if its SHA-256 does not match the release digest. */
    fun downloadUpdateApk(
        context: Context,
        asset: UpdateAsset,
        onProgress: (downloaded: Long, total: Long) -> Unit = { _, _ -> },
    ): File {
        val expected = normalizeSha(asset.sha256)
        if (expected.length != 64) {
            throw IllegalStateException("更新包缺少有效的 SHA-256 摘要，无法自动校验")
        }
        if (asset.url.isBlank()) throw IllegalStateException("更新包缺少下载地址")
        if (asset.size < 0 || asset.size > MAX_UPDATE_APK_BYTES) {
            throw IllegalStateException("更新包声明的体积异常（超过 512 MB 上限）")
        }
        val dir = File(context.cacheDir, "updates").apply { mkdirs() }
        val part = File(dir, "bilidl-update.apk.part")
        val dest = File(dir, "bilidl-update.apk")
        dest.delete()
        part.delete()
        val conn = openFollowing(asset.url)
        try {
            val headerLength = conn.contentLengthLong
            if (headerLength > MAX_UPDATE_APK_BYTES) {
                throw IllegalStateException("更新包体积超过 512 MB 上限，已中止下载")
            }
            if (asset.size > 0 && headerLength > 0 && headerLength != asset.size) {
                throw IllegalStateException("更新包体积与签名清单不一致，已中止下载")
            }
            val total = headerLength.takeIf { it > 0 } ?: asset.size
            var done = 0L
            conn.inputStream.use { input ->
                part.outputStream().use { out ->
                    val buf = ByteArray(64 * 1024)
                    while (true) {
                        val n = input.read(buf)
                        if (n <= 0) break
                        done += n
                        if (done > MAX_UPDATE_APK_BYTES) {
                            throw IllegalStateException("更新包体积超过 512 MB 上限，已中止下载")
                        }
                        if (asset.size > 0 && done > asset.size) {
                            throw IllegalStateException("更新包实际体积超过签名清单声明，已中止下载")
                        }
                        out.write(buf, 0, n)
                        onProgress(done, total)
                    }
                }
            }
            if (asset.size > 0 && done != asset.size) {
                throw IllegalStateException("更新包体积与签名清单不一致，已中止下载")
            }
        } catch (e: Exception) {
            part.delete()
            throw e
        } finally {
            conn.disconnect()
        }
        val actual = sha256File(part)
        if (actual != expected) {
            part.delete()
            throw IllegalStateException("更新包 SHA-256 校验失败，请重试")
        }
        if (dest.exists()) dest.delete()
        if (!part.renameTo(dest)) {
            part.copyTo(dest, overwrite = true)
            part.delete()
        }
        return dest
    }

    fun canInstallPackages(context: Context): Boolean =
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) true
        else context.packageManager.canRequestPackageInstalls()

    fun openInstallPermissionSettings(context: Context): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return false
        val direct = Intent(
            Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
            Uri.parse("package:${context.packageName}"),
        ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (runCatching { context.startActivity(direct) }.isSuccess) return true
        val details = Intent(
            Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
            Uri.parse("package:${context.packageName}"),
        ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        return runCatching { context.startActivity(details) }.isSuccess
    }

    /** Launch the system package installer for the downloaded APK. */
    fun installApk(context: Context, file: File): Boolean {
        if (!file.exists()) return false
        return runCatching {
            val uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", file)
            val intent = Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(uri, "application/vnd.android.package-archive")
                addFlags(
                    Intent.FLAG_GRANT_READ_URI_PERMISSION or
                        Intent.FLAG_ACTIVITY_NEW_TASK or
                        Intent.FLAG_ACTIVITY_CLEAR_TOP
                )
            }
            context.startActivity(intent)
        }.isSuccess
    }
}
