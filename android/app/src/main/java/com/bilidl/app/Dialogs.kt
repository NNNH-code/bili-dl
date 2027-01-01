package com.bilidl.app

import android.annotation.SuppressLint
import android.graphics.Bitmap
import android.graphics.Color as AndroidColor
import android.os.Handler
import android.os.Looper
import android.view.ViewGroup
import android.webkit.JavascriptInterface
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.viewinterop.AndroidView
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import org.json.JSONObject
import kotlin.coroutines.resume

// ---------- Cookie ----------

@Composable
fun CookieLoginDialog(vm: BilidlViewModel, onDismiss: () -> Unit) {
    var text by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    val clipboard = LocalClipboardManager.current
    AlertDialog(
        onDismissRequest = { if (!vm.loginBusy) onDismiss() },
        shape = RoundedCornerShape(26.dp),
        containerColor = MaterialTheme.colorScheme.surface,
        title = { Text("Cookie 登录", style = MaterialTheme.typography.titleLarge) },
        text = {
            Column {
                Text(
                    "支持直接粘贴 Cookie 请求头文本、JSON 导出或 Netscape cookies.txt（自动识别 SESSDATA / bili_jct）。",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Spacer(Modifier.height(10.dp))
                OutlinedTextField(
                    value = text,
                    onValueChange = { text = it; error = null },
                    modifier = Modifier.fillMaxWidth().heightIn(min = 130.dp, max = 220.dp),
                    placeholder = { Text("SESSDATA=...; bili_jct=...", style = MaterialTheme.typography.bodySmall) },
                    textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                    enabled = !vm.loginBusy,
                    shape = RoundedCornerShape(14.dp),
                )
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                    TextButton(
                        onClick = {
                            val pasted = clipboard.getText()?.text.orEmpty()
                            if (pasted.isNotBlank()) {
                                text = pasted
                                error = null
                            } else {
                                error = "剪贴板为空"
                            }
                        },
                        enabled = !vm.loginBusy,
                    ) { Text("从剪贴板粘贴") }
                    Spacer(Modifier.weight(1f))
                    if (vm.loginBusy) {
                        CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp)
                    }
                }
                error?.let {
                    Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                }
            }
        },
        confirmButton = {
            Button(
                onClick = {
                    if (text.isBlank()) {
                        error = "请粘贴 Cookie 内容"
                    } else {
                        vm.importCookie(
                            raw = text,
                            onSuccess = { onDismiss() },
                            onError = { error = it },
                        )
                    }
                },
                enabled = !vm.loginBusy && text.isNotBlank(),
            ) { Text("验证并保存") }
        },
        dismissButton = {
            TextButton(onClick = onDismiss, enabled = !vm.loginBusy) { Text("取消") }
        },
    )
}

// ---------- QR ----------

private fun makeQrBitmap(content: String, size: Int = 720): ImageBitmap? {
    return try {
        val hints = mapOf(
            EncodeHintType.MARGIN to 1,
            EncodeHintType.CHARACTER_SET to "UTF-8",
        )
        val matrix = QRCodeWriter().encode(content, BarcodeFormat.QR_CODE, size, size, hints)
        val pixels = IntArray(size * size)
        for (y in 0 until size) {
            val offset = y * size
            for (x in 0 until size) {
                pixels[offset + x] = if (matrix[x, y]) AndroidColor.BLACK else AndroidColor.WHITE
            }
        }
        Bitmap.createBitmap(pixels, size, size, Bitmap.Config.ARGB_8888).asImageBitmap()
    } catch (t: Throwable) {
        null
    }
}

