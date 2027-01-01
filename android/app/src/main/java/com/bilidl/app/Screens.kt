package com.bilidl.app

import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

// ---------- Shared small helpers ----------

@Composable
private fun Pill(text: String, modifier: Modifier = Modifier) {
    Surface(shape = RoundedCornerShape(50), color = MaterialTheme.colorScheme.primary.copy(alpha = 0.12f), modifier = modifier) {
        Text(
            text,
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.primary,
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
        )
    }
}

@Composable
private fun CompactNumberField(
    label: String,
    value: Int,
    enabled: Boolean,
    onCommit: (Int) -> Unit,
    min: Int = 0,
    max: Int = 999999,
    modifier: Modifier = Modifier,
) {
    var text by remember(value) { mutableStateOf(value.toString()) }
    var hadFocus by remember { mutableStateOf(false) }
    fun commit() {
        val n = text.trim().toIntOrNull()
        if (n == null || n < min || n > max) {
            text = value.toString()
        } else if (n != value) {
            onCommit(n)
        }
    }
    OutlinedTextField(
        value = text,
        onValueChange = { v -> text = v.filter { it.isDigit() }.take(7) },
        label = { Text(label, style = MaterialTheme.typography.labelSmall) },
        singleLine = true,
        enabled = enabled,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number, imeAction = ImeAction.Done),
        keyboardActions = KeyboardActions(onDone = { commit() }),
        modifier = modifier.onFocusChanged { st ->
            if (hadFocus && !st.isFocused) commit()
            hadFocus = st.isFocused
        },
        shape = RoundedCornerShape(12.dp),
        textStyle = MaterialTheme.typography.bodySmall,
    )
}

@Composable
private fun CompactTextField(
    label: String,
    value: String,
    enabled: Boolean,
    onCommit: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    var text by remember(value) { mutableStateOf(value) }
    var hadFocus by remember { mutableStateOf(false) }
    fun commit() {
        val v = text.trim()
        if (v != value) onCommit(v)
    }
    OutlinedTextField(
        value = text,
        onValueChange = { text = it },
        label = { Text(label, style = MaterialTheme.typography.labelSmall) },
        singleLine = true,
        enabled = enabled,
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
        keyboardActions = KeyboardActions(onDone = { commit() }),
        modifier = modifier.onFocusChanged { st ->
            if (hadFocus && !st.isFocused) commit()
            hadFocus = st.isFocused
        },
        shape = RoundedCornerShape(12.dp),
        textStyle = MaterialTheme.typography.bodySmall,
    )
}

// ---------- Download screen ----------

