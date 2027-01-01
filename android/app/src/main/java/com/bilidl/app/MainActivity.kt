package com.bilidl.app

import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.List
import androidx.compose.material.icons.filled.Person
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Snackbar
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.ViewModelProvider
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import java.io.File

class MainActivity : ComponentActivity() {
    private var pendingShare by mutableStateOf<String?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        handleShareIntent(intent)
        val vm = ViewModelProvider(this)[BilidlViewModel::class.java]
        setContent {
            BilidlTheme(themeMode = vm.settings.getStr("general.theme", "system")) {
                MainScreen(
                    vm = vm,
                    pendingShare = pendingShare,
                    onConsumeShare = { pendingShare = null },
                )
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleShareIntent(intent)
    }

    private fun handleShareIntent(intent: Intent?) {
        if (intent?.action == Intent.ACTION_SEND && intent.type?.startsWith("text/") == true) {
            val text = intent.getStringExtra(Intent.EXTRA_TEXT)
            if (!text.isNullOrBlank()) pendingShare = text
        }
    }
}

private enum class AppTab(val key: String, val label: String, val icon: ImageVector) {
    DOWNLOAD("download", "下载", Icons.Default.PlayArrow),
    JOBS("jobs", "下载列表", Icons.Default.List),
    SUBS("subs", "订阅", Icons.Default.Refresh),
    ACCOUNT("account", "账号", Icons.Default.Person),
    SETTINGS("settings", "设置", Icons.Default.Settings),
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun MainScreen(vm: BilidlViewModel, pendingShare: String?, onConsumeShare: () -> Unit) {
    val context = LocalContext.current
    val appContext = context.applicationContext
    val snackbarHostState = remember { SnackbarHostState() }
    val clipboard = LocalClipboardManager.current
    var selectedTab by rememberSaveable { mutableStateOf(AppTab.DOWNLOAD.key) }

    // Keep the screen awake while a live stream is being recorded.
    val recordingLive = vm.downloads.any { it.isActive && it.isLive }
    val rootView = LocalView.current
    DisposableEffect(recordingLive) {
        rootView.keepScreenOn = recordingLive
        onDispose { rootView.keepScreenOn = false }
    }

    // Foreground detection for clipboard watcher.
    var resumed by remember { mutableStateOf(false) }
    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner) {
        val obs = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_RESUME -> resumed = true
                Lifecycle.Event.ON_PAUSE -> resumed = false
                else -> {}
            }
        }
        lifecycleOwner.lifecycle.addObserver(obs)
        if (lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)) resumed = true
        onDispose { lifecycleOwner.lifecycle.removeObserver(obs) }
    }

    // Refresh all-files permission and published-file existence whenever the
    // app returns to the foreground (for example after the system settings page).
    LaunchedEffect(resumed) {
        if (resumed) vm.refreshStorageAccess()
    }

    // Clipboard watcher: only while the app is in the foreground and the setting is enabled.
    val clipboardWatch = vm.settings.getBool("general.clipboard_watch", false)
    LaunchedEffect(resumed, clipboardWatch, vm.settingsRevision) {
        if (!resumed || !clipboardWatch) return@LaunchedEffect
        while (isActive) {
            val text = runCatching { clipboard.getText()?.text }.getOrNull()
            vm.onClipboardPoll(text)
            delay(1200)
        }
    }

    // Permissions: notifications on Android 13+, legacy storage on Android 7-9.
    val notifyPermLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {}
    val storagePermLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {}
    LaunchedEffect(Unit) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            notifyPermLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q &&
            ContextCompat.checkSelfPermission(context, Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED
        ) {
            storagePermLauncher.launch(Manifest.permission.WRITE_EXTERNAL_STORAGE)
        }
    }

    // One-time explanation for Android 11+ all-files access. The system page
    // itself is opened only after the user confirms this in-app prompt.
    var showAllFilesPrompt by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        if (StorageAccess.requiresAllFilesAccess() && !StorageAccess.hasAllFilesAccess(context)) {
            val prefs = context.getSharedPreferences("bilidl_storage_access", Context.MODE_PRIVATE)
            if (!prefs.getBoolean("prompted", false)) showAllFilesPrompt = true
        }
    }

    // Share text from other apps.
    LaunchedEffect(pendingShare) {
        val s = pendingShare ?: return@LaunchedEffect
        vm.importSharedText(s)
        onConsumeShare()
    }

    LaunchedEffect(vm.uiMessage) {
        val msg = vm.uiMessage ?: return@LaunchedEffect
        snackbarHostState.currentSnackbarData?.dismiss()
        snackbarHostState.showSnackbar(
            message = msg,
            duration = if (msg.length > 30) SnackbarDuration.Long else SnackbarDuration.Short,
        )
        vm.consumeMessage()
    }

    var showQr by remember { mutableStateOf(false) }
    var qrBatchTotal by remember { mutableStateOf(1) }
    var qrBatchDelay by remember { mutableStateOf(0) }
    var showSms by remember { mutableStateOf(false) }
    var smsBatchTotal by remember { mutableStateOf(1) }
    var smsBatchDelay by remember { mutableStateOf(0) }
    var showCookie by remember { mutableStateOf(false) }
    var showBatch by remember { mutableStateOf(false) }
    var logItem by remember { mutableStateOf<DownloadItem?>(null) }

    val currentTab = AppTab.values().firstOrNull { it.key == selectedTab } ?: AppTab.DOWNLOAD
    val activeJobs = vm.downloads.count { it.isActive }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = MaterialTheme.colorScheme.background,
                    titleContentColor = MaterialTheme.colorScheme.onBackground,
                ),
                title = {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        BrandLogo(Modifier.size(34.dp), contentDescription = "bili-dl")
                        Spacer(Modifier.width(10.dp))
                        Column {
                            Text("bili-dl", style = MaterialTheme.typography.titleLarge)
                            Text(
                                "${currentTab.label} · Bilibili 视频下载器 Android 版",
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                },
                actions = {
                    if (currentTab == AppTab.ACCOUNT) {
                        IconButton(
                            onClick = { vm.refreshStatus(silent = false) },
                            enabled = !vm.accountLoading,
                        ) {
                            if (vm.accountLoading) {
                                CircularProgressIndicator(modifier = Modifier.size(19.dp), strokeWidth = 2.dp)
                            } else {
                                Icon(Icons.Default.Refresh, contentDescription = "刷新账号状态", tint = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                },
            )
        },
        bottomBar = {
            NavigationBar(containerColor = MaterialTheme.colorScheme.surface) {
                AppTab.values().forEach { tab ->
                    NavigationBarItem(
                        selected = selectedTab == tab.key,
                        onClick = { selectedTab = tab.key },
                        icon = {
                            if (tab == AppTab.JOBS && activeJobs > 0) {
                                BadgedBox(badge = { Badge { Text("$activeJobs") } }) {
                                    Icon(tab.icon, contentDescription = tab.label)
                                }
                            } else {
                                Icon(tab.icon, contentDescription = tab.label)
                            }
                        },
                        label = { Text(tab.label) },
                    )
                }
            }
        },
        snackbarHost = {
            SnackbarHost(snackbarHostState) { data ->
                Snackbar(
                    snackbarData = data,
                    shape = RoundedCornerShape(14.dp),
                    containerColor = MaterialTheme.colorScheme.inverseSurface,
                    contentColor = MaterialTheme.colorScheme.inverseOnSurface,
                )
            }
        },
    ) { innerPadding ->
        Box(modifier = Modifier.fillMaxSize().padding(innerPadding)) {
            when (currentTab) {
                AppTab.DOWNLOAD -> DownloadScreen(vm)
                AppTab.JOBS -> JobsScreen(vm) { logItem = it }
                AppTab.SUBS -> SubscriptionsScreen(vm)
                AppTab.ACCOUNT -> AccountsScreen(
                    vm = vm,
                    onQrLogin = { qrBatchTotal = 1; qrBatchDelay = 0; showQr = true },
                    onSmsLogin = { smsBatchTotal = 1; smsBatchDelay = 0; showSms = true },
                    onCookieLogin = { showCookie = true },
                    onBatchLogin = { showBatch = true },
                )
                AppTab.SETTINGS -> SettingsScreen(vm) {
                    vm.exportDiagnostics { res ->
                        if (res != null) shareDiagnostics(appContext, res, vm)
                    }
                }
            }
        }
    }

    if (showQr) {
        QrLoginDialog(vm, onDismiss = {
            showQr = false
            qrBatchTotal = 1
            qrBatchDelay = 0
        }, batchTotal = qrBatchTotal, batchDelaySec = qrBatchDelay)
    }
    if (showSms) {
        SmsLoginDialog(vm, onDismiss = {
            showSms = false
            smsBatchTotal = 1
            smsBatchDelay = 0
        }, batchTotal = smsBatchTotal, batchDelaySec = smsBatchDelay)
    }
    if (showAllFilesPrompt) {
        val dismissPrompt = {
            context.getSharedPreferences("bilidl_storage_access", Context.MODE_PRIVATE)
                .edit().putBoolean("prompted", true).apply()
            showAllFilesPrompt = false
        }
        AlertDialog(
            onDismissRequest = dismissPrompt,
            shape = RoundedCornerShape(24.dp),
            title = { Text("开启“所有文件访问权限”？") },
            text = {
                Text("用于去重前核对 Download/bilidl 中已保存的文件是否仍存在，并在下载列表标记被删除的文件、支持重新下载。仅核对本应用保存的文件，不会上传任何内容；也可以稍后在设置页开启。")
            },
            confirmButton = {
                Button(onClick = {
                    dismissPrompt()
                    if (!StorageAccess.openAllFilesAccessSettings(context)) {
                        vm.notify("无法打开系统权限设置，请在系统设置中手动开启“所有文件访问权限”")
                    }
                }) { Text("去开启") }
            },
            dismissButton = {
                TextButton(onClick = dismissPrompt) { Text("暂不") }
            },
        )
    }
    if (showCookie) CookieLoginDialog(vm) { showCookie = false }
    if (showBatch) {
        BatchLoginDialog(
            vm = vm,
            onStartQr = { count, delaySec ->
                qrBatchTotal = count
                qrBatchDelay = delaySec
                showQr = true
            },
            onStartSms = { count, delaySec ->
                smsBatchTotal = count
                smsBatchDelay = delaySec
                showSms = true
            },
            onDismiss = { showBatch = false },
        )
    }
    logItem?.let { sel ->
        val latest = vm.downloads.firstOrNull { it.localId == sel.localId } ?: sel
        JobLogDialog(vm, latest) { logItem = null }
    }
    LiveResidueDialog(vm)
    if (vm.showAnnouncement) {
        AnnouncementDialog(vm)
    }
    if (vm.showUpdateDialog && vm.updateInfo?.hasUpdate == true) {
        UpdateDialog(vm)
    }
}

private fun shareDiagnostics(context: Context, res: DiagnosticsResult, vm: BilidlViewModel) {
    runCatching {
        val file = File(res.path)
        val uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", file)
        val send = Intent(Intent.ACTION_SEND).apply {
            type = "text/plain"
            putExtra(Intent.EXTRA_STREAM, uri)
            putExtra(Intent.EXTRA_SUBJECT, "bili-dl 脱敏诊断信息")
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        context.startActivity(Intent.createChooser(send, "分享 bili-dl 诊断信息").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    }.onFailure {
        Toast.makeText(context, "无法分享诊断文件：${it.message ?: "未知错误"}", Toast.LENGTH_LONG).show()
        vm.notify("诊断文件已保存：${res.path}")
    }
}