@Composable
fun QrLoginDialog(
    vm: BilidlViewModel,
    onDismiss: () -> Unit,
    batchTotal: Int = 1,
    batchDelaySec: Int = 0,
) {
    var generation by remember { mutableStateOf(0) }
    var batchDone by remember { mutableStateOf(0) }
    var qr by remember { mutableStateOf<QrData?>(null) }
    var bitmap by remember { mutableStateOf<ImageBitmap?>(null) }
    var status by remember { mutableStateOf("正在获取二维码…") }
    var error by remember { mutableStateOf<String?>(null) }
    var remaining by remember { mutableStateOf(180) }
    var success by remember { mutableStateOf(false) }

    LaunchedEffect(generation) {
        qr = null
        bitmap = null
        error = null
        success = false
        remaining = 180
        status = "正在获取二维码…"
        val res = suspendCancellableCoroutine<Result<QrData>> { cont ->
            vm.qrStart { cont.resume(it) }
        }
        res.onSuccess { data ->
            qr = data
            status = "请使用哔哩哔哩手机客户端扫码"
            bitmap = withContext(Dispatchers.Default) { makeQrBitmap(data.url) }
            if (bitmap == null) error = "二维码生成失败，请点击刷新重试"
        }.onFailure {
            error = it.message ?: "获取二维码失败"
            status = ""
        }
    }

    LaunchedEffect(qr?.key, generation) {
        val key = qr?.key ?: return@LaunchedEffect
        var ticks = 0
        while (isActive && ticks < 100) {
            delay(1800)
            ticks++
            remaining = (180 - ticks * 1.8).toInt().coerceAtLeast(0)
            val res = suspendCancellableCoroutine<Result<QrPollData>> { cont ->
                vm.qrPoll(key) { cont.resume(it) }
            }
            var expired = false
            res.onSuccess { p ->
                when (p.status) {
                    0 -> {
                        success = true
                        status = "登录成功，正在进入…"
                        error = null
                    }
                    86038 -> {
                        expired = true
                        error = "二维码已过期，请点击刷新"
                        status = ""
                    }
                    else -> {
                        status = p.message.ifBlank { "等待扫码…" }
                    }
                }
            }.onFailure {
                status = "网络波动，正在重试…"
            }
            if (success) {
                batchDone++
                if (batchTotal > 1 && batchDone < batchTotal) {
                    status = "登录成功（$batchDone/$batchTotal），${batchDelaySec} 秒后生成下一个二维码…"
                    error = null
                    delay(batchDelaySec * 1000L)
                    generation++
                    return@LaunchedEffect
                }
                delay(500)
                onDismiss()
                return@LaunchedEffect
            }
            if (expired) break
        }
        if (isActive && ticks >= 100 && !success) {
            error = "二维码已过期，请点击刷新"
            status = ""
        }
    }

    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 24.dp),
            shape = RoundedCornerShape(28.dp),
            color = MaterialTheme.colorScheme.surface,
            tonalElevation = 4.dp,
        ) {
            Column(
                modifier = Modifier.padding(20.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        if (batchTotal > 1) "扫码登录（批量 ${minOf(batchDone + 1, batchTotal)}/$batchTotal）" else "扫码登录",
                        style = MaterialTheme.typography.titleLarge,
                        modifier = Modifier.weight(1f),
                    )
                    IconButton(onClick = onDismiss) { Icon(Icons.Default.Close, contentDescription = "关闭") }
                }
                Spacer(Modifier.height(4.dp))
                Box(
                    modifier = Modifier
                        .size(236.dp)
                        .clip(RoundedCornerShape(18.dp))
                        .background(Color.White)
                        .border(1.dp, MaterialTheme.colorScheme.outlineVariant, RoundedCornerShape(18.dp)),
                    contentAlignment = Alignment.Center,
                ) {
                    val bmp = bitmap
                    if (bmp != null) {
                        Image(
                            bitmap = bmp,
                            contentDescription = "登录二维码",
                            modifier = Modifier.size(212.dp),
                        )
                    } else if (error == null) {
                        CircularProgressIndicator(modifier = Modifier.size(32.dp), strokeWidth = 3.dp)
                    } else {
                        Text("无法显示", color = Color(0xFF888888), style = MaterialTheme.typography.bodySmall)
                    }
                }
                Spacer(Modifier.height(14.dp))
                if (success) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Icon(Icons.Default.CheckCircle, contentDescription = null, tint = Color(0xFF1BA672))
                        Spacer(Modifier.width(6.dp))
                        Text(status, style = MaterialTheme.typography.titleMedium, color = Color(0xFF1BA672))
                    }
                } else if (status.isNotBlank()) {
                    Text(
                        status,
                        style = MaterialTheme.typography.bodyMedium,
                        textAlign = TextAlign.Center,
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                    if (qr != null && error == null) {
                        Spacer(Modifier.height(4.dp))
                        Text(
                            "二维码有效期约 $remaining 秒",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
                error?.let {
                    Spacer(Modifier.height(6.dp))
                    Text(
                        it,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error,
                        textAlign = TextAlign.Center,
                    )
                }
                Spacer(Modifier.height(14.dp))
                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(
                        onClick = { generation++ },
                        modifier = Modifier.weight(1f),
                        enabled = !success,
                    ) {
                        Icon(Icons.Default.Refresh, contentDescription = null, modifier = Modifier.size(17.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("刷新")
                    }
                    Button(onClick = onDismiss, modifier = Modifier.weight(1f)) { Text("关闭") }
                }
            }
        }
    }
}

// ---------- SMS ----------

private enum class SmsStep { PHONE, CAPTCHA, CODE, SUCCESS }

private fun geetestHtml(gt: String, challenge: String): String {
    val gtJs = JSONObject.quote(gt)
    val chJs = JSONObject.quote(challenge)
    return """
        <!DOCTYPE html>
        <html lang="zh-CN">
        <head>
          <meta charset="utf-8">
          <meta name="viewport" content="width=device-width, initial-scale=1, maximum-scale=1, user-scalable=no">
          <meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline' https://static.geetest.com https://*.geetest.com; connect-src https://*.geetest.com https://static.geetest.com; img-src data: blob: https://*.geetest.com https://static.geetest.com; style-src 'unsafe-inline' https://*.geetest.com https://static.geetest.com; frame-src https://*.geetest.com; base-uri 'none'">
          <style>
            html, body { margin: 0; padding: 0; width: 100%; height: 100%; background: #ffffff; overflow: hidden;
              font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; }
            #wrap { width: 100%; height: 100%; display: flex; flex-direction: column; align-items: center;
              justify-content: flex-start; padding: 14px 6px 0 6px; box-sizing: border-box; }
            #tip { font-size: 13px; line-height: 20px; color: #6b7280; text-align: center; margin-bottom: 10px; }
            #captcha { width: 100%; display: flex; justify-content: center; }
          </style>
        </head>
        <body>
          <div id="wrap">
            <div id="tip">正在加载 B 站官方人机验证…</div>
            <div id="captcha"></div>
          </div>
          <script src="https://static.geetest.com/static/tools/gt.js"></script>
          <script>
            (function () {
              function post(kind, payload) {
                try {
                  var data = payload || {};
                  data.kind = kind;
                  if (window.BilidlBridge && window.BilidlBridge.postMessage) {
                    window.BilidlBridge.postMessage(JSON.stringify(data));
                  }
                } catch (e) {}
              }
              function fail(msg) {
                document.getElementById('tip').innerText = msg;
                post('error', { message: msg });
              }
              if (typeof window.initGeetest !== 'function') {
                fail('极验组件加载失败，请检查网络后重试');
                return;
              }
              window.initGeetest({
                gt: $gtJs,
                challenge: $chJs,
                offline: false,
                new_captcha: true,
                product: 'float',
                lang: 'zh-cn',
                width: '100%'
              }, function (captcha) {
                try {
                  captcha.appendTo('#captcha');
                  document.getElementById('tip').innerText = '请点击下方按钮完成人机验证';
                  captcha.onReady(function () { document.getElementById('tip').innerText = '请点击下方按钮完成人机验证'; });
                  captcha.onSuccess(function () {
                    var result = captcha.getValidate();
                    if (!result || !result.geetest_validate || !result.geetest_seccode) {
                      fail('验证结果不完整，请重新验证');
                      return;
                    }
                    document.getElementById('tip').innerText = '验证成功，正在发送验证码…';
                    post('success', {
                      validate: result.geetest_validate,
                      geetest_challenge: result.geetest_challenge || '',
                      seccode: result.geetest_seccode
                    });
                  });
                  captcha.onError(function () { fail('极验验证出错，请点击验证按钮重试'); });
                  captcha.onClose(function () { post('closed', {}); });
                } catch (e) {
                  fail('极验初始化异常，请重试');
                }
              });
            })();
          </script>
        </body>
        </html>
    """.trimIndent()
}

@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun GeetestWebView(
    captcha: CaptchaData,
    nonce: Int,
    onSuccess: (String, String) -> Unit,
    onError: (String) -> Unit,
) {
    val html = remember(captcha.gt, captcha.challenge, nonce) { geetestHtml(captcha.gt, captcha.challenge) }
    val successState = rememberUpdatedState(onSuccess)
    val errorState = rememberUpdatedState(onError)
    val height = ((LocalConfiguration.current.screenHeightDp * 0.56f).coerceIn(300f, 530f)).dp
    AndroidView(
        modifier = Modifier
            .fillMaxWidth()
            .height(height)
            .clip(RoundedCornerShape(16.dp))
            .background(Color.White),
        factory = { ctx ->
            WebView(ctx).apply {
                layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
                setBackgroundColor(AndroidColor.WHITE)
                settings.javaScriptEnabled = true
                settings.domStorageEnabled = true
                settings.loadWithOverviewMode = true
                settings.useWideViewPort = true
                settings.allowFileAccess = false
                settings.allowContentAccess = false
                settings.mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
                webViewClient = object : WebViewClient() {
                    override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                        val uri = request.url
                        val host = uri.host?.lowercase().orEmpty()
                        val allowed = uri.scheme == "https" && (
                            host == "passport.bilibili.com" || host == "geetest.com" || host.endsWith(".geetest.com")
                        )
                        return !allowed
                    }
                }
                addJavascriptInterface(object {
                    @JavascriptInterface
                    fun postMessage(raw: String) {
                        Handler(Looper.getMainLooper()).post {
                            val obj = runCatching { JSONObject(raw) }.getOrNull() ?: return@post
                            when (obj.optString("kind")) {
                                "success" -> {
                                    val validate = obj.optString("validate")
                                    val seccode = obj.optString("seccode")
                                    if (validate.isNotBlank() && seccode.isNotBlank()) {
                                        successState.value(validate, seccode)
                                    }
                                }
                                "error" -> errorState.value(obj.optString("message").ifBlank { "极验验证出错" })
                            }
                        }
                    }
                }, "BilidlBridge")
                tag = "geetest-$nonce"
                loadDataWithBaseURL("https://passport.bilibili.com/", html, "text/html", "utf-8", null)
            }
        },
        update = { view ->
            val expected = "geetest-$nonce"
            if (view.tag != expected) {
                view.tag = expected
                view.loadDataWithBaseURL("https://passport.bilibili.com/", html, "text/html", "utf-8", null)
            }
        },
    )
}

