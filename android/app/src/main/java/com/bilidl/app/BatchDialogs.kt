package com.bilidl.app

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlin.coroutines.resume
import kotlin.coroutines.suspendCoroutine

// ---------- Batch login launcher ----------

@Composable
fun BatchLoginDialog(
    vm: BilidlViewModel,
    onStartQr: (count: Int, delaySec: Int) -> Unit,
    onStartSms: (count: Int, delaySec: Int) -> Unit,
    onDismiss: () -> Unit,
) {
    var mode by remember { mutableStateOf("qr") }
    var qrCount by remember { mutableStateOf("2") }
    var qrDelay by remember { mutableStateOf("3") }
    var smsCount by remember { mutableStateOf("2") }
    var smsDelay by remember { mutableStateOf("3") }
    var cookieText by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    var batchResult by remember { mutableStateOf<BatchCookieResult?>(null) }
    val clipboard = LocalClipboardManager.current

    fun parseRange(countStr: String, delayStr: String): Pair<Int, Int>? {
        val c = countStr.trim().toIntOrNull()
        val d = delayStr.trim().toIntOrNull()
        if (c == null || c !in 1..20) { error = "登录数量需为 1–20 的整数"; return null }
        if (d == null || d !in 0..120) { error = "延时需为 0–120 秒"; return null }
        return c to d
    }

    AlertDialog(
        onDismissRequest = { if (!vm.loginBusy) onDismiss() },
        shape = RoundedCornerShape(26.dp),
        containerColor = MaterialTheme.colorScheme.surface,
        title = { Text("批量登录", style = MaterialTheme.typography.titleLarge) },
        text = {
            Column(modifier = Modifier.fillMaxWidth().heightIn(max = 520.dp).verticalScroll(rememberScrollState())) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FilterChip(selected = mode == "qr", onClick = { mode = "qr"; error = null }, label = { Text("二维码登录") })
                    FilterChip(selected = mode == "sms", onClick = { mode = "sms"; error = null }, label = { Text("短信验证码") })
                    FilterChip(selected = mode == "cookie", onClick = { mode = "cookie"; error = null }, label = { Text("Cookie 批量") })
                }
                Spacer(Modifier.height(12.dp))
                when (mode) {
                    "qr" -> {
                        Text("连续生成多个登录二维码，每完成一次扫码后按设定延时生成下一个。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Spacer(Modifier.height(10.dp))
                        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            OutlinedTextField(
                                value = qrCount, onValueChange = { qrCount = it.filter(Char::isDigit).take(2); error = null },
                                label = { Text("登录数量") }, singleLine = true,
                                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                                modifier = Modifier.weight(1f), shape = RoundedCornerShape(14.dp),
                            )
                            OutlinedTextField(
                                value = qrDelay, onValueChange = { qrDelay = it.filter(Char::isDigit).take(3); error = null },
                                label = { Text("二维码生成延时（秒）") }, singleLine = true,
                                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                                modifier = Modifier.weight(1f), shape = RoundedCornerShape(14.dp),
                            )
                        }
                        Spacer(Modifier.height(8.dp))
                        Text("数量范围 1–20，延时范围 0–120 秒；扫码弹窗内会显示批量进度，可随时关闭中止。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    "sms" -> {
                        Text("每个账号完成短信验证后跳到下一个手机号输入界面；每次仍需完成 B 站官方短信验证。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Spacer(Modifier.height(10.dp))
                        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            OutlinedTextField(
                                value = smsCount, onValueChange = { smsCount = it.filter(Char::isDigit).take(2); error = null },
                                label = { Text("登录数量") }, singleLine = true,
                                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                                modifier = Modifier.weight(1f), shape = RoundedCornerShape(14.dp),
                            )
                            OutlinedTextField(
                                value = smsDelay, onValueChange = { smsDelay = it.filter(Char::isDigit).take(3); error = null },
                                label = { Text("账号间隔延时（秒）") }, singleLine = true,
                                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                                modifier = Modifier.weight(1f), shape = RoundedCornerShape(14.dp),
                            )
                        }
                        Spacer(Modifier.height(8.dp))
                        Text("数量范围 1–20，延时范围 0–120 秒。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    else -> {
                        Text("一次导入多个账号：支持用空行、---、—、=== 分隔多段 Cookie 文本；也支持 Cookie-Editor JSON 数组和每行一个账号 JSON 对象，最多 50 个账号。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Spacer(Modifier.height(10.dp))
                        OutlinedTextField(
                            value = cookieText,
                            onValueChange = { cookieText = it; error = null; batchResult = null },
                            modifier = Modifier.fillMaxWidth().heightIn(min = 140.dp, max = 230.dp),
                            placeholder = { Text("第 1 个账号 Cookie…\n\n第 2 个账号 Cookie…", style = MaterialTheme.typography.bodySmall) },
                            textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                            enabled = !vm.loginBusy,
                            shape = RoundedCornerShape(14.dp),
                        )
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            TextButton(
                                onClick = {
                                    val pasted = clipboard.getText()?.text.orEmpty()
                                    if (pasted.isBlank()) error = "剪贴板为空" else { cookieText = pasted; error = null; batchResult = null }
                                },
                                enabled = !vm.loginBusy,
                            ) { Text("从剪贴板粘贴") }
                            Spacer(Modifier.weight(1f))
                            if (vm.loginBusy) CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp)
                        }
                        batchResult?.let { res ->
                            val detail = ArrayList<String>()
                            detail.add("完成：成功 ${res.succeeded} 个，失败 ${res.failed} 个（共 ${res.total} 个）")
                            res.errors.take(6).forEach { detail.add(it) }
                            NoticeBox(detail.joinToString("\n"), error = res.failed > 0 && res.succeeded == 0)
                        }
                    }
                }
                error?.let {
                    Spacer(Modifier.height(8.dp))
                    Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                }
            }
        },
        confirmButton = {
            Button(
                onClick = {
                    error = null
                    when (mode) {
                        "qr" -> {
                            val (c, d) = parseRange(qrCount, qrDelay) ?: return@Button
                            onDismiss()
                            onStartQr(c, d)
                        }
                        "sms" -> {
                            val (c, d) = parseRange(smsCount, smsDelay) ?: return@Button
                            onDismiss()
                            onStartSms(c, d)
                        }
                        else -> {
                            if (cookieText.isBlank()) {
                                error = "请粘贴 Cookie 内容"
                            } else {
                                vm.importCookiesBatch(cookieText) { res, err ->
                                    if (err != null) error = err else {
                                        batchResult = res
                                        cookieText = ""
                                    }
                                }
                            }
                        }
                    }
                },
                enabled = when (mode) {
                    "cookie" -> !vm.loginBusy && cookieText.isNotBlank()
                    else -> !vm.loginBusy
                },
            ) {
                Text(
                    when (mode) {
                        "qr" -> "开始批量扫码"
                        "sms" -> "开始批量短信"
                        else -> "开始批量导入"
                    }
                )
            }
        },
        dismissButton = { TextButton(onClick = onDismiss, enabled = !vm.loginBusy) { Text("关闭") } },
    )
}