@Composable
fun DownloadScreen(vm: BilidlViewModel) {
    val clipboard = LocalClipboardManager.current
    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 4.dp, bottom = 26.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        vm.clipboardPreview?.let { preview ->
            item(key = "clipboard-preview") {
                Surface(
                    shape = RoundedCornerShape(18.dp),
                    color = MaterialTheme.colorScheme.secondaryContainer,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(modifier = Modifier.padding(13.dp)) {
                        Text(
                            if (vm.clipboardTargets.size > 1) "剪贴板识别到 ${vm.clipboardTargets.size} 个 B 站链接（仅填入第 1 个）" else "剪贴板识别到 B 站链接",
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSecondaryContainer,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Spacer(Modifier.height(4.dp))
                        Text(
                            preview,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSecondaryContainer,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End, verticalAlignment = Alignment.CenterVertically) {
                            TextButton(onClick = { vm.dismissClipboardPreview() }) { Text("忽略") }
                            Spacer(Modifier.width(4.dp))
                            Button(
                                onClick = { vm.fillClipboardPreview() },
                                shape = RoundedCornerShape(12.dp),
                                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                                modifier = Modifier.height(34.dp),
                            ) { Text("填入链接", fontSize = 12.sp) }
                        }
                    }
                }
            }
        }
        if (!vm.account.ffmpegOk && !vm.accountLoading) {
            item(key = "ffmpeg-warning") {
                NoticeBox("未检测到可用的 FFmpeg：请检查设置中的 FFmpeg 路径，或尝试重新安装应用。", error = true)
            }
        }
        item(key = "setup") {
            DownloadSetupCard(vm)
        }
        item(key = "tip") {
            Surface(
                shape = RoundedCornerShape(16.dp),
                color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.45f),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(modifier = Modifier.padding(13.dp)) {
                    Text("下载后在哪里查看？", style = MaterialTheme.typography.titleSmall)
                    Spacer(Modifier.height(3.dp))
                    Text(
                        "任务会自动在后台排队下载，可在底部「下载列表」查看实时进度、分片/混流状态与每个任务的日志；完成后保存到系统 Download/bilidl（可设置子目录），并可按设置发送 Webhook 与通知。",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

// ---------- Jobs screen ----------

@Composable
fun JobsScreen(vm: BilidlViewModel, onShowLog: (DownloadItem) -> Unit) {
    val appContext = LocalContext.current.applicationContext
    val activeCount = vm.downloads.count { it.isActive }
    val finishedKey = vm.downloads
        .filter { (it.isDone || (it.state == "cancelled" && it.hasOutput)) && it.hasOutput }
        .joinToString("|") { "${it.localId}:${it.output}:${it.outputs.size}" }
    LaunchedEffect(finishedKey, vm.allFilesAccess) {
        vm.refreshFileStatus()
    }
    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 4.dp, bottom = 26.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item(key = "jobs-header") {
            Row(modifier = Modifier.fillMaxWidth().padding(horizontal = 2.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("下载队列", style = MaterialTheme.typography.titleMedium)
                Spacer(Modifier.width(8.dp))
                Text(
                    if (activeCount > 0) "进行中 $activeCount · 共 ${vm.downloads.size}" else "共 ${vm.downloads.size} 个任务",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Spacer(Modifier.weight(1f))
                if (vm.downloads.any { !it.isActive }) {
                    TextButton(onClick = { vm.clearFinished() }, contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp)) {
                        Text("清理已结束", fontSize = 12.sp)
                    }
                }
                TextButton(onClick = { vm.clearLogs() }, contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp)) {
                    Text("清空日志", fontSize = 12.sp)
                }
            }
        }
        if (!vm.allFilesAccess && StorageAccess.requiresAllFilesAccess()) {
            item(key = "jobs-storage-access") {
                Row(
                    modifier = Modifier.fillMaxWidth()
                        .clip(RoundedCornerShape(14.dp))
                        .background(MaterialTheme.colorScheme.secondaryContainer)
                        .padding(start = 12.dp, end = 4.dp, top = 6.dp, bottom = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        "开启“所有文件访问权限”可核对文件是否仍在，并在删除后允许重新下载。",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSecondaryContainer,
                        modifier = Modifier.weight(1f),
                    )
                    TextButton(
                        onClick = { vm.openAllFilesAccessSettings() },
                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
                    ) { Text("去授权", fontSize = 12.sp) }
                }
            }
        }
        if (vm.downloads.isEmpty()) {
            item(key = "jobs-empty") { EmptyDownloads() }
        } else {
            items(items = vm.downloads, key = { it.localId }) { item ->
                DownloadItemCard(
                    item = item,
                    fileState = vm.outputFileStates[item.localId] ?: OutputFileState.UNKNOWN,
                    onCancel = { vm.cancelDownload(item.localId) },
                    onRetry = { vm.retryDownload(item.localId) },
                    onRemove = { vm.removeDownload(item.localId) },
                    onOpen = {
                        val err = openDownloadedFile(
                            appContext,
                            item.outputUri.ifBlank { item.output },
                            item.outputMime,
                        )
                        if (err != null) vm.notify(err)
                    },
                    onShowLog = { onShowLog(item) },
                )
            }
        }
        item(key = "jobs-footer") {
            Text(
                "下载目录：系统 ${StoragePublisher.displayRoot(StoragePublisher.sanitizeSubDir(vm.settings.getStr("naming.default_dir", "")))} · 日志保留 ${vm.settings.getInt("advanced.log_retention_days", 30)} 天",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 2.dp, vertical = 4.dp),
            )
        }
    }
}

// ---------- Subscriptions screen ----------

@Composable
fun SubscriptionsScreen(vm: BilidlViewModel) {
    var newTarget by remember { mutableStateOf("") }
    var newInterval by remember { mutableStateOf("30") }
    var addBusy by remember { mutableStateOf(false) }
    var addError by remember { mutableStateOf<String?>(null) }
    var editIntervalFor by remember { mutableStateOf<SubscriptionItem?>(null) }
    var deleteTarget by remember { mutableStateOf<SubscriptionItem?>(null) }
    val sdf = remember { SimpleDateFormat("MM-dd HH:mm", Locale.getDefault()) }

    Column(
        modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(start = 14.dp, end = 14.dp, top = 4.dp, bottom = 26.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        SectionCard(
            title = "添加订阅",
            subtitle = "定时检查 UP 主 / 收藏夹 / 合集更新，发现新视频自动加入下载队列；配合 Webhook 适合长期自动化。",
        ) {
            OutlinedTextField(
                value = newTarget,
                onValueChange = { newTarget = it; addError = null },
                modifier = Modifier.fillMaxWidth(),
                placeholder = { Text("UP 主空间、收藏夹或合集链接", style = MaterialTheme.typography.bodySmall) },
                singleLine = true,
                enabled = !addBusy,
                shape = RoundedCornerShape(14.dp),
            )
            Spacer(Modifier.height(10.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                CompactNumberField(
                    label = "检查间隔（分钟）",
                    value = newInterval.toIntOrNull() ?: 30,
                    enabled = !addBusy,
                    onCommit = { newInterval = it.toString() },
                    min = 1, max = 10080,
                    modifier = Modifier.weight(1f),
                )
                Spacer(Modifier.width(10.dp))
                Button(
                    onClick = {
                        val mins = newInterval.trim().toIntOrNull()
                        if (mins == null || mins !in 1..10080) {
                            addError = "检查间隔需为 1–10080 分钟"
                            return@Button
                        }
                        addBusy = true
                        addError = null
                        vm.addSubscription(newTarget, mins) { ok, err ->
                            addBusy = false
                            if (ok) {
                                newTarget = ""
                                newInterval = "30"
                            } else {
                                addError = err
                            }
                        }
                    },
                    enabled = newTarget.isNotBlank() && !addBusy,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.height(54.dp),
                ) {
                    if (addBusy) {
                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                    } else {
                        Text("添加订阅")
                    }
                }
            }
            addError?.let {
                Spacer(Modifier.height(6.dp))
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
            }
            Spacer(Modifier.height(6.dp))
            Text(
                "间隔范围 1–10080 分钟；添加时会记录当前已有视频为基线，之后只自动下载新出现的视频。后台由系统定时调度（需联网），应用在前台时每 30 秒复查到期订阅。",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }

        val bgCtx = LocalContext.current
        val notifOk = BackgroundSupport.notificationsEnabled(bgCtx)
        val batteryOk = BackgroundSupport.batteryOptimizationIgnored(bgCtx)
        if (!notifOk || !batteryOk) {
            SectionCard(
                title = "后台运行提示",
                subtitle = "后台订阅检查依赖系统定时任务；如果通知被关闭或应用被系统限制后台用电，可能延迟或漏掉自动下载。",
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    if (!notifOk) {
                        OutlinedButton(onClick = { BackgroundSupport.openNotificationSettings(bgCtx) }, shape = RoundedCornerShape(12.dp)) {
                            Text("开启通知权限", fontSize = 12.sp)
                        }
                    }
                    if (!batteryOk) {
                        OutlinedButton(onClick = { BackgroundSupport.requestIgnoreBatteryOptimization(bgCtx) }, shape = RoundedCornerShape(12.dp)) {
                            Text("允许后台运行", fontSize = 12.sp)
                        }
                    }
                }
            }
        }

        Row(modifier = Modifier.fillMaxWidth().padding(horizontal = 2.dp), verticalAlignment = Alignment.CenterVertically) {
            Text("我的订阅", style = MaterialTheme.typography.titleMedium)
            Spacer(Modifier.width(8.dp))
            Pill("${vm.subscriptions.size}")
            Spacer(Modifier.weight(1f))
            if (vm.subsLoading) {
                CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp)
            } else {
                TextButton(onClick = { vm.reloadSubscriptions() }, contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp)) {
                    Text("刷新", fontSize = 12.sp)
                }
            }
        }

        if (!vm.subsLoading && vm.subscriptions.isEmpty()) {
            NoticeBox("还没有订阅。添加 UP 主空间、收藏夹或合集链接即可定时检查新投稿。")
        }

        vm.subscriptions.forEach { sub ->
            Card(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(20.dp),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
                border = androidx.compose.foundation.BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.55f)),
            ) {
                Column(modifier = Modifier.fillMaxWidth().padding(13.dp)) {
                    Row(verticalAlignment = Alignment.Top) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(sub.title.ifBlank { sub.target }, style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            Spacer(Modifier.height(2.dp))
                            Text(sub.target, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Spacer(Modifier.height(5.dp))
                            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                                Pill(
                                    when (sub.kind) {
                                        "fav" -> "收藏夹"
                                        "up" -> "UP 主投稿"
                                        else -> "合集"
                                    }
                                )
                                Text(
                                    "每 ${sub.intervalMin} 分钟",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                        Switch(
                            checked = sub.enabled,
                            onCheckedChange = { vm.setSubscriptionEnabled(sub.id, it) },
                            enabled = true,
                        )
                    }
                    Spacer(Modifier.height(8.dp))
                    val now = System.currentTimeMillis() / 1000L
                    val nextText = if (!sub.enabled) {
                        "已暂停自动检查"
                    } else if (sub.lastCheckedUnix <= 0) {
                        "尚未检查，等待首次自动检查"
                    } else {
                        val due = sub.lastCheckedUnix + sub.intervalMin * 60
                        val dueStr = sdf.format(Date(due * 1000))
                        if (due <= now) "上次检查 ${sdf.format(Date(sub.lastCheckedUnix * 1000))} · 已到期，等待检查" else "下次检查约 $dueStr"
                    }
                    Text(
                        nextText,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    val statusLine = buildString {
                        append("基线 ${sub.seenCount} 个视频")
                        if (sub.lastNewCount > 0) append(" · 上次新增 ${sub.lastNewCount} 个")
                        if (sub.lastStatus.isNotBlank()) append("\n${sub.lastStatus}")
                        if (sub.lastError.isNotBlank()) append("\n错误：${sub.lastError}")
                    }
                    Spacer(Modifier.height(4.dp))
                    Text(
                        statusLine,
                        style = MaterialTheme.typography.bodySmall,
                        color = if (sub.lastError.isNotBlank()) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 4,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Spacer(Modifier.height(8.dp))
                    Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.End) {
                        TextButton(
                            onClick = { editIntervalFor = sub },
                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
                            modifier = Modifier.height(34.dp),
                        ) { Text("修改间隔", fontSize = 12.sp) }
                        TextButton(
                            onClick = { deleteTarget = sub },
                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
                            modifier = Modifier.height(34.dp),
                        ) { Text("删除", fontSize = 12.sp, color = MaterialTheme.colorScheme.error) }
                        Spacer(Modifier.weight(1f))
                        OutlinedButton(
                            onClick = { vm.checkSubscription(sub.id) },
                            enabled = vm.subsCheckingId == null,
                            shape = RoundedCornerShape(12.dp),
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                            modifier = Modifier.height(34.dp),
                        ) {
                            if (vm.subsCheckingId == sub.id) {
                                CircularProgressIndicator(modifier = Modifier.size(13.dp), strokeWidth = 2.dp)
                                Spacer(Modifier.width(5.dp))
                            }
                            Text(if (vm.subsCheckingId == sub.id) "检查中…" else "立即检查", fontSize = 12.sp)
                        }
                    }
                }
            }
        }
    }

    editIntervalFor?.let { sub ->
        var value by remember(sub.id) { mutableStateOf(sub.intervalMin.toString()) }
        AlertDialog(
            onDismissRequest = { editIntervalFor = null },
            shape = RoundedCornerShape(24.dp),
            title = { Text("修改检查间隔") },
            text = {
                Column {
                    Text(sub.title.ifBlank { sub.target }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    Spacer(Modifier.height(10.dp))
                    OutlinedTextField(
                        value = value,
                        onValueChange = { value = it.filter(Char::isDigit).take(5) },
                        label = { Text("检查间隔（分钟，1–10080）") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                        shape = RoundedCornerShape(14.dp),
                    )
                }
            },
            confirmButton = {
                Button(onClick = {
                    val mins = value.trim().toIntOrNull()
                    if (mins != null && mins in 1..10080) {
                        vm.updateSubscriptionInterval(sub.id, mins)
                        editIntervalFor = null
                    } else {
                        vm.notify("检查间隔需为 1–10080 分钟")
                    }
                }) { Text("保存") }
            },
            dismissButton = { TextButton(onClick = { editIntervalFor = null }) { Text("取消") } },
        )
    }

    deleteTarget?.let { sub ->
        AlertDialog(
            onDismissRequest = { deleteTarget = null },
            shape = RoundedCornerShape(24.dp),
            title = { Text("删除订阅？") },
            text = { Text("将删除「${sub.title.ifBlank { sub.target }}」的订阅与已记录基线；已加入下载队列的任务不受影响。") },
            confirmButton = {
                Button(
                    onClick = {
                        deleteTarget = null
                        vm.deleteSubscription(sub.id)
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                ) { Text("删除") }
            },
            dismissButton = { TextButton(onClick = { deleteTarget = null }) { Text("取消") } },
        )
    }
}

// ---------- Accounts screen ----------

@Composable
fun AccountsScreen(
    vm: BilidlViewModel,
    onQrLogin: () -> Unit,
    onSmsLogin: () -> Unit,
    onCookieLogin: () -> Unit,
    onBatchLogin: () -> Unit,
) {
    Column(
        modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(start = 14.dp, end = 14.dp, top = 4.dp, bottom = 26.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        AccountCard(
            vm = vm,
            onQrLogin = onQrLogin,
            onSmsLogin = onSmsLogin,
            onCookieLogin = onCookieLogin,
            onBatchLogin = onBatchLogin,
        )
        if (!vm.account.ffmpegOk && !vm.accountLoading) {
            NoticeBox("未检测到内置 FFmpeg，下载混流与直播封装将不可用。请在设置中检查 FFmpeg 路径。", error = true)
        }
        SectionCard(title = "账号池与登录说明", subtitle = "多账号轮换、风控自动切换与 Cookie 保活") {
            Text(
                "· 支持扫码、短信验证码、Cookie 文本 / JSON / Netscape cookies.txt 登录；也可一次批量导入多个 Cookie 或连续批量扫码/短信登录。\n" +
                    "· 登录后的账号都会进入账号池，每次请求优先使用当前账号；遇到风控或 412 / -412 会按设置自动切换到下一个可用账号。\n" +
                    "· 当前账号遇到登录失效时，会尝试使用已保存的 Refresh Token 自动续期 Cookie；可点击「刷新 Cookie」手动续期。\n" +
                    "· 退出当前账号只移除当前账号，账号池还有其它账号时会自动切换到下一个可用账号。\n" +
                    "· 账号轮换策略、412 自动切换、Cookie 自动续期与启动健康检查可在「设置 → 网络与账号」中调整。",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                lineHeight = 19.sp,
            )
        }
        SectionCard(title = "运行环境", subtitle = "核心与 FFmpeg 状态") {
            val ff = vm.account.ffmpegVersion.ifBlank { if (vm.account.ffmpegOk) "已就绪" else "未就绪" }
            Text("内置 FFmpeg：$ff", style = MaterialTheme.typography.bodySmall)
            Spacer(Modifier.height(3.dp))
            Text("当前 FFmpeg 路径：${AppPaths.effectiveFFmpeg(androidx.compose.ui.platform.LocalContext.current, vm.settings)}", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(3.dp))
            Text("版本：bilidl v${vm.account.version} · Android 原生（Go 核心 gomobile）", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(3.dp))
            Text("配置文件：${vm.settingsPath.ifBlank { "应用私有目录 config.json" }}", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

// ---------- Task-level advanced options ----------

@Composable
fun TaskAdvancedSection(vm: BilidlViewModel, isLive: Boolean, isCollection: Boolean) {
    var expanded by remember { mutableStateOf(false) }
    val t = vm.taskOptions
    val modified = vm.taskModifiedCount
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(16.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.42f)),
        elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier.fillMaxWidth().clickable { expanded = !expanded }.padding(horizontal = 13.dp, vertical = 11.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text("高级选项", style = MaterialTheme.typography.titleSmall)
                    Text(
                        if (modified > 0) "已修改 $modified 项（仅影响本次入队任务）" else "任务级覆盖：显式修改的参数优先于全局设置",
                        style = MaterialTheme.typography.bodySmall,
                        color = if (modified > 0) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (modified > 0) {
                    TextButton(
                        onClick = { vm.resetTaskOptions() },
                        contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                        modifier = Modifier.height(32.dp),
                    ) { Text("恢复默认", fontSize = 12.sp) }
                }
                Icon(
                    if (expanded) Icons.Default.KeyboardArrowUp else Icons.Default.KeyboardArrowDown,
                    contentDescription = if (expanded) "收起" else "展开",
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (expanded) {
                Column(
                    modifier = Modifier.fillMaxWidth().padding(start = 13.dp, end = 13.dp, bottom = 13.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Text(
                        "这里的修改只作用于本次加入队列的任务，不会写回全局设置；修改项会实时标记，可一键恢复为全局默认值。",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    if (isLive) {
                        PickerField(
                            label = "直播保存格式",
                            selectedText = if (t.liveFormat == "flv") "flv" else "ts · 推荐",
                            options = listOf("ts" to "ts · 推荐（断流容错好）", "flv" to "flv"),
                            onSelect = { vm.updateTaskAdvanced(liveFormat = it) },
                            helper = "录制结束或点击取消后自动用 FFmpeg 封装为 MP4。",
                        )
                        TaskSwitchRow("开播等待", "主播未开播时等待开播再开始录制（最长按轮询超时）", t.waitLive) { vm.updateTaskAdvanced(waitLive = it) }
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            CompactNumberField("分段分钟（0=不分段）", t.segmentMinutes, true, { vm.updateTaskAdvanced(segmentMinutes = it) }, 0, 1440, Modifier.weight(1f))
                            CompactNumberField("开播轮询（秒）", t.pollIntervalSec, true, { vm.updateTaskAdvanced(pollIntervalSec = it) }, 3, 300, Modifier.weight(1f))
                        }
                    } else {
                        PickerField(
                            label = "视频容器",
                            selectedText = if (t.container == "mkv") "mkv" else "mp4",
                            options = listOf("mp4" to "mp4", "mkv" to "mkv"),
                            onSelect = { vm.updateTaskAdvanced(container = it) },
                        )
                        PickerField(
                            label = "仅音频格式",
                            selectedText = when (t.audioFormat) {
                                "m4a" -> "m4a"; "flac" -> "flac"; "mp3" -> "m4a"; "aac" -> "aac"; "wav" -> "wav"
                                else -> "自动（普通 m4a / Hi-Res flac）"
                            },
                            options = listOf("" to "自动", "m4a" to "m4a", "flac" to "flac", "aac" to "aac", "wav" to "wav"),
                            onSelect = { vm.updateTaskAdvanced(audioFormat = it) },
                            enabled = t.audioOnly,
                            helper = if (!t.audioOnly) "仅在关闭「下载视频」（仅音频模式）时生效" else null,
                        )
                        PickerField(
                            label = "弹幕格式",
                            selectedText = if (t.danmakuFormat == "ass") "ass · 字幕样式" else "xml",
                            options = listOf("xml" to "xml", "ass" to "ass · 字幕样式"),
                            onSelect = { vm.updateTaskAdvanced(danmakuFormat = it) },
                        )
                        PickerField(
                            label = "同名冲突处理",
                            selectedText = when (t.conflict) {
                                "overwrite" -> "覆盖"; "skip" -> "跳过"; else -> "自动重命名（加 (1)）"
                            },
                            options = listOf("skip" to "跳过", "rename" to "自动重命名（加 (1)）", "overwrite" to "覆盖"),
                            onSelect = { vm.updateTaskAdvanced(conflict = it) },
                        )
                        CompactTextField("字幕语言（留空默认中文优先；all=全部）", t.subLang, true, { vm.updateTaskAdvanced(subLang = it) }, Modifier.fillMaxWidth())
                        TaskSwitchRow("保存元数据", "保存视频信息与所选流信息 JSON", t.saveInfo) { vm.updateTaskAdvanced(saveInfo = it) }
                        if (isCollection) {
                            TaskSwitchRow("额外内容（花絮 / 预告等）", "勾选全部 P / 全集后生效", t.includeExtras) { vm.updateTaskAdvanced(includeExtras = it) }
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            CompactNumberField("并发数（1–8）", t.jobs, true, { vm.updateTaskAdvanced(jobs = it) }, 1, 8, Modifier.weight(1f))
                            CompactNumberField("失败重试（0–10）", t.retries, true, { vm.updateTaskAdvanced(retries = it) }, 0, 10, Modifier.weight(1f))
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            CompactNumberField("单文件分片（1=关）", t.segments, true, { vm.updateTaskAdvanced(segments = it) }, 1, 16, Modifier.weight(1f))
                            CompactNumberField("限速 KB/s（0=不限）", t.speedLimitKb, true, { vm.updateTaskAdvanced(speedLimitKb = it) }, 0, 1048576, Modifier.weight(1f))
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            CompactNumberField("磁盘提醒 GB（0=关）", t.diskWarnGb, true, { vm.updateTaskAdvanced(diskWarnGb = it) }, 0, 10240, Modifier.weight(1f))
                            CompactNumberField("超时秒（5–600）", t.timeoutSec, true, { vm.updateTaskAdvanced(timeoutSec = it) }, 5, 600, Modifier.weight(1f))
                        }
                        TaskSwitchRow("自动清晰度回退", "所请求清晰度不可用时自动选最接近的较低清晰度；关闭则直接报错", t.noQualityFallback.not()) { vm.updateTaskAdvanced(noQualityFallback = it.not()) }
                        TaskSwitchRow("批量遇错停止", "批量任务遇到第一个失败后停止后续条目；默认继续并汇总失败", t.stopOnError) { vm.updateTaskAdvanced(stopOnError = it) }
                        TaskSwitchRow("保留临时文件", "任务结束后保留 .part / 分片 / 混流临时文件（排查问题用）", t.keepTemp) { vm.updateTaskAdvanced(keepTemp = it) }
                        PickerField(
                            label = "文件夹模式",
                            selectedText = if (t.folderMode == "source") "按合集 / 收藏夹 / 来源标题" else "按 UP 主共用文件夹（推荐）",
                            options = listOf("uploader" to "按 UP 主共用文件夹（推荐）", "source" to "按合集 / 收藏夹 / 来源标题"),
                            onSelect = { vm.updateTaskAdvanced(folderMode = it) },
                            helper = "同一 UP 主的视频共用同一个文件夹；分 P 用标题/BV号 + P 序号区分。",
                        )
                        CompactTextField("命名模板（留空用内置命名）", t.template, true, { vm.updateTaskAdvanced(template = it) }, Modifier.fillMaxWidth())
                        CompactTextField("任务临时目录（相对暂存目录，留空用全局设置）", t.tempDir, true, { vm.updateTaskAdvanced(tempDir = it) }, Modifier.fillMaxWidth())
                        TaskSwitchRow("已下载去重", "记录已完成视频；同一视频且文件仍存在时自动跳过", t.dedupe) { vm.updateTaskAdvanced(dedupe = it) }
                    }
                }
            }
        }
    }
}

@Composable
private fun TaskSwitchRow(title: String, subtitle: String, checked: Boolean, onChange: (Boolean) -> Unit) {
    Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.bodyMedium)
            Text(subtitle, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Spacer(Modifier.width(8.dp))
        Switch(checked = checked, onCheckedChange = onChange)
    }
}

// ---------- Settings screen ----------

@Composable
fun SettingsScreen(vm: BilidlViewModel, onExportDiagnostics: () -> Unit) {
    val clipboard = LocalClipboardManager.current
    val focusManager = LocalFocusManager.current
    val updateCtx = LocalContext.current
    val updateScope = rememberCoroutineScope()
    var verifyExpected by remember { mutableStateOf("") }
    var verifyResult by remember { mutableStateOf("") }
    val updateFilePicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) {
            verifyResult = "正在计算 SHA-256…"
            updateScope.launch {
                val r = runCatching { withContext(Dispatchers.IO) { UpdateSupport.sha256(updateCtx, uri) } }
                r.onSuccess { hex ->
                    val exp = UpdateSupport.normalizeSha(verifyExpected)
                    verifyResult = "实际 SHA-256：$hex" + when {
                        exp.isBlank() -> ""
                        exp == hex -> "\n✅ 校验通过：文件完整"
                        else -> "\n❌ 校验失败：与期望值不一致，请重新下载"
                    }
                }.onFailure { verifyResult = "计算失败：${it.message ?: "未知错误"}" }
            }
        }
    }
    var presetName by remember { mutableStateOf("") }
    var deletePresetName by remember { mutableStateOf<String?>(null) }
    var confirmResetAll by remember { mutableStateOf(false) }
    var confirmClearHistory by remember { mutableStateOf(false) }
    var expandedSections by remember { mutableStateOf(setOf("general", "download")) }
    var showLicenses by remember { mutableStateOf(false) }

    Column(
        modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(start = 14.dp, end = 14.dp, top = 4.dp, bottom = 26.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        NoticeBox("设置修改后会立即校验并自动保存；非法值会回滚并提示。下载页的高级选项可对单次任务覆盖默认值。")
        if (!vm.settingsLoaded) {
            Row(modifier = Modifier.fillMaxWidth().padding(24.dp), horizontalArrangement = Arrangement.Center) {
                CircularProgressIndicator(modifier = Modifier.size(24.dp), strokeWidth = 2.dp)
            }
            return@Column
        }

        // All-files access & dedupe history
        SectionCard(
            title = "存储访问与下载历史",
            subtitle = "所有文件访问权限用于去重校验与列表文件状态；清除历史不会删除已保存的视频。",
        ) {
            val needsAccess = StorageAccess.requiresAllFilesAccess()
            val android10 = Build.VERSION.SDK_INT == Build.VERSION_CODES.Q
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(modifier = Modifier.weight(1f)) {
                    Text("所有文件访问权限", style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold)
                    Spacer(Modifier.height(2.dp))
                    Text(
                        when {
                            android10 -> "Android 10 通过 MediaStore 记录校验主文件，无需额外授权；附加文件与已删除文件的去重校验能力有限。"
                            !needsAccess -> "Android 9 及以下使用传统存储权限，可直接校验已保存文件，无需额外授权。"
                            vm.allFilesAccess -> "已授权：去重前会核对已保存文件是否仍存在；下载列表会标记被删除的文件。"
                            else -> "未授权：去重仍按已发布记录跳过，无法发现已删除的文件；下载列表仅通过本应用 MediaStore 记录校验主文件，附加文件核对需授权。"
                        },
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Spacer(Modifier.width(8.dp))
                Pill(
                    when {
                        android10 -> "MediaStore 校验"
                        !needsAccess -> "无需授权"
                        vm.allFilesAccess -> "已授权"
                        else -> "未授权"
                    }
                )
            }
            if (needsAccess) {
                Spacer(Modifier.height(10.dp))
                Button(
                    onClick = { vm.openAllFilesAccessSettings() },
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth(),
                ) { Text(if (vm.allFilesAccess) "管理所有文件访问权限" else "去授权“所有文件访问权限”", fontSize = 13.sp) }
            }
            Spacer(Modifier.height(14.dp))
            Text("下载历史（去重记录）", style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold)
            Spacer(Modifier.height(2.dp))
            Text(
                "开启“已下载去重”后记录已完成视频。清除后再次下载同一视频会重新下载；只清除去重记录，不会删除 Download 中已保存的文件，也不会移除下载列表卡片。",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Spacer(Modifier.height(10.dp))
            OutlinedButton(
                onClick = { confirmClearHistory = true },
                shape = RoundedCornerShape(12.dp),
                colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.error),
            ) { Text("清除下载历史", fontSize = 13.sp) }
        }

        // Presets
        SectionCard(
            title = "设置预设",
            subtitle = "保存 download / naming / extras 三组偏好，便于在不同下载方案间快速切换（不包含账号与网络配置）。",
        ) {
            val presets = vm.presets()
            if (presets.isEmpty()) {
                Text("还没有预设。配置好下载与命名偏好后，可在下方保存为预设。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            } else {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    presets.forEach { p ->
                        val name = p.getStr("name")
                        Row(
                            modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.45f)).padding(start = 12.dp, end = 4.dp, top = 4.dp, bottom = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(name, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                            TextButton(onClick = { vm.applyPreset(name) }, enabled = !vm.settingsSaving, contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp)) { Text("应用", fontSize = 12.sp) }
                            TextButton(onClick = { deletePresetName = name }, enabled = !vm.settingsSaving, contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp)) {
                                Text("删除", fontSize = 12.sp, color = MaterialTheme.colorScheme.error)
                            }
                        }
                    }
                }
                Spacer(Modifier.height(8.dp))
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(
                    value = presetName,
                    onValueChange = { presetName = it.take(40) },
                    modifier = Modifier.weight(1f),
                    placeholder = { Text("预设名称", style = MaterialTheme.typography.bodySmall) },
                    singleLine = true,
                    enabled = !vm.settingsSaving,
                    shape = RoundedCornerShape(12.dp),
                    textStyle = MaterialTheme.typography.bodySmall,
                )
                Spacer(Modifier.width(8.dp))
                OutlinedButton(
                    onClick = {
                        vm.savePreset(presetName)
                        presetName = ""
                    },
                    enabled = !vm.settingsSaving && presetName.isNotBlank(),
                    shape = RoundedCornerShape(12.dp),
                    contentPadding = PaddingValues(horizontal = 12.dp),
                    modifier = Modifier.height(52.dp),
                ) { Text("保存当前为预设", fontSize = 12.sp) }
            }
        }

        // Sections
        SETTINGS_SECTIONS.forEach { section ->
            val isExpanded = section.id in expandedSections
            Card(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(20.dp),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
                border = androidx.compose.foundation.BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.55f)),
            ) {
                Column(modifier = Modifier.fillMaxWidth()) {
                    Row(
                        modifier = Modifier.fillMaxWidth().clickable {
                            expandedSections = if (isExpanded) expandedSections - section.id else expandedSections + section.id
                        }.padding(14.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Text(section.title, style = MaterialTheme.typography.titleMedium)
                                Spacer(Modifier.width(8.dp))
                                Pill("${section.fields.size} 项")
                            }
                            Spacer(Modifier.height(2.dp))
                            Text(section.desc, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Spacer(Modifier.width(8.dp))
                        Icon(
                            if (isExpanded) Icons.Default.KeyboardArrowUp else Icons.Default.KeyboardArrowDown,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    if (isExpanded) {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(start = 14.dp, end = 14.dp, bottom = 14.dp),
                            verticalArrangement = Arrangement.spacedBy(14.dp),
                        ) {
                            section.fields.forEach { field ->
                                SettingFieldRow(vm, field)
                            }
                            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                                OutlinedButton(
                                    onClick = { vm.resetSettingsSection(section.id) },
                                    enabled = !vm.settingsSaving,
                                    shape = RoundedCornerShape(12.dp),
                                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 0.dp),
                                    modifier = Modifier.height(34.dp),
                                ) { Text("恢复本组默认", fontSize = 12.sp) }
                            }
                        }
                    }
                }
            }
        }

        // Diagnostics & reset
        SectionCard(title = "诊断与重置", subtitle = "排查问题或恢复初始设置") {
            Text(
                "导出脱敏诊断信息：包含当前设置摘要（Cookie、Webhook 等敏感值已打码）、运行环境、FFmpeg 状态与最近任务列表，保存为文本文件后可分享给开发者。",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Spacer(Modifier.height(10.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                Button(
                    onClick = onExportDiagnostics,
                    enabled = !vm.settingsSaving,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.weight(1f),
                ) { Text("导出诊断信息") }
                OutlinedButton(
                    onClick = {
                        clipboard.setText(androidx.compose.ui.text.AnnotatedString(vm.settings.toString(2)))
                        vm.notify("当前设置 JSON 已复制到剪贴板")
                    },
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.weight(1f),
                ) { Text("复制配置 JSON") }
            }
            Spacer(Modifier.height(8.dp))
            OutlinedButton(
                onClick = { confirmResetAll = true },
                enabled = !vm.settingsSaving,
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier.fillMaxWidth(),
                colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.error),
            ) { Text("恢复全部默认设置（保留预设）") }
            Spacer(Modifier.height(6.dp))
            Text(
                "保存后会自动应用主题、日志保留策略与订阅调度；部分仅桌面生效的选项在 Android 上仅保存不生效，已逐项标注。",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        // About / update checker & SHA-256 verification
        SectionCard(
            title = "关于与更新",
            subtitle = "当前版本 v${BuildConfig.VERSION_NAME} · 检查 GitHub Releases 并校验下载文件完整性",
        ) {
            OutlinedButton(
                onClick = { showLicenses = true },
                shape = RoundedCornerShape(12.dp),
            ) { Text("开源许可与第三方声明", fontSize = 12.sp) }
            Spacer(Modifier.height(6.dp))
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(
                    onClick = { vm.checkUpdate() },
                    enabled = !vm.updateChecking,
                    shape = RoundedCornerShape(12.dp),
                ) {
                    if (vm.updateChecking) {
                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                        Spacer(Modifier.width(6.dp))
                    }
                    Text(if (vm.updateChecking) "正在检查…" else "检查更新", fontSize = 13.sp)
                }
                Text("发布页在 GitHub；APK 下载后可用下方 SHA-256 校验", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            vm.updateError?.let {
                Spacer(Modifier.height(6.dp))
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
            }
            vm.updateInfo?.let { info ->
                Spacer(Modifier.height(8.dp))
                Text(
                    if (info.hasUpdate) "发现新版本 v${info.latestVersion}（当前 v${info.currentVersion}）"
                    else "当前 v${info.currentVersion} 已是最新版本" + if (info.latestVersion.isNotBlank()) "（最新 v${info.latestVersion}）" else "",
                    style = MaterialTheme.typography.titleSmall,
                    color = if (info.hasUpdate) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
                )
                if (info.forceUpdate) {
                    Spacer(Modifier.height(4.dp))
                    Text("本次更新为强制更新，无法取消。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
                }
                if (info.manualUpdate) {
                    Spacer(Modifier.height(4.dp))
                    Text(
                        "本次更新为手动更新：无法自动替换，请下载后手动安装/覆盖文件。",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.tertiary,
                    )
                }
                if (info.notes.isNotBlank()) {
                    Spacer(Modifier.height(4.dp))
                    Text(
                        info.notes.replace(Regex("(?i)^[ \t]*<!--\\s*bili-dl:(?:force|manual)-update\\s*-->[ \t]*$", RegexOption.MULTILINE), "").trim().take(1500),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (info.hasUpdate) {
                    Spacer(Modifier.height(6.dp))
                    OutlinedButton(
                        onClick = { vm.openUpdateDialog() },
                        shape = RoundedCornerShape(12.dp),
                    ) { Text("查看更新", fontSize = 12.sp) }
                }
                if (info.htmlUrl.isNotBlank()) {
                    Spacer(Modifier.height(6.dp))
                    OutlinedButton(
                        onClick = {
                            if (!UpdateSupport.openUrl(updateCtx, info.htmlUrl)) vm.notify("无法打开浏览器，请手动访问 ${info.htmlUrl}")
                        },
                        shape = RoundedCornerShape(12.dp),
                    ) { Text("打开发布页 / 下载", fontSize = 12.sp) }
                }
                info.assets.forEach { a ->
                    Spacer(Modifier.height(8.dp))
                    Column(
                        modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))
                            .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.45f)).padding(10.dp),
                    ) {
                        Text(a.name, style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.Medium)
                        if (a.size > 0) {
                            Text(String.format(Locale.US, "%.1f MB", a.size / 1048576.0), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Text(
                            if (a.sha256.isNotBlank()) "SHA-256: ${a.sha256}" else "发布包未提供 SHA-256",
                            style = MaterialTheme.typography.labelSmall,
                            fontFamily = FontFamily.Monospace,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                            TextButton(
                                onClick = {
                                    if (a.url.isNotBlank() && UpdateSupport.openUrl(updateCtx, a.url)) {
                                        vm.notify("已打开镜像下载直链")
                                    } else {
                                        vm.notify("无法打开下载链接，请手动访问 ${a.url}")
                                    }
                                },
                                contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                            ) { Text("下载此文件", fontSize = 12.sp) }
                            if (a.sha256.isNotBlank()) {
                                TextButton(
                                    onClick = {
                                        verifyExpected = a.sha256
                                        verifyResult = ""
                                        updateFilePicker.launch(arrayOf("*/*"))
                                    },
                                    contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                                ) { Text("选择文件校验", fontSize = 12.sp) }
                                TextButton(
                                    onClick = {
                                        clipboard.setText(androidx.compose.ui.text.AnnotatedString(a.sha256))
                                        vm.notify("SHA-256 已复制")
                                    },
                                    contentPadding = PaddingValues(horizontal = 6.dp, vertical = 0.dp),
                                ) { Text("复制摘要", fontSize = 12.sp) }
                            }
                        }
                    }
                }
            }
            Spacer(Modifier.height(10.dp))
            Text("SHA-256 校验（本地计算）", style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.Medium)
            Spacer(Modifier.height(4.dp))
            OutlinedTextField(
                value = verifyExpected,
                onValueChange = { verifyExpected = it.trim() },
                modifier = Modifier.fillMaxWidth(),
                placeholder = { Text("期望的 SHA-256（可留空，仅计算）", style = MaterialTheme.typography.bodySmall) },
                singleLine = true,
                shape = RoundedCornerShape(12.dp),
                textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
            )
            Spacer(Modifier.height(6.dp))
            OutlinedButton(
                onClick = { verifyResult = ""; updateFilePicker.launch(arrayOf("*/*")) },
                shape = RoundedCornerShape(12.dp),
                modifier = Modifier.fillMaxWidth(),
            ) { Text("选择文件计算 SHA-256", fontSize = 13.sp) }
            if (verifyResult.isNotBlank()) {
                Spacer(Modifier.height(6.dp))
                Text(verifyResult, style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        Text(
            "配置文件：${vm.settingsPath.ifBlank { "config.json" }}",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 2.dp),
        )
    }

    deletePresetName?.let { name ->
        AlertDialog(
            onDismissRequest = { deletePresetName = null },
            shape = RoundedCornerShape(24.dp),
            title = { Text("删除预设？") },
            text = { Text("将删除预设「$name」。") },
            confirmButton = {
                Button(
                    onClick = {
                        deletePresetName = null
                        vm.deletePreset(name)
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                ) { Text("删除") }
            },
            dismissButton = { TextButton(onClick = { deletePresetName = null }) { Text("取消") } },
        )
    }

    if (confirmClearHistory) {
        AlertDialog(
            onDismissRequest = { confirmClearHistory = false },
            shape = RoundedCornerShape(24.dp),
            title = { Text("清除下载历史？") },
            text = { Text("将清空用于“已下载去重”的历史记录。Download 中已保存的视频和当前下载列表不会受影响；之后再次下载同一视频会重新下载。") },
            confirmButton = {
                Button(
                    onClick = {
                        confirmClearHistory = false
                        vm.clearDownloadHistory()
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                ) { Text("清除历史") }
            },
            dismissButton = { TextButton(onClick = { confirmClearHistory = false }) { Text("取消") } },
        )
    }
    if (confirmResetAll) {
        AlertDialog(
            onDismissRequest = { confirmResetAll = false },
            shape = RoundedCornerShape(24.dp),
            title = { Text("恢复全部默认设置？") },
            text = { Text("将把常规、下载、命名、附加、网络与账号、直播、高级等全部设置恢复为默认值；自定义预设会保留，账号 Cookie 与任务队列不受影响。") },
            confirmButton = {
                Button(
                    onClick = {
                        confirmResetAll = false
                        focusManager.clearFocus()
                        vm.resetAllSettings()
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                ) { Text("恢复默认") }
            },
            dismissButton = { TextButton(onClick = { confirmResetAll = false }) { Text("取消") } },
        )
    }
    if (showLicenses) {
        LicensesDialog(onDismiss = { showLicenses = false })
    }
}

@Composable
private fun SettingFieldRow(vm: BilidlViewModel, field: SettingField) {
    val settings = vm.settings
    val defaults = vm.settingsDefaults
    val desktopOnly = field.path in DESKTOP_ONLY_PATHS
    val currentValue = jsonGetPath(settings, field.path)
    val defaultValue = jsonGetPath(defaults, field.path)
    val modified = currentValue?.toString() != defaultValue?.toString()

    when (field.type) {
        "bool" -> {
            Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.Top) {
                Column(modifier = Modifier.weight(1f)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(field.label, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium)
                        if (desktopOnly) {
                            Spacer(Modifier.width(6.dp))
                            Surface(shape = RoundedCornerShape(50), color = MaterialTheme.colorScheme.surfaceVariant) {
                                Text("仅桌面生效", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 6.dp, vertical = 1.dp))
                            }
                        }
                        if (modified) {
                            Spacer(Modifier.width(5.dp))
                            Pill("已修改")
                        }
                    }
                    Spacer(Modifier.height(2.dp))
                    Text(field.desc, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    if (modified && !vm.settingsSaving) {
                        TextButton(
                            onClick = { vm.resetSetting(field.path) },
                            contentPadding = PaddingValues(0.dp),
                            modifier = Modifier.height(26.dp),
                        ) { Text("恢复默认", fontSize = 11.sp) }
                    }
                }
                Spacer(Modifier.width(10.dp))
                Switch(
                    checked = settings.getBool(field.path, defaults.getBool(field.path, false)),
                    onCheckedChange = { vm.updateSetting(field.path, it) },
                    enabled = !vm.settingsSaving,
                    modifier = Modifier.padding(top = 2.dp),
                )
            }
        }
        "select" -> {
            Column(modifier = Modifier.fillMaxWidth()) {
                if (modified) {
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                        TextButton(
                            onClick = { vm.resetSetting(field.path) },
                            enabled = !vm.settingsSaving,
                            contentPadding = PaddingValues(horizontal = 4.dp, vertical = 0.dp),
                            modifier = Modifier.height(24.dp),
                        ) { Text("恢复默认", fontSize = 11.sp) }
                    }
                }
                val value = settings.getStr(field.path, defaults.getStr(field.path, ""))
                val selectedLabel = field.options.firstOrNull { it.value == value }?.label ?: value.ifBlank { "未选择" }
                PickerField(
                    label = field.label,
                    selectedText = selectedLabel,
                    options = field.options.map { it.value to it.label },
                    onSelect = { vm.updateSetting(field.path, it) },
                    enabled = !vm.settingsSaving,
                    helper = field.desc,
                    badge = buildString {
                        if (desktopOnly) append("仅桌面生效")
                        if (modified) { if (isNotEmpty()) append(" · "); append("已修改") }
                    }.ifBlank { null },
                )
            }
        }
        else -> {
            SettingValueField(vm, field, currentValue, modified, desktopOnly)
        }
    }
}

@Composable
private fun SettingValueField(
    vm: BilidlViewModel,
    field: SettingField,
    currentValue: Any?,
    modified: Boolean,
    desktopOnly: Boolean,
) {
    val numeric = field.type == "number"
    val initial = if (numeric) {
        (currentValue as? Number)?.toInt()?.toString() ?: jsonGetPath(vm.settingsDefaults, field.path)?.toString().orEmpty()
    } else {
        currentValue?.toString().orEmpty()
    }
    var text by remember(vm.settingsRevision, field.path) { mutableStateOf(initial) }
    var hadFocus by remember(vm.settingsRevision, field.path) { mutableStateOf(false) }
    var focusedNow by remember(vm.settingsRevision, field.path) { mutableStateOf(false) }
    val focusManager = LocalFocusManager.current
    val latestText by androidx.compose.runtime.rememberUpdatedState(text)

    fun commit() {
        val trimmed = text.trim()
        if (numeric) {
            val n = trimmed.toIntOrNull()
            if (n == null) {
                vm.notify("「${field.label}」需要填写整数")
                text = initial
                return
            }
            if ((field.min != null && n < field.min) || (field.max != null && n > field.max)) {
                vm.notify("「${field.label}」范围为 ${field.min ?: 0}–${field.max ?: "∞"}")
                text = initial
                return
            }
            text = n.toString()
            if (n.toString() != initial) vm.updateSetting(field.path, n)
        } else {
            if (trimmed != initial) vm.updateSetting(field.path, trimmed)
        }
    }

    Column(modifier = Modifier.fillMaxWidth()) {
        Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text(field.label, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium, modifier = Modifier.weight(1f))
            if (desktopOnly) {
                Surface(shape = RoundedCornerShape(50), color = MaterialTheme.colorScheme.surfaceVariant) {
                    Text("仅桌面生效", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 6.dp, vertical = 1.dp))
                }
                Spacer(Modifier.width(5.dp))
            }
            if (modified) {
                Pill("已修改")
                Spacer(Modifier.width(4.dp))
                TextButton(
                    onClick = { vm.resetSetting(field.path) },
                    enabled = !vm.settingsSaving,
                    contentPadding = PaddingValues(horizontal = 4.dp, vertical = 0.dp),
                    modifier = Modifier.height(26.dp),
                ) { Text("恢复默认", fontSize = 11.sp) }
            }
        }
        Spacer(Modifier.height(2.dp))
        Text(field.desc, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Spacer(Modifier.height(6.dp))
        OutlinedTextField(
            value = text,
            onValueChange = { v ->
                text = if (numeric) v.filter { it.isDigit() }.take(8) else v
            },
            modifier = Modifier.fillMaxWidth().onFocusChanged { st ->
                focusedNow = st.isFocused
                if (hadFocus && !st.isFocused) commit()
                hadFocus = st.isFocused
            },
            placeholder = { if (field.placeholder.isNotBlank()) Text(field.placeholder, style = MaterialTheme.typography.bodySmall) },
            singleLine = field.type != "template",
            maxLines = if (field.type == "template") 3 else 1,
            enabled = !vm.settingsSaving,
            keyboardOptions = KeyboardOptions(
                keyboardType = if (numeric) KeyboardType.Number else KeyboardType.Text,
                imeAction = ImeAction.Done,
            ),
            keyboardActions = KeyboardActions(onDone = {
                commit()
                focusManager.clearFocus()
            }),
            shape = RoundedCornerShape(12.dp),
            textStyle = if (field.type == "template") TextStyle(fontFamily = FontFamily.Monospace, fontSize = 12.sp, lineHeight = 17.sp) else MaterialTheme.typography.bodySmall,
        )
        if (field.type == "template") {
            val preview = templatePreviewText(text, vm.settings.getStr("naming.default_dir", ""))
            Spacer(Modifier.height(5.dp))
            Text(
                preview,
                style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace, fontSize = 11.sp),
                color = MaterialTheme.colorScheme.primary,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.height(3.dp))
            Text(
                "可用变量：{title} {part} {p} {label} {bv} {up} {date} {quality} {type} {cid} {aid} {ep} {season}；用 / 分隔子目录。",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }

    // Save pending edits when navigating away from Settings while a field still has focus.
    DisposableEffect(vm.settingsRevision, field.path) {
        onDispose {
            if (focusedNow) {
                val trimmed = latestText.trim()
                if (numeric) {
                    val n = trimmed.toIntOrNull()
                    if (n != null && (field.min == null || n >= field.min) && (field.max == null || n <= field.max)) {
                        if (n.toString() != initial) vm.updateSetting(field.path, n)
                    }
                } else if (trimmed != initial) {
                    vm.updateSetting(field.path, trimmed)
                }
            }
        }
    }
}

private val DESKTOP_ONLY_PATHS = setOf(
    "general.start_maximized",
    "general.minimize_to_tray",
    "general.single_instance",
    "general.autostart",
)
