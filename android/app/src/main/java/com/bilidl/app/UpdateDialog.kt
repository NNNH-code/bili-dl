package com.bilidl.app

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties

private val updateMarkerLine = Regex(
    "(?i)^[ \\t]*<!--\\s*bili-dl:(?:force|manual)-update\\s*-->[ \\t]*$",
    RegexOption.MULTILINE,
)

@Composable
fun UpdateDialog(vm: BilidlViewModel) {
    val info = vm.updateInfo ?: return
    val force = info.forceUpdate
    val canAuto = UpdateSupport.canAutoUpdate(info)
    val manual = info.manualUpdate || !canAuto
    val notes = remember(info.notes) { info.notes.replace(updateMarkerLine, "").trim() }
    val stagedReady = !vm.updateStagedPath.isNullOrBlank()
    val statusIsError = vm.updateStatus.startsWith("自动更新失败") || vm.updateStatus.startsWith("无法")

    Dialog(
        onDismissRequest = { if (!force) vm.closeUpdateDialog() },
        properties = DialogProperties(
            usePlatformDefaultWidth = false,
            dismissOnBackPress = !force,
            dismissOnClickOutside = !force,
        ),
    ) {
        Surface(
            shape = RoundedCornerShape(24.dp),
            color = MaterialTheme.colorScheme.surface,
            tonalElevation = 3.dp,
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp),
        ) {
            Column(modifier = Modifier.padding(18.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Surface(
                        shape = RoundedCornerShape(999.dp),
                        color = when {
                            force -> MaterialTheme.colorScheme.errorContainer
                            manual -> MaterialTheme.colorScheme.tertiaryContainer
                            else -> MaterialTheme.colorScheme.primaryContainer
                        },
                    ) {
                        Text(
                            text = when {
                                force -> "强制更新"
                                manual -> "手动更新"
                                else -> "更新"
                            },
                            modifier = Modifier.padding(horizontal = 9.dp, vertical = 3.dp),
                            style = MaterialTheme.typography.labelSmall,
                            color = when {
                                force -> MaterialTheme.colorScheme.onErrorContainer
                                manual -> MaterialTheme.colorScheme.onTertiaryContainer
                                else -> MaterialTheme.colorScheme.onPrimaryContainer
                            },
                        )
                    }
                    Spacer(Modifier.width(8.dp))
                    Text(
                        text = "发现新版本 v${info.latestVersion}",
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.Bold,
                        modifier = Modifier.weight(1f),
                    )
                    if (!force) {
                        IconButton(onClick = { vm.closeUpdateDialog() }) {
                            Icon(Icons.Default.Close, contentDescription = "关闭")
                        }
                    }
                }
                Spacer(Modifier.height(6.dp))
                Text(
                    text = "当前版本 v${info.currentVersion} → 最新版本 v${info.latestVersion}",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (force) {
                    Spacer(Modifier.height(8.dp))
                    Surface(
                        shape = RoundedCornerShape(10.dp),
                        color = MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.7f),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            text = "当前版本已停止支持，必须更新后才能继续使用，无法取消。",
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onErrorContainer,
                        )
                    }
                }
                if (manual) {
                    Spacer(Modifier.height(8.dp))
                    Surface(
                        shape = RoundedCornerShape(10.dp),
                        color = MaterialTheme.colorScheme.tertiaryContainer.copy(alpha = 0.7f),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            text = if (info.manualUpdate) {
                                "该版本标记为手动更新：将打开镜像下载直链，请手动下载并安装/替换文件。"
                            } else {
                                "当前更新包无法自动下载校验或安装，将打开镜像下载直链，请手动下载并安装/替换文件。"
                            },
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onTertiaryContainer,
                        )
                    }
                }
                if (vm.updateDownloading) {
                    Spacer(Modifier.height(10.dp))
                    if (vm.updateDownloadProgress >= 0f) {
                        LinearProgressIndicator(
                            progress = { vm.updateDownloadProgress.coerceIn(0f, 1f) },
                            modifier = Modifier.fillMaxWidth().height(6.dp),
                        )
                    } else {
                        LinearProgressIndicator(modifier = Modifier.fillMaxWidth().height(6.dp))
                    }
                }
                if (vm.updateStatus.isNotBlank()) {
                    Spacer(Modifier.height(6.dp))
                    Text(
                        text = vm.updateStatus,
                        style = MaterialTheme.typography.bodySmall,
                        color = if (statusIsError) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Spacer(Modifier.height(10.dp))
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(max = 360.dp)
                        .verticalScroll(rememberScrollState()),
                ) {
                    if (notes.isNotBlank()) {
                        MarkdownContent(markdown = notes)
                    } else {
                        Text(
                            text = "本次更新没有附加说明。",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
                Spacer(Modifier.height(12.dp))
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.End,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (!force) {
                        TextButton(onClick = { vm.closeUpdateDialog() }) {
                            Text("取消")
                        }
                        Spacer(Modifier.width(6.dp))
                    }
                    Button(
                        onClick = { vm.startOrInstallUpdate() },
                        enabled = !vm.updateDownloading,
                        shape = RoundedCornerShape(12.dp),
                    ) {
                        val label = when {
                            vm.updateDownloading && vm.updateDownloadProgress >= 0f ->
                                "下载中 ${(vm.updateDownloadProgress * 100).toInt()}%"
                            vm.updateDownloading -> "下载中…"
                            stagedReady -> "安装更新"
                            canAuto -> "立即更新"
                            else -> "手动下载"
                        }
                        Text(label, fontSize = 13.sp)
                    }
                }
            }
        }
    }
}