// ---------- Task log dialog ----------

@Composable
fun JobLogDialog(vm: BilidlViewModel, item: DownloadItem, onDismiss: () -> Unit) {
    var text by remember { mutableStateOf("") }
    var offset by remember { mutableStateOf(0L) }
    var loading by remember { mutableStateOf(true) }
    var error by remember { mutableStateOf<String?>(null) }
    val clipboard = LocalClipboardManager.current
    val scroll = rememberScrollState()

    suspend fun fetchOnce() {
        val chunk = suspendCoroutine<JobLogChunk?> { cont ->
            vm.fetchJobLog(item, offset) { cont.resume(it) }
        }
        if (chunk == null) {
            loading = false
            if (item.jobId.isBlank()) error = "该任务没有可读取的日志（旧版本任务或未启动）"
            return
        }
        error = null
        if (chunk.text.isNotEmpty()) text += chunk.text
        offset = chunk.offset
        loading = false
    }

    LaunchedEffect(item.jobId, item.state) {
        while (isActive) {
            runCatching { fetchOnce() }
            if (!item.isActive) break
            delay(800)
        }
    }
    LaunchedEffect(text) {
        if (text.isNotEmpty()) scroll.animateScrollTo(scroll.maxValue)
    }

    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp),
            shape = RoundedCornerShape(24.dp),
            color = MaterialTheme.colorScheme.surface,
            tonalElevation = 4.dp,
        ) {
            Column(modifier = Modifier.padding(16.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("任务日志", style = MaterialTheme.typography.titleMedium)
                        Text(item.title, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                    IconButton(onClick = { clipboard.setText(androidx.compose.ui.text.AnnotatedString(text)); vm.notify("日志已复制到剪贴板") }, enabled = text.isNotBlank()) {
                        Icon(Icons.Default.Refresh, contentDescription = "复制日志", modifier = Modifier.size(18.dp))
                    }
                    IconButton(onClick = onDismiss) { Icon(Icons.Default.Close, contentDescription = "关闭") }
                }
                Spacer(Modifier.height(8.dp))
                Box(
                    modifier = Modifier.fillMaxWidth().heightIn(min = 240.dp, max = 430.dp)
                        .clip(RoundedCornerShape(14.dp))
                        .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f))
                        .padding(12.dp),
                ) {
                    if (loading) {
                        CircularProgressIndicator(modifier = Modifier.size(22.dp).align(Alignment.Center), strokeWidth = 2.dp)
                    } else {
                        Column(modifier = Modifier.verticalScroll(scroll)) {
                            Text(
                                error ?: text.ifBlank { if (item.isActive) "正在等待日志输出…" else "暂无日志" },
                                style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace, fontSize = 11.sp, lineHeight = 16.sp),
                                color = if (error != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface,
                            )
                        }
                    }
                }
                Spacer(Modifier.height(10.dp))
                Row(verticalAlignment = Alignment.CenterVertically) {
                    TextButton(onClick = { clipboard.setText(androidx.compose.ui.text.AnnotatedString(text)); vm.notify("日志已复制到剪贴板") }, enabled = text.isNotBlank()) { Text("复制日志") }
                    Spacer(Modifier.weight(1f))
                    OutlinedButton(onClick = onDismiss) { Text("关闭") }
                }
            }
        }
    }
}