@Composable
fun SmsLoginDialog(
    vm: BilidlViewModel,
    onDismiss: () -> Unit,
    batchTotal: Int = 1,
    batchDelaySec: Int = 0,
) {
    var step by remember { mutableStateOf(SmsStep.PHONE) }
    var batchDone by remember { mutableStateOf(0) }
    var cid by remember { mutableStateOf("86") }
    var phone by remember { mutableStateOf("") }
    var captcha by remember { mutableStateOf<CaptchaData?>(null) }
    var nonce by remember { mutableStateOf(0) }
    var captchaKey by remember { mutableStateOf("") }
    var code by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    var loading by remember { mutableStateOf(false) }
    var sendingSms by remember { mutableStateOf(false) }
    var successSummary by remember { mutableStateOf("") }

    val busy = loading || sendingSms
    val close = { if (!busy) onDismiss() }

    fun fetchCaptcha() {
        if (loading) return
        loading = true
        error = null
        vm.smsCaptcha { r ->
            loading = false
            r.onSuccess {
                captcha = it
                nonce++
                step = SmsStep.CAPTCHA
                error = null
            }.onFailure {
                error = it.message ?: "获取人机验证失败"
                step = SmsStep.PHONE
            }
        }
    }

    fun submitGeetest(validate: String, seccode: String) {
        val cap = captcha ?: return
        if (sendingSms || loading) return
        sendingSms = true
        error = null
        vm.smsSend(phone.trim(), cid.trim(), cap, validate, seccode) { r ->
            sendingSms = false
            r.onSuccess { key ->
                captchaKey = key
                code = ""
                error = null
                step = SmsStep.CODE
            }.onFailure { e ->
                error = "发送验证码失败：${e.message ?: "请重试"}"
                // A Geetest validate token is single-use: fetch a fresh challenge for the retry.
                loading = true
                vm.smsCaptcha { cr ->
                    loading = false
                    cr.onSuccess {
                        captcha = it
                        nonce++
                    }.onFailure {
                        step = SmsStep.PHONE
                    }
                }
            }
        }
    }

    if (step == SmsStep.SUCCESS) {
        LaunchedEffect(step, batchDone) {
            delay(700)
            if (batchTotal > 1 && batchDone < batchTotal) {
                delay(batchDelaySec * 1000L)
                step = SmsStep.PHONE
                phone = ""
                code = ""
                error = null
                captcha = null
                captchaKey = ""
                successSummary = ""
            } else {
                onDismiss()
            }
        }
    }

    Dialog(onDismissRequest = close, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp),
            shape = RoundedCornerShape(28.dp),
            color = MaterialTheme.colorScheme.surface,
            tonalElevation = 4.dp,
        ) {
            Column(modifier = Modifier.padding(18.dp)) {
                Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(
                            if (batchTotal > 1) "短信登录（批量 ${minOf(batchDone + 1, batchTotal)}/$batchTotal）" else "短信登录",
                            style = MaterialTheme.typography.titleLarge,
                        )
                        Text(
                            when (step) {
                                SmsStep.PHONE -> if (batchTotal > 1 && batchDone > 0) "已完成 $batchDone/$batchTotal，继续登录下一个账号" else "使用手机验证码登录 B 站账号"
                                SmsStep.CAPTCHA -> "完成 B 站官方人机验证后发送短信"
                                SmsStep.CODE -> "输入收到的短信验证码"
                                SmsStep.SUCCESS -> "登录完成"
                            },
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    IconButton(onClick = close, enabled = !busy) {
                        Icon(Icons.Default.Close, contentDescription = "关闭")
                    }
                }
                Spacer(Modifier.height(10.dp))
                when (step) {
                    SmsStep.PHONE -> {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            OutlinedTextField(
                                value = cid,
                                onValueChange = { cid = it.filter { ch -> ch.isDigit() }.take(4); error = null },
                                label = { Text("区号") },
                                prefix = { Text("+") },
                                singleLine = true,
                                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                                modifier = Modifier.width(104.dp),
                                enabled = !busy,
                                shape = RoundedCornerShape(14.dp),
                            )
                            OutlinedTextField(
                                value = phone,
                                onValueChange = { phone = it.filter { ch -> ch.isDigit() }.take(15); error = null },
                                label = { Text("手机号") },
                                placeholder = { Text("请输入手机号") },
                                singleLine = true,
                                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Phone),
                                modifier = Modifier.weight(1f),
                                enabled = !busy,
                                shape = RoundedCornerShape(14.dp),
                            )
                        }
                        Spacer(Modifier.height(8.dp))
                        Text(
                            "中国大陆默认区号 86；香港 852、澳门 853、台湾 886。下一步将加载 B 站官方极验验证。",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        error?.let {
                            Spacer(Modifier.height(8.dp))
                            ErrorText(it)
                        }
                        Spacer(Modifier.height(16.dp))
                        Button(
                            onClick = { fetchCaptcha() },
                            modifier = Modifier.fillMaxWidth().height(50.dp),
                            enabled = phone.isNotBlank() && cid.isNotBlank() && !busy,
                            shape = RoundedCornerShape(14.dp),
                        ) {
                            if (loading) {
                                CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                                Spacer(Modifier.width(8.dp))
                            }
                            Text(if (loading) "正在准备验证…" else "下一步 · 人机验证")
                        }
                    }

                    SmsStep.CAPTCHA -> {
                        Text(
                            "即将发送至 +$cid $phone",
                            style = MaterialTheme.typography.bodyMedium,
                            fontWeight = FontWeight.Medium,
                        )
                        Spacer(Modifier.height(8.dp))
                        error?.let {
                            ErrorText(it)
                            Spacer(Modifier.height(8.dp))
                        }
                        val cap = captcha
                        if (cap != null) {
                            Box {
                                GeetestWebView(
                                    captcha = cap,
                                    nonce = nonce,
                                    onSuccess = { validate, seccode -> submitGeetest(validate, seccode) },
                                    onError = { msg -> if (!sendingSms) error = msg },
                                )
                                if (sendingSms) {
                                    Box(
                                        modifier = Modifier
                                            .matchParentSize()
                                            .background(Color.White.copy(alpha = 0.86f)),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Column(horizontalAlignment = Alignment.CenterHorizontally) {
                                            CircularProgressIndicator(modifier = Modifier.size(28.dp), strokeWidth = 3.dp)
                                            Spacer(Modifier.height(10.dp))
                                            Text("正在发送验证码…", style = MaterialTheme.typography.bodyMedium, color = Color(0xFF333333))
                                        }
                                    }
                                }
                            }
                        } else {
                            Box(modifier = Modifier.fillMaxWidth().height(180.dp), contentAlignment = Alignment.Center) {
                                CircularProgressIndicator()
                            }
                        }
                        Spacer(Modifier.height(10.dp))
                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            OutlinedButton(
                                onClick = {
                                    step = SmsStep.PHONE
                                    error = null
                                    captcha = null
                                },
                                modifier = Modifier.weight(1f),
                                enabled = !busy,
                            ) { Text("返回修改手机号") }
                            OutlinedButton(
                                onClick = {
                                    // Reload Geetest with a fresh challenge without leaving this step.
                                    loading = true
                                    error = null
                                    vm.smsCaptcha { r ->
                                        loading = false
                                        r.onSuccess {
                                            captcha = it
                                            nonce++
                                        }.onFailure { error = it.message ?: "刷新验证失败" }
                                    }
                                },
                                modifier = Modifier.weight(1f),
                                enabled = !busy,
                            ) {
                                Icon(Icons.Default.Refresh, contentDescription = null, modifier = Modifier.size(16.dp))
                                Spacer(Modifier.width(4.dp))
                                Text("重新验证")
                            }
                        }
                    }

                    SmsStep.CODE -> {
                        Text(
                            "验证码已发送至 +$cid ${phone.take(3)}****${phone.takeLast(4)}",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Spacer(Modifier.height(10.dp))
                        OutlinedTextField(
                            value = code,
                            onValueChange = { code = it.filter { ch -> ch.isDigit() }.take(8); error = null },
                            label = { Text("短信验证码") },
                            placeholder = { Text("请输入验证码") },
                            singleLine = true,
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                            modifier = Modifier.fillMaxWidth(),
                            enabled = !busy,
                            shape = RoundedCornerShape(14.dp),
                        )
                        error?.let {
                            Spacer(Modifier.height(8.dp))
                            ErrorText(it)
                        }
                        Spacer(Modifier.height(14.dp))
                        Button(
                            onClick = {
                                if (code.isBlank()) {
                                    error = "请输入短信验证码"
                                    return@Button
                                }
                                loading = true
                                error = null
                                vm.smsVerify(phone.trim(), cid.trim(), code.trim(), captchaKey) { r ->
                                    loading = false
                                    r.onSuccess { acc ->
                                        successSummary = acc.summary.ifBlank { acc.uname }
                                        batchDone++
                                        step = SmsStep.SUCCESS
                                    }.onFailure { error = it.message ?: "登录失败，请检查验证码" }
                                }
                            },
                            modifier = Modifier.fillMaxWidth().height(50.dp),
                            enabled = code.isNotBlank() && !busy,
                            shape = RoundedCornerShape(14.dp),
                        ) {
                            if (loading) {
                                CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                                Spacer(Modifier.width(8.dp))
                            }
                            Text(if (loading) "正在登录…" else "验证并登录")
                        }
                        Spacer(Modifier.height(8.dp))
                        TextButton(
                            onClick = {
                                step = SmsStep.PHONE
                                code = ""
                                error = null
                                captcha = null
                                captchaKey = ""
                            },
                            modifier = Modifier.align(Alignment.CenterHorizontally),
                            enabled = !busy,
                        ) { Text("返回重新发送") }
                    }

                    SmsStep.SUCCESS -> {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(vertical = 24.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                        ) {
                            Icon(
                                Icons.Default.CheckCircle,
                                contentDescription = null,
                                tint = Color(0xFF1BA672),
                                modifier = Modifier.size(56.dp),
                            )
                            Spacer(Modifier.height(10.dp))
                            Text(
                                if (batchTotal > 1) "登录成功（$batchDone/$batchTotal）" else "登录成功",
                                style = MaterialTheme.typography.titleLarge,
                            )
                            if (successSummary.isNotBlank()) {
                                Spacer(Modifier.height(6.dp))
                                Text(
                                    successSummary,
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    textAlign = TextAlign.Center,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ErrorText(msg: String) {
    Text(
        msg,
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.error,
        modifier = Modifier.fillMaxWidth(),
    )
}


private data class LicenseEntry(val title: String, val asset: String)

private val licenseEntries = listOf(
    LicenseEntry("bili-dl 项目许可证（MIT）", "licenses/bili-dl-LICENSE.txt"),
    LicenseEntry("FFmpeg — GNU GPL v3", "licenses/FFmpeg-COPYING.GPLv3.txt"),
    LicenseEntry("GNU General Public License v3.0", "licenses/GPL-3.0.txt"),
    LicenseEntry("Apache License 2.0（AndroidX / Kotlin 等）", "licenses/Apache-2.0.txt"),
    LicenseEntry("OpenSSL — Apache License 2.0", "licenses/OpenSSL-LICENSE.txt"),
    LicenseEntry("zlib License", "licenses/zlib-LICENSE.txt"),
    LicenseEntry("Go 运行时 — BSD 3-Clause License", "licenses/go-LICENSE.txt"),
    LicenseEntry("go-qrcode — MIT License", "licenses/go-qrcode-LICENSE.txt"),
    LicenseEntry("cobra — Apache License 2.0", "licenses/cobra-LICENSE.txt"),
    LicenseEntry("pflag — BSD 3-Clause License", "licenses/pflag-LICENSE.txt"),
    LicenseEntry("mousetrap — Apache License 2.0", "licenses/mousetrap-LICENSE.txt"),
    LicenseEntry("golang.org/x/mobile — BSD 3-Clause License", "licenses/x-mobile-LICENSE.txt"),
    LicenseEntry("golang.org/x/sys — BSD 3-Clause License", "licenses/x-sys-LICENSE.txt"),
    LicenseEntry("go-webview2 — MIT License", "licenses/go-webview2-LICENSE.txt"),
    LicenseEntry("go-winloader — ISC License", "licenses/go-winloader-LICENSE.txt"),
    LicenseEntry("Microsoft WebView2Loader — BSD 3-Clause License", "licenses/WebView2Loader-LICENSE.txt"),
)

@Composable
fun LicensesDialog(onDismiss: () -> Unit) {
    val ctx = LocalContext.current
    val text = remember {
        runCatching {
            ctx.assets.open("licenses/THIRD_PARTY_NOTICES.md").bufferedReader().use { it.readText() }
        }.getOrDefault("未找到第三方许可声明")
    }
    var selected by remember { mutableStateOf<LicenseEntry?>(null) }
    val current = selected
    if (current != null) {
        LicenseTextDialog(current, onBack = { selected = null })
        return
    }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("开源许可与第三方声明") },
        text = {
            Column(modifier = Modifier.heightIn(max = 520.dp).verticalScroll(rememberScrollState())) {
                MarkdownContent(text)
                Spacer(Modifier.height(14.dp))
                Text(
                    "许可证全文（已内置在安装包本地，点击查看完整文本）",
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.Bold,
                )
                Spacer(Modifier.height(6.dp))
                licenseEntries.forEach { entry ->
                    OutlinedButton(
                        onClick = { selected = entry },
                        modifier = Modifier.fillMaxWidth().padding(vertical = 3.dp),
                        shape = RoundedCornerShape(10.dp),
                    ) {
                        Text(entry.title, style = MaterialTheme.typography.bodySmall, modifier = Modifier.fillMaxWidth())
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("关闭") } },
    )
}

@Composable
private fun LicenseTextDialog(entry: LicenseEntry, onBack: () -> Unit) {
    val ctx = LocalContext.current
    val fullText = remember(entry.asset) {
        runCatching {
            ctx.assets.open(entry.asset).bufferedReader().use { it.readText() }
        }.getOrDefault("无法读取本地许可证文件：${entry.asset}")
    }
    Dialog(
        onDismissRequest = onBack,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Box(modifier = Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) {
            Surface(
                shape = RoundedCornerShape(22.dp),
                color = MaterialTheme.colorScheme.surface,
                tonalElevation = 6.dp,
                modifier = Modifier.fillMaxWidth().fillMaxHeight(0.92f),
            ) {
                Column(modifier = Modifier.padding(16.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                        Text(
                            entry.title,
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.Bold,
                            modifier = Modifier.weight(1f),
                        )
                        IconButton(onClick = onBack) {
                            Icon(Icons.Filled.Close, contentDescription = "返回")
                        }
                    }
                    Text(
                        entry.asset,
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Spacer(Modifier.height(10.dp))
                    SelectionContainer(modifier = Modifier.weight(1f)) {
                        Text(
                            text = fullText,
                            style = MaterialTheme.typography.bodySmall.copy(
                                fontFamily = FontFamily.Monospace,
                                lineHeight = 18.sp,
                            ),
                            modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState()),
                        )
                    }
                    Spacer(Modifier.height(8.dp))
                    TextButton(onClick = onBack, modifier = Modifier.align(Alignment.End)) { Text("返回") }
                }
            }
        }
    }
}