// ---------- Startup live residue dialog ----------

@Composable
fun LiveResidueDialog(vm: BilidlViewModel) {
    var selected by remember { mutableStateOf<Set<String>>(emptySet()) }
    LaunchedEffect(vm.liveResidues) {
        selected = selected.filter { id -> vm.liveResidues.any { it.id == id } }.toSet()
    }
    if (!vm.showResidueDialog || vm.liveResidues.isEmpty()) return
    val sdf = remember { SimpleDateFormat("MM-dd HH:mm", Locale.getDefault()) }
    AlertDialog(
        onDismissRequest = { if (!vm.residueBusy) vm.dismissResidueDialog() },
        shape = RoundedCornerShape(26.dp),
        containerColor = MaterialTheme.colorScheme.surface,
        title = { Text("发现未完成的直播录制残留", style = MaterialTheme.typography.titleLarge) },
        text = {
            Column(modifier = Modifier.fillMaxWidth().heightIn(max = 430.dp).verticalScroll(rememberScrollState())) {
                Text(
                    "上次直播录制没有正常结束，临时分段仍保留在暂存目录中。直播不会自动断点续传；可勾选后封装为 MP4 保存到系统 Download，或清理掉。",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Spacer(Modifier.height(10.dp))
                Row(verticalAlignment = Alignment.CenterVertically) {
                    TextButton(onClick = {
                        selected = if (selected.size == vm.liveResidues.size) emptySet() else vm.liveResidues.map { it.id }.toSet()
                    }, enabled = !vm.residueBusy) {
                        Text(if (selected.size == vm.liveResidues.size) "取消全选" else "全选")
                    }
                    Spacer(Modifier.weight(1f))
                    if (vm.residueBusy) {
                        CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp)
                        Spacer(Modifier.width(6.dp))
                        Text("正在处理…", style = MaterialTheme.typography.bodySmall)
                    }
                }
                vm.liveResidues.forEach { r ->
                    val checked = r.id in selected
                    Card(
                        modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp)
                            .clickable(enabled = !vm.residueBusy) {
                                selected = if (checked) selected - r.id else selected + r.id
                            },
                        shape = RoundedCornerShape(14.dp),
                        colors = CardDefaults.cardColors(
                            containerColor = if (checked) MaterialTheme.colorScheme.primary.copy(alpha = 0.10f) else MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.5f)
                        ),
                    ) {
                        Row(modifier = Modifier.fillMaxWidth().padding(10.dp), verticalAlignment = Alignment.Top) {
                            Checkbox(checked = checked, onCheckedChange = null, enabled = !vm.residueBusy, modifier = Modifier.padding(top = 0.dp))
                            Spacer(Modifier.width(4.dp))
                            Column(Modifier.weight(1f)) {
                                Text(r.name, style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                                Text(
                                    "${r.segments} 个分段 · ${formatBytes(r.size)} · ${sdf.format(Date(r.modified))}",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                                Text(
                                    "文件：${r.files.joinToString("、")}",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                if (r.outputs.isNotEmpty()) {
                                    Text(
                                        "将封装为：${r.outputs.joinToString("、")}",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        maxLines = 2,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            Button(
                onClick = { vm.convertResidues(selected) },
                enabled = !vm.residueBusy && selected.isNotEmpty(),
            ) { Text("封装为 MP4") }
        },
        dismissButton = {
            Row {
                TextButton(
                    onClick = { vm.deleteResidues(selected) },
                    enabled = !vm.residueBusy && selected.isNotEmpty(),
                ) { Text("清理选中", color = MaterialTheme.colorScheme.error) }
                TextButton(onClick = { vm.dismissResidueDialog() }, enabled = !vm.residueBusy) { Text("稍后处理") }
            }
        },
    )
}
