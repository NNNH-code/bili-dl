package com.bilidl.app

import android.content.Context
import android.content.Intent
import android.graphics.BitmapFactory
import android.net.Uri
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.ExitToApp
import androidx.compose.material.icons.filled.Info
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.FileProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream
import java.io.File
import java.net.HttpURLConnection
import java.net.URL

// ---------- Image loading ----------

private fun isAllowedImageUrl(raw: String): Boolean {
    return runCatching {
        val u = URL(raw)
        if (u.protocol != "https" || u.userInfo != null) return false
        val host = u.host.lowercase()
        host == "hdslb.com" || host.endsWith(".hdslb.com") ||
            host == "bilibili.com" || host.endsWith(".bilibili.com") ||
            host == "bilivideo.com" || host.endsWith(".bilivideo.com")
    }.getOrDefault(false)
}

private fun loadBitmapFromUrl(url: String): ImageBitmap? {
    var current = url.trim()
    if (!isAllowedImageUrl(current)) return null
    var redirects = 0
    while (redirects <= 3) {
        var conn: HttpURLConnection? = null
        try {
            conn = (URL(current).openConnection() as HttpURLConnection).apply {
                connectTimeout = 8000
                readTimeout = 10000
                instanceFollowRedirects = false
                setRequestProperty(
                    "User-Agent",
                    "Mozilla/5.0 (Linux; Android 13; Mobile) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36"
                )
                setRequestProperty("Referer", "https://www.bilibili.com/")
                setRequestProperty("Accept", "image/avif,image/webp,image/*,*/*;q=0.8")
            }
            val code = conn.responseCode
            if (code in 300..399) {
                val loc = conn.getHeaderField("Location") ?: return null
                val next = URL(URL(current), loc).toString()
                if (!isAllowedImageUrl(next)) return null
                current = next
                redirects++
                continue
            }
            if (code !in 200..299) return null
            val out = ByteArrayOutputStream()
            val buf = ByteArray(16 * 1024)
            conn.inputStream.use { input ->
                while (true) {
                    val n = input.read(buf)
                    if (n < 0) break
                    if (out.size() + n > 8 * 1024 * 1024) return null
                    out.write(buf, 0, n)
                }
            }
            val bytes = out.toByteArray()
            val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
            if (bounds.outWidth <= 0 || bounds.outHeight <= 0 || bounds.outWidth > 8192 || bounds.outHeight > 8192) return null
            val opts = BitmapFactory.Options().apply {
                var sample = 1
                while (bounds.outWidth / sample > 2048 || bounds.outHeight / sample > 2048) sample *= 2
                inSampleSize = sample
            }
            return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, opts)?.asImageBitmap()
        } catch (t: Throwable) {
            return null
        } finally {
            conn?.disconnect()
        }
    }
    return null
}

@Composable
fun BrandLogo(modifier: Modifier = Modifier, contentDescription: String? = null) {
    Image(
        painter = painterResource(R.drawable.ic_brand_logo),
        contentDescription = contentDescription,
        modifier = modifier,
        contentScale = ContentScale.Fit,
    )
}

@Composable
fun RemoteImage(
    url: String,
    modifier: Modifier = Modifier,
    shape: RoundedCornerShape = RoundedCornerShape(12.dp),
    fallback: @Composable () -> Unit = {},
) {
    val bitmap by produceState<ImageBitmap?>(initialValue = null, key1 = url) {
        value = if (url.isBlank()) null else withContext(Dispatchers.IO) { loadBitmapFromUrl(url) }
    }
    Box(
        modifier = modifier
            .clip(shape)
            .background(MaterialTheme.colorScheme.surfaceVariant),
        contentAlignment = Alignment.Center,
    ) {
        val bmp = bitmap
        if (bmp != null) {
            Image(
                bitmap = bmp,
                contentDescription = null,
                modifier = Modifier.fillMaxSize(),
                contentScale = ContentScale.Crop,
            )
        } else {
            fallback()
        }
    }
}

// ---------- Basic containers ----------

@Composable
fun SectionCard(
    title: String,
    subtitle: String? = null,
    trailing: @Composable RowScope.() -> Unit = {},
    content: @Composable ColumnScope.() -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(24.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
        elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.55f)),
    ) {
        Column(modifier = Modifier.fillMaxWidth().padding(16.dp)) {
            Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(title, style = MaterialTheme.typography.titleMedium)
                    if (!subtitle.isNullOrBlank()) {
                        Text(
                            subtitle,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(top = 2.dp),
                        )
                    }
                }
                trailing()
            }
            Spacer(Modifier.height(12.dp))
            content()
        }
    }
}

@Composable
fun NoticeBox(text: String, error: Boolean = false) {
    val bg = if (error) MaterialTheme.colorScheme.errorContainer else MaterialTheme.colorScheme.secondaryContainer
    val fg = if (error) MaterialTheme.colorScheme.onErrorContainer else MaterialTheme.colorScheme.onSecondaryContainer
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(bg)
            .padding(horizontal = 12.dp, vertical = 9.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Icon(
            if (error) Icons.Default.Warning else Icons.Default.Info,
            contentDescription = null,
            tint = fg,
            modifier = Modifier.size(17.dp).padding(top = 1.dp),
        )
        Spacer(Modifier.width(8.dp))
        Text(text, style = MaterialTheme.typography.bodySmall, color = fg, modifier = Modifier.weight(1f))
    }
}

@Composable
private fun HeaderButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    highlight: Boolean = false,
    leading: (@Composable () -> Unit)? = null,
) {
    val bg = if (highlight) Color.White else Color.White.copy(alpha = 0.18f)
    val fg = if (highlight) MaterialTheme.colorScheme.primary else Color.White
    Row(
        modifier = modifier
            .alpha(if (enabled) 1f else 0.5f)
            .clip(RoundedCornerShape(12.dp))
            .background(bg)
            .then(if (highlight) Modifier else Modifier.border(1.dp, Color.White.copy(alpha = 0.24f), RoundedCornerShape(12.dp)))
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 8.dp, vertical = 9.dp),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (leading != null) {
            leading()
            Spacer(Modifier.width(5.dp))
        }
        Text(text, color = fg, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, maxLines = 1)
    }
}

@Composable
private fun ProfileChip(text: String) {
    Surface(
        shape = RoundedCornerShape(50),
        color = Color.White.copy(alpha = 0.2f),
    ) {
        Text(
            text,
            color = Color.White,
            fontSize = 11.sp,
            fontWeight = FontWeight.SemiBold,
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
            maxLines = 1,
        )
    }
}

@Composable
fun AccountCard(
    vm: BilidlViewModel,
    onQrLogin: () -> Unit,
    onSmsLogin: () -> Unit,
    onCookieLogin: () -> Unit,
    onBatchLogin: (() -> Unit)? = null,
) {
    val account = vm.account
    var confirmLogout by remember { mutableStateOf(false) }
    var pendingRemove by remember { mutableStateOf<AccountItem?>(null) }
    val gradient = if (account.loggedIn) {
        Brush.linearGradient(
            listOf(Color(0xFFF25C8A), Color(0xFFF7888F), Color(0xFF20A9DF))
        )
    } else {
        Brush.linearGradient(listOf(Color(0xFF3B4B6E), Color(0xFF27314A)))
    }
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(26.dp))
            .background(gradient)
            .padding(18.dp),
    ) {
        if (account.loggedIn) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                RemoteImage(
                    url = account.face,
                    modifier = Modifier
                        .size(58.dp)
                        .clip(CircleShape)
                        .border(2.dp, Color.White.copy(alpha = 0.75f), CircleShape),
                    shape = RoundedCornerShape(50),
                    fallback = {
                        Box(
                            modifier = Modifier.fillMaxSize().background(Color.White.copy(alpha = 0.25f)),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                account.uname.take(1).ifBlank { "B" },
                                color = Color.White,
                                fontWeight = FontWeight.Bold,
                                fontSize = 22.sp,
                            )
                        }
                    },
                )
                Spacer(Modifier.width(12.dp))
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        account.uname.ifBlank { "已登录" },
                        color = Color.White,
                        style = MaterialTheme.typography.titleLarge,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Spacer(Modifier.height(5.dp))
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                        ProfileChip("Lv${account.level}")
                        if (account.vip.isNotBlank()) ProfileChip(account.vip)
                        if (account.mid > 0) ProfileChip("UID ${account.mid}")
                    }
                }
            }
            Spacer(Modifier.height(14.dp))
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                HeaderButton(
                    text = "刷新 Cookie",
                    onClick = { vm.refreshCookie() },
                    enabled = !vm.loginBusy,
                    modifier = Modifier.weight(1f),
                    leading = {
                        if (vm.loginBusy) {
                            CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 1.8.dp, color = Color.White)
                        } else {
                            Icon(Icons.Default.Refresh, contentDescription = null, tint = Color.White, modifier = Modifier.size(15.dp))
                        }
                    },
                )
                HeaderButton(
                    text = "退出当前",
                    onClick = { confirmLogout = true },
                    enabled = !vm.loginBusy,
                    modifier = Modifier.weight(1f),
                    leading = { Icon(Icons.Default.ExitToApp, contentDescription = null, tint = Color.White, modifier = Modifier.size(15.dp)) },
                )
            }
            Spacer(Modifier.height(8.dp))
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                HeaderButton(text = "扫码添加", onClick = onQrLogin, enabled = !vm.loginBusy, modifier = Modifier.weight(1f))
                HeaderButton(text = "短信添加", onClick = onSmsLogin, enabled = !vm.loginBusy, modifier = Modifier.weight(1f))
                HeaderButton(text = "Cookie 添加", onClick = onCookieLogin, enabled = !vm.loginBusy, modifier = Modifier.weight(1f))
            }
            if (onBatchLogin != null) {
                Spacer(Modifier.height(8.dp))
                HeaderButton(
                    text = "批量登录（二维码 / 短信 / Cookie 多账号）",
                    onClick = onBatchLogin,
                    enabled = !vm.loginBusy,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        } else {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(
                    modifier = Modifier.size(50.dp).clip(CircleShape).background(Color.White.copy(alpha = 0.18f)),
                    contentAlignment = Alignment.Center,
                ) {
                    if (vm.accountLoading) {
                        CircularProgressIndicator(modifier = Modifier.size(22.dp), strokeWidth = 2.dp, color = Color.White)
                    } else {
                        Text("B", color = Color.White, fontWeight = FontWeight.Bold, fontSize = 22.sp)
                    }
                }
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text("未登录", color = Color.White, style = MaterialTheme.typography.titleLarge)
                    Text(
                        "登录后可下载更高清晰度、会员画质与字幕",
                        color = Color.White.copy(alpha = 0.8f),
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
            }
            Spacer(Modifier.height(14.dp))
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                HeaderButton(
                    text = "扫码登录",
                    onClick = onQrLogin,
                    modifier = Modifier.weight(1f),
                    highlight = true,
                )
                HeaderButton(
                    text = "短信登录",
                    onClick = onSmsLogin,
                    modifier = Modifier.weight(1f),
                )
                HeaderButton(
                    text = "Cookie 登录",
                    onClick = onCookieLogin,
                    modifier = Modifier.weight(1f),
                )
            }
            if (onBatchLogin != null) {
                Spacer(Modifier.height(8.dp))
                HeaderButton(
                    text = "批量登录（二维码 / 短信 / Cookie 多账号）",
                    onClick = onBatchLogin,
                    modifier = Modifier.fillMaxWidth(),
                    highlight = true,
                )
            }
        }
        if (account.accounts.isNotEmpty()) {
            Spacer(Modifier.height(14.dp))
            Text(
                "账号池 · ${account.accounts.size} 个（遇风控自动切换）",
                color = Color.White.copy(alpha = 0.88f),
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.SemiBold,
            )
            Spacer(Modifier.height(6.dp))
            Column(verticalArrangement = Arrangement.spacedBy(5.dp)) {
                account.accounts.forEach { item ->
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .background(Color.White.copy(alpha = if (item.active) 0.22f else 0.12f))
                            .padding(horizontal = 10.dp, vertical = 5.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(
                                item.label.ifBlank { item.id.ifBlank { "账号" } },
                                color = Color.White,
                                fontSize = 12.5.sp,
                                fontWeight = if (item.active) FontWeight.Bold else FontWeight.Medium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            val meta = buildList {
                                if (item.id.isNotBlank()) add("UID ${item.id}")
                                if (item.hasRefresh) add("可刷新 Cookie")
                                if (!item.loggedIn) add("未登录")
                            }.joinToString(" · ")
                            if (meta.isNotBlank()) {
                                Text(meta, color = Color.White.copy(alpha = 0.72f), fontSize = 10.sp, maxLines = 1)
                            }
                        }
                        if (item.active) {
                            ProfileChip("当前")
                        } else {
                            TextButton(
                                onClick = { vm.useAccount(item.id) },
                                enabled = !vm.loginBusy,
                                contentPadding = PaddingValues(horizontal = 7.dp, vertical = 0.dp),
                            ) { Text("切换", color = Color.White, fontSize = 11.sp) }
                        }
                        TextButton(
                            onClick = { pendingRemove = item },
                            enabled = !vm.loginBusy,
                            contentPadding = PaddingValues(horizontal = 7.dp, vertical = 0.dp),
                        ) { Text("移除", color = Color.White.copy(alpha = 0.86f), fontSize = 11.sp) }
                    }
                }
            }
        }
    }

    if (confirmLogout) {
        AlertDialog(
            onDismissRequest = { confirmLogout = false },
            shape = RoundedCornerShape(24.dp),
            title = { Text("退出当前账号？") },
            text = { Text("将移除当前账号的 Cookie 与 Refresh Token；如果账号池里还有其他账号，会自动切换到下一个。") },
            confirmButton = {
                Button(
                    onClick = {
                        confirmLogout = false
                        vm.logout()
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                ) { Text("退出登录") }
            },
            dismissButton = {
                TextButton(onClick = { confirmLogout = false }) { Text("取消") }
            },
        )
    }

    pendingRemove?.let { item ->
        AlertDialog(
            onDismissRequest = { pendingRemove = null },
            shape = RoundedCornerShape(24.dp),
            title = { Text("移除账号？") },
            text = { Text("将从本地账号池删除「${item.label.ifBlank { item.id }}」及其 Cookie / Refresh Token。") },
            confirmButton = {
                Button(
                    onClick = {
                        pendingRemove = null
                        vm.removeAccount(item.id)
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                ) { Text("移除") }
            },
            dismissButton = {
                TextButton(onClick = { pendingRemove = null }) { Text("取消") }
            },
        )
    }
}

// ---------- Form controls ----------

@Composable
fun <T> PickerField(
    label: String,
    selectedText: String,
    options: List<Pair<T, String>>,
    onSelect: (T) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    helper: String? = null,
    badge: String? = null,
) {
    var expanded by remember { mutableStateOf(false) }
    Column(modifier = modifier) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(label, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (!badge.isNullOrBlank()) {
                Spacer(Modifier.width(6.dp))
                Surface(shape = RoundedCornerShape(50), color = MaterialTheme.colorScheme.primary.copy(alpha = 0.13f)) {
                    Text(
                        badge,
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.padding(horizontal = 7.dp, vertical = 2.dp),
                    )
                }
            }
        }
        Spacer(Modifier.height(5.dp))
        Box {
            val textColor = if (enabled) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.55f)
            val bg = if (enabled) MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f)
            else MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.25f)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(14.dp))
                    .background(bg)
                    .border(
                        1.dp,
                        MaterialTheme.colorScheme.outlineVariant.copy(alpha = if (enabled) 0.85f else 0.35f),
                        RoundedCornerShape(14.dp),
                    )
                    .clickable(enabled = enabled) { expanded = true }
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    selectedText.ifBlank { "未选择" },
                    style = MaterialTheme.typography.bodyMedium,
                    color = textColor,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Icon(
                    Icons.Default.KeyboardArrowDown,
                    contentDescription = null,
                    tint = textColor,
                    modifier = Modifier.size(20.dp),
                )
            }
            DropdownMenu(
                expanded = expanded,
                onDismissRequest = { expanded = false },
                modifier = Modifier.widthIn(min = 280.dp, max = 360.dp),
            ) {
                options.forEach { (value, text) ->
                    DropdownMenuItem(
                        text = { Text(text, style = MaterialTheme.typography.bodyMedium) },
                        onClick = {
                            expanded = false
                            onSelect(value)
                        },
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 2.dp),
                    )
                }
            }
        }
        if (!helper.isNullOrBlank()) {
            Text(
                helper,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(top = 5.dp, start = 2.dp),
            )
        }
    }
}

@Composable
fun PageMultiSelect(
    pages: List<PageOption>,
    selected: Set<Int>,
    onToggle: (Int) -> Unit,
    onSelectAll: () -> Unit,
    onClear: () -> Unit,
    enabled: Boolean,
    isCollection: Boolean,
    currentIndex: Int = 0,
) {
    val selectedCount = pages.count { it.index in selected }
    Column(modifier = Modifier.fillMaxWidth()) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    if (isCollection) "选集 / 列表条目" else "分P / 条目",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    when {
                        selectedCount == 0 -> if (isCollection) "共 ${pages.size} 项 · 未选择时仅下载当前第 ${currentIndex.coerceIn(0, pages.size - 1) + 1} 项" else "共 ${pages.size} 项 · 未选择时按默认分P"
                        selectedCount == pages.size -> "已选全部 ${pages.size} 项"
                        else -> "已选 $selectedCount / ${pages.size} 项"
                    },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            TextButton(
                onClick = onSelectAll,
                enabled = enabled && selectedCount < pages.size,
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
            ) { Text("全选", fontSize = 12.sp) }
            TextButton(
                onClick = onClear,
                enabled = enabled && selectedCount > 0,
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
            ) { Text("清空", fontSize = 12.sp) }
        }
        Spacer(Modifier.height(6.dp))
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = 320.dp)
                .clip(RoundedCornerShape(14.dp))
                .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.35f))
                .border(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.8f), RoundedCornerShape(14.dp))
                .verticalScroll(rememberScrollState())
                .padding(4.dp),
            verticalArrangement = Arrangement.spacedBy(3.dp),
        ) {
            pages.forEach { page ->
                val checked = page.index in selected
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(10.dp))
                        .background(
                            if (checked) MaterialTheme.colorScheme.primary.copy(alpha = 0.12f)
                            else Color.Transparent
                        )
                        .clickable(enabled = enabled) { onToggle(page.index) }
                        .padding(horizontal = 9.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(
                        modifier = Modifier
                            .size(20.dp)
                            .clip(RoundedCornerShape(6.dp))
                            .background(
                                if (checked) MaterialTheme.colorScheme.primary
                                else MaterialTheme.colorScheme.surface
                            )
                            .border(
                                1.dp,
                                if (checked) MaterialTheme.colorScheme.primary
                                else MaterialTheme.colorScheme.outlineVariant,
                                RoundedCornerShape(6.dp),
                            ),
                        contentAlignment = Alignment.Center,
                    ) {
                        if (checked) {
                            Icon(
                                Icons.Default.Check,
                                contentDescription = null,
                                tint = MaterialTheme.colorScheme.onPrimary,
                                modifier = Modifier.size(14.dp),
                            )
                        }
                    }
                    Spacer(Modifier.width(8.dp))
                    Text(
                        "#${page.index + 1}",
                        style = MaterialTheme.typography.labelSmall,
                        color = if (checked) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Spacer(Modifier.width(7.dp))
                    Text(
                        page.title.ifBlank { "条目 ${page.index + 1}" },
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurface,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }
        Spacer(Modifier.height(5.dp))
        Text(
            "点按条目即可多选；全选/清空后可继续调整",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(start = 2.dp),
        )
    }
}

@Composable
fun ToggleChip(
    label: String,
    checked: Boolean,
    onChange: (Boolean) -> Unit,
    enabled: Boolean = true,
) {
    FilterChip(
        selected = checked,
        onClick = { onChange(!checked) },
        enabled = enabled,
        label = { Text(label, style = MaterialTheme.typography.labelMedium) },
        leadingIcon = if (checked) {
            { Icon(Icons.Default.Check, contentDescription = null, modifier = Modifier.size(15.dp)) }
        } else null,
        shape = RoundedCornerShape(12.dp),
        colors = FilterChipDefaults.filterChipColors(
            containerColor = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.45f),
            labelColor = MaterialTheme.colorScheme.onSurfaceVariant,
            selectedContainerColor = MaterialTheme.colorScheme.primary.copy(alpha = 0.16f),
            selectedLabelColor = MaterialTheme.colorScheme.primary,
            selectedLeadingIconColor = MaterialTheme.colorScheme.primary,
            disabledContainerColor = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.22f),
            disabledLabelColor = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.38f),
        ),
    )
}

@Composable
private fun SwitchRow(
    title: String,
    subtitle: String?,
    checked: Boolean,
    onChange: (Boolean) -> Unit,
    enabled: Boolean = true,
) {
    Row(
        modifier = Modifier.fillMaxWidth().alpha(if (enabled) 1f else 0.48f),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(
                title,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.Medium,
                color = MaterialTheme.colorScheme.onSurface,
            )
            if (!subtitle.isNullOrBlank()) {
                Text(
                    subtitle,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(top = 2.dp),
                )
            }
        }
        Spacer(Modifier.width(10.dp))
        Switch(checked = checked, onCheckedChange = onChange, enabled = enabled)
    }
}

// ---------- Probe / options card ----------

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun DownloadSetupCard(vm: BilidlViewModel) {
    val probe = vm.probe
    val clipboard = LocalClipboardManager.current
    SectionCard(
        title = "下载视频",
        subtitle = "粘贴 B 站视频 / UP 主空间 / 收藏夹 / 合集 / 番剧 / 课程 / 直播间链接或 BV 号，解析后选择清晰度",
    ) {
        Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text(
                "链接 / BV 号 / UP 主 / 收藏夹 / 合集 / 直播间",
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.weight(1f),
            )
            TextButton(
                onClick = {
                    val pasted = clipboard.getText()?.text.orEmpty()
                    vm.applyClipboardText(pasted, manual = true)
                },
                enabled = !vm.probing,
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
            ) { Text("粘贴并识别", fontSize = 12.sp) }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            OutlinedTextField(
                value = vm.input,
                onValueChange = { vm.updateInput(it) },
                modifier = Modifier.weight(1f),
                placeholder = { Text("链接 / BV 号 / UP 主或收藏夹链接", style = MaterialTheme.typography.bodyMedium) },
                trailingIcon = {
                    if (vm.input.isNotEmpty()) {
                        TextButton(onClick = { vm.updateInput("") }, enabled = !vm.probing) { Text("清空", fontSize = 12.sp) }
                    }
                },
                singleLine = true,
                shape = RoundedCornerShape(16.dp),
                textStyle = MaterialTheme.typography.bodyMedium,
            )
            Spacer(Modifier.width(8.dp))
            Button(
                onClick = { vm.parseVideo() },
                enabled = vm.input.isNotBlank() && !vm.probing,
                modifier = Modifier.height(56.dp),
                shape = RoundedCornerShape(16.dp),
                contentPadding = PaddingValues(horizontal = 16.dp),
            ) {
                if (vm.probing) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        strokeWidth = 2.dp,
                        color = MaterialTheme.colorScheme.onPrimary,
                    )
                } else {
                    Text("解析")
                }
            }
        }

        Spacer(Modifier.height(14.dp))

        if (vm.probing && probe == null) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(16.dp))
                    .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.4f))
                    .padding(16.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp)
                Spacer(Modifier.width(10.dp))
                Text("正在解析视频信息与可用清晰度…", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            return@SectionCard
        }

        if (probe == null) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(18.dp))
                    .background(
                        Brush.linearGradient(
                            listOf(
                                MaterialTheme.colorScheme.primary.copy(alpha = 0.08f),
                                MaterialTheme.colorScheme.secondary.copy(alpha = 0.08f),
                            )
                        )
                    )
                    .padding(16.dp),
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    BrandLogo(Modifier.size(38.dp))
                    Spacer(Modifier.width(10.dp))
                    Column {
                        Text("解析后即可下载", style = MaterialTheme.typography.titleSmall)
                        Text("清晰度列表按该视频实际可用画质显示，默认选择最高画质", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                Spacer(Modifier.height(12.dp))
                Text("支持：普通视频 / 分P批量 / 番剧 / 课程 / 字幕与弹幕 / 封面 / 仅音频 / 直播录制", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            return@SectionCard
        }

        val result = probe.result
        val page = result.pages.getOrNull(result.taskIndex)

        // Video preview
        Row(verticalAlignment = Alignment.Top) {
            RemoteImage(
                url = result.cover,
                modifier = Modifier.width(112.dp).height(68.dp),
                shape = RoundedCornerShape(13.dp),
                fallback = {
                    Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        BrandLogo(Modifier.size(44.dp))
                    }
                },
            )
            Spacer(Modifier.width(12.dp))
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    result.title.ifBlank { "未命名视频" },
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(4.dp))
                Text(
                    buildString {
                        if (result.owner.isNotBlank()) append(result.owner)
                        if (result.owner.isNotBlank() && result.durationMs > 0) append(" · ")
                        if (result.durationMs > 0) append(formatDuration(result.durationMs))
                    }.ifBlank { "Bilibili" },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(6.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                    Surface(shape = RoundedCornerShape(50), color = MaterialTheme.colorScheme.secondaryContainer) {
                        Text(
                            when (result.kind) {
                                "bangumi" -> "番剧"
                                "cheese" -> "课程"
                                "live" -> "直播"
                                "up" -> "UP主投稿"
                                "fav" -> "收藏夹"
                                else -> "视频"
                            },
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSecondaryContainer,
                            modifier = Modifier.padding(horizontal = 7.dp, vertical = 2.dp),
                        )
                    }
                    if (result.pages.size > 1) {
                        Surface(shape = RoundedCornerShape(50), color = MaterialTheme.colorScheme.surfaceVariant) {
                            Text(
                                "${result.pages.size} 个分P",
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.padding(horizontal = 7.dp, vertical = 2.dp),
                            )
                        }
                    }
                    if (vm.probing) {
                        CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 2.dp)
                    }
                }
            }
        }

        if (result.notices.isNotEmpty()) {
            Spacer(Modifier.height(10.dp))
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                result.notices.forEach { NoticeBox(it, error = !result.supported || result.isDrm) }
            }
        }

        Spacer(Modifier.height(14.dp))

        if (result.pages.size > 1) {
            val isCollection = result.kind == "up" || result.kind == "fav"
            PageMultiSelect(
                pages = result.pages,
                selected = vm.selectedPages,
                onToggle = { vm.togglePageSelection(it) },
                onSelectAll = { vm.selectAllPages() },
                onClear = { vm.clearPageSelection() },
                enabled = !vm.probing,
                isCollection = isCollection,
                currentIndex = result.taskIndex,
            )
            Spacer(Modifier.height(12.dp))
        }

        // Quality selector
        val qualities = result.qualities
        if (qualities.isNotEmpty()) {
            val selectedQuality = qualities.firstOrNull { it.qn == vm.selectedQualityQn } ?: result.recommendedQuality
            val qualityEnabled = result.isLive || vm.downloadVideo
            PickerField(
                label = if (result.isLive) "直播清晰度" else "清晰度",
                badge = if (qualityEnabled) "默认最高画质" else "已禁用",
                selectedText = selectedQuality?.fullLabel ?: "最高可用画质",
                options = qualities.map { q ->
                    q.qn to buildString {
                        append(q.fullLabel)
                        if (q.qn == result.recommendedQn) append("  ·  最高可用")
                    }
                },
                onSelect = { vm.selectQuality(it) },
                enabled = qualityEnabled && !vm.probing,
                helper = when {
                    result.isLive -> "以上为当前账号实际可用的直播清晰度，默认选择最高画质；录制时按所选清晰度拉流"
                    !vm.downloadVideo -> "仅音频模式：不下载视频，清晰度与视频编码已禁用"
                    else -> "以上均为该视频 / 当前账号实际可用的清晰度，默认选择最高画质"
                },
            )
        } else {
            Column(modifier = Modifier.alpha(if (result.isLive || vm.downloadVideo) 1f else 0.5f)) {
                Text("清晰度", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Spacer(Modifier.height(5.dp))
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(14.dp))
                        .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.4f))
                        .border(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.7f), RoundedCornerShape(14.dp))
                        .padding(horizontal = 14.dp, vertical = 12.dp),
                ) {
                    Text(
                        if (result.isLive) "主播未开播或当前账号暂无可用直播流" else "该内容未返回可选清晰度列表，将使用接口默认画质",
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (!vm.downloadVideo) {
                    Text(
                        "仅音频模式：不下载视频画面，画质已禁用",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(top = 5.dp, start = 2.dp),
                    )
                }
            }
        }

        Spacer(Modifier.height(12.dp))

        // Codec selector
        val codecEnabled = result.isLive || vm.downloadVideo
        Column(modifier = Modifier.alpha(if (codecEnabled) 1f else 0.45f)) {
            Text("视频编码偏好", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(6.dp))
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                listOf("auto" to "自动", "avc" to "AVC", "hevc" to "HEVC", "av1" to "AV1").forEach { (value, label) ->
                    ToggleChip(
                        label = label,
                        checked = vm.selectedCodec == value,
                        onChange = { if (it) vm.selectCodec(value) },
                        enabled = codecEnabled,
                    )
                }
            }
        }

        Spacer(Modifier.height(10.dp))

        if (result.isLive) {
            // Live recording settings
            Text("直播录制时长", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(6.dp))
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                listOf(0 to "不限时", 300 to "5 分钟", 1800 to "30 分钟", 3600 to "1 小时").forEach { (sec, label) ->
                    ToggleChip(
                        label = label,
                        checked = vm.liveDurationSec == sec,
                        onChange = { if (it) vm.selectLiveDuration(sec) },
                    )
                }
            }
            Spacer(Modifier.height(5.dp))
            Text(
                if (vm.liveDurationSec == 0) "不限时：会持续录制直到点击「取消」，取消后自动封装并保存已录制部分"
                else "到达设定时长后自动结束录制，并封装为 MP4 保存到系统 Download",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(start = 2.dp),
            )
        } else {
            // Audio selector (VOD only)
            Text("音轨选择", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(6.dp))
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                listOf(
                    "auto" to "自动",
                    "192k" to "192K",
                    "dolby" to "杜比全景声",
                    "hires" to "Hi-Res 无损",
                    "none" to "无音频",
                ).forEach { (value, label) ->
                    val enabled = !(value == "none" && !vm.downloadVideo)
                    Row(modifier = Modifier.alpha(if (enabled) 1f else 0.4f)) {
                        ToggleChip(
                            label = label,
                            checked = vm.selectedAudio == value,
                            onChange = { if (it) vm.selectAudio(value) },
                            enabled = enabled,
                        )
                    }
                }
            }
        }

        Spacer(Modifier.height(14.dp))

        // Download video switch
        SwitchRow(
            title = "下载视频",
            subtitle = if (result.isLive) "直播必须录制音视频流，不能关闭视频或切换为仅音频"
            else "默认开启。关闭后仅下载音频（不下载视频画面），并自动禁用画质、编码、内嵌字幕与弹幕",
            checked = if (result.isLive) true else vm.downloadVideo,
            onChange = { vm.applyDownloadVideo(it) },
            enabled = !result.isLive,
        )

        Spacer(Modifier.height(8.dp))

        Spacer(Modifier.height(14.dp))

        // Extras
        Text("附加内容", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Spacer(Modifier.height(6.dp))
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(modifier = Modifier.alpha(if (result.isLive) 0.4f else 1f)) {
                ToggleChip(
                    label = "保存字幕",
                    checked = !result.isLive && vm.subtitle,
                    onChange = { vm.applySubtitle(it) },
                    enabled = !result.isLive,
                )
            }
            val embedEnabled = !result.isLive && vm.downloadVideo
            Row(modifier = Modifier.alpha(if (embedEnabled) 1f else 0.4f)) {
                ToggleChip(
                    label = "内嵌字幕",
                    checked = embedEnabled && vm.embedSubtitle,
                    onChange = { vm.applyEmbedSubtitle(it) },
                    enabled = embedEnabled,
                )
            }
            ToggleChip(label = "保存封面", checked = vm.cover, onChange = { vm.applyCover(it) })
            val danmakuEnabled = !result.isLive && vm.downloadVideo
            Row(modifier = Modifier.alpha(if (danmakuEnabled) 1f else 0.4f)) {
                ToggleChip(
                    label = "下载弹幕",
                    checked = danmakuEnabled && vm.danmaku,
                    onChange = { vm.applyDanmaku(it) },
                    enabled = danmakuEnabled,
                )
            }
        }
        if (result.isLive) {
            Text(
                "直播录制不支持字幕与弹幕，相关选项已禁用；可保存直播封面",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(top = 6.dp, start = 2.dp),
            )
        } else if (!vm.downloadVideo) {
            Text(
                "仅音频模式：已自动禁用「内嵌字幕」和「下载弹幕」，避免无效选项",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(top = 6.dp, start = 2.dp),
            )
        }

        Spacer(Modifier.height(12.dp))

        TaskAdvancedSection(vm, result.isLive, result.kind == "up" || result.kind == "fav")

        Spacer(Modifier.height(14.dp))

        val canStart = vm.canStartDownload()
        val selectedCount = vm.selectedPages.count { it in result.pages.indices }
        Button(
            onClick = { vm.startDownload() },
            enabled = canStart && !vm.probing,
            modifier = Modifier.fillMaxWidth().height(52.dp),
            shape = RoundedCornerShape(16.dp),
        ) {
            Icon(Icons.Default.PlayArrow, contentDescription = null, modifier = Modifier.size(20.dp))
            Spacer(Modifier.width(6.dp))
            Text(
                when {
                    !result.supported -> "当前内容暂不支持下载"
                    result.isLive -> if (vm.liveDurationSec > 0) {
                        val mins = vm.liveDurationSec / 60
                        "开始录制直播（限时 ${if (mins >= 60 && mins % 60 == 0) "${mins / 60} 小时" else "$mins 分钟"}）"
                    } else "开始录制直播"
                    !vm.downloadVideo -> "开始下载（仅音频）"
                    selectedCount > 0 -> "开始下载（已选 $selectedCount 项）"
                    result.pages.size > 1 -> "开始下载（当前第 ${result.taskIndex + 1} 项）"
                    else -> "开始下载"
                }
            )
        }
        if (!canStart && result.supported) {
            Text(
                "正在读取视频信息，请稍候…",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
                modifier = Modifier.fillMaxWidth().padding(top = 6.dp),
            )
        }
        if (result.isDrm) {
            Text(
                "受 DRM 保护的内容无法下载",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
                textAlign = TextAlign.Center,
                modifier = Modifier.fillMaxWidth().padding(top = 6.dp),
            )
        }
    }
}

// ---------- Downloads list ----------

@Composable
fun DownloadItemCard(
    item: DownloadItem,
    fileState: OutputFileState = OutputFileState.UNKNOWN,
    onCancel: () -> Unit,
    onRetry: () -> Unit,
    onRemove: () -> Unit,
    onOpen: () -> Unit,
    onShowLog: (() -> Unit)? = null,
) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(20.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
        elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.55f)),
    ) {
        Column(modifier = Modifier.fillMaxWidth().padding(13.dp)) {
            Row(verticalAlignment = Alignment.Top) {
                RemoteImage(
                    url = item.cover,
                    modifier = Modifier.width(74.dp).height(48.dp),
                    shape = RoundedCornerShape(10.dp),
                    fallback = {
                        Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                            BrandLogo(Modifier.size(28.dp))
                        }
                    },
                )
                Spacer(Modifier.width(10.dp))
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        item.title.ifBlank { item.input },
                        style = MaterialTheme.typography.bodyMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Spacer(Modifier.height(4.dp))
                    when (item.state) {
                        "done" -> Row(verticalAlignment = Alignment.CenterVertically) {
                            val skipped = item.dedupeSkipped
                            val missing = !skipped && fileState == OutputFileState.MISSING
                            val partial = !skipped && fileState == OutputFileState.PARTIAL
                            val tone = when {
                                missing -> MaterialTheme.colorScheme.error
                                partial -> MaterialTheme.colorScheme.tertiary
                                else -> Color(0xFF1BA672)
                            }
                            Icon(
                                if (missing || partial) Icons.Default.Warning else Icons.Default.CheckCircle,
                                contentDescription = null,
                                tint = tone,
                                modifier = Modifier.size(15.dp),
                            )
                            Spacer(Modifier.width(4.dp))
                            Text(
                                when {
                                    skipped -> "已下载过 · 已跳过"
                                    missing -> "原文件已删除"
                                    partial -> "已完成 · 部分文件已删除"
                                    else -> "已完成"
                                },
                                style = MaterialTheme.typography.bodySmall,
                                color = tone,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                        "failed" -> Text("下载失败", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error, fontWeight = FontWeight.SemiBold)
                        "cancelled" -> Text("已取消", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        "queued" -> Text("排队中", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        "starting" -> Text(item.label.ifBlank { "正在启动任务…" }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        else -> {
                            val stageText = when (item.stage) {
                                "resolving" -> "解析中"
                                "preparing" -> "准备下载"
                                "download" -> if (item.label.isNotBlank()) item.label else "下载中"
                                "recording" -> item.label.ifBlank { "录制直播中" }
                                "merge" -> "混流 / 封装中"
                                "extras" -> "获取附加内容"
                                "publishing" -> "正在保存到系统 Download"
                                "done" -> "完成"
                                else -> item.label.ifBlank { "下载中" }
                            }
                            val suffix = buildString {
                                if (item.total > 1 && item.item > 0) append(" · ${item.item}/${item.total}")
                                if (item.stage == "recording" && item.percent <= 0) {
                                    if (item.elapsedMs > 0) append(" · 已录制 ${formatDuration(item.elapsedMs)}")
                                } else {
                                    append(" · ${item.percent}%")
                                }
                            }
                            Text(
                                "$stageText$suffix",
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.primary,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }

            if (item.state == "running") {
                Spacer(Modifier.height(10.dp))
                if (item.percent > 0) {
                    LinearProgressIndicator(
                        progress = { item.percent / 100f },
                        modifier = Modifier.fillMaxWidth().height(7.dp).clip(RoundedCornerShape(50)),
                        color = MaterialTheme.colorScheme.primary,
                        trackColor = MaterialTheme.colorScheme.surfaceVariant,
                    )
                } else {
                    LinearProgressIndicator(
                        modifier = Modifier.fillMaxWidth().height(7.dp).clip(RoundedCornerShape(50)),
                        color = MaterialTheme.colorScheme.primary,
                        trackColor = MaterialTheme.colorScheme.surfaceVariant,
                    )
                }
                Spacer(Modifier.height(7.dp))
                Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        when {
                            item.stage == "recording" && item.bytes > 0 -> "已录制 ${formatBytes(item.bytes)}"
                            item.totalBytes > 0 -> "${formatBytes(item.bytes)} / ${formatBytes(item.totalBytes)}"
                            item.bytes > 0 -> formatBytes(item.bytes)
                            item.stage == "publishing" -> "正在写入系统 Download 文件夹…"
                            else -> "正在连接…"
                        },
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Spacer(Modifier.weight(1f))
                    if (item.speedBps > 0) {
                        Text(
                            formatSpeed(item.speedBps),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.primary,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
            }

            if (item.state == "done") {
                Spacer(Modifier.height(8.dp))
                if (item.dedupeSkipped) {
                    Text(
                        "命中“已下载去重”记录，本次未重复下载或保存。",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                } else {
                Text(
                    buildString {
                        append(item.output.ifBlank { "已保存到 ${StoragePublisher.DISPLAY_ROOT}" })
                        if (item.outputCount > 1) append("  ·  共 ${item.outputCount} 个文件")
                    },
                    style = MaterialTheme.typography.bodySmall,
                    color = if (fileState == OutputFileState.MISSING) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                if (fileState == OutputFileState.MISSING || fileState == OutputFileState.PARTIAL) {
                    Spacer(Modifier.height(2.dp))
                    Text(
                        if (fileState == OutputFileState.MISSING) "文件已从系统 Download 中删除，可重新下载保存。"
                        else "部分附加文件已被删除，可重新下载恢复；视频本体仍可打开。",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                }
            }
            if (item.state == "failed" && item.error.isNotBlank()) {
                Spacer(Modifier.height(8.dp))
                Text(
                    item.error,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                    maxLines = 4,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (item.state == "cancelled") {
                Spacer(Modifier.height(6.dp))
                Text(
                    if (item.hasOutput) "已结束录制，录制片段已保存到 ${item.output}"
                    else "已取消，临时文件已清理",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            Spacer(Modifier.height(10.dp))
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End, verticalAlignment = Alignment.CenterVertically) {
                if (onShowLog != null && (item.jobId.isNotBlank() || item.logPath.isNotBlank())) {
                    TextButton(
                        onClick = onShowLog,
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 0.dp),
                        modifier = Modifier.height(34.dp),
                    ) { Text("日志", fontSize = 12.sp) }
                    Spacer(Modifier.weight(1f))
                }
                if (item.isActive) {
                    OutlinedButton(
                        onClick = onCancel,
                        enabled = !item.cancelling,
                        shape = RoundedCornerShape(12.dp),
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                        modifier = Modifier.height(34.dp),
                    ) {
                        if (item.cancelling) {
                            CircularProgressIndicator(modifier = Modifier.size(13.dp), strokeWidth = 2.dp)
                            Spacer(Modifier.width(5.dp))
                        }
                        Text(if (item.cancelling) "取消中…" else "取消", fontSize = 12.sp)
                    }
                } else if (item.state == "done" || (item.state == "cancelled" && item.hasOutput)) {
                    TextButton(
                        onClick = onRemove,
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 0.dp),
                        modifier = Modifier.height(34.dp),
                    ) { Text("移除", fontSize = 12.sp) }
                    Spacer(Modifier.width(4.dp))
                    if (item.state == "done" && (item.dedupeSkipped || fileState == OutputFileState.MISSING || fileState == OutputFileState.PARTIAL)) {
                        FilledTonalButton(
                            onClick = onRetry,
                            shape = RoundedCornerShape(12.dp),
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                            modifier = Modifier.height(34.dp),
                        ) { Text("重新下载", fontSize = 12.sp) }
                    } else {
                        FilledTonalButton(
                            onClick = onOpen,
                            shape = RoundedCornerShape(12.dp),
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                            modifier = Modifier.height(34.dp),
                        ) { Text("打开文件", fontSize = 12.sp) }
                    }
                } else {
                    TextButton(
                        onClick = onRemove,
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 0.dp),
                        modifier = Modifier.height(34.dp),
                    ) { Text("移除", fontSize = 12.sp) }
                    Spacer(Modifier.width(4.dp))
                    OutlinedButton(
                        onClick = onRetry,
                        shape = RoundedCornerShape(12.dp),
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                        modifier = Modifier.height(34.dp),
                    ) { Text("重试", fontSize = 12.sp) }
                }
            }
        }
    }
}

@Composable
fun EmptyDownloads() {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(20.dp))
            .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.35f))
            .padding(vertical = 26.dp, horizontal = 16.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        BrandLogo(Modifier.size(48.dp))
        Spacer(Modifier.height(10.dp))
        Text("还没有下载任务", style = MaterialTheme.typography.titleSmall)
        Spacer(Modifier.height(4.dp))
        Text(
            "解析视频后点击「开始下载」，这里会显示实时进度、速度与下载队列",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
        )
    }
}

// ---------- Open / share output ----------

fun openDownloadedFile(context: Context, target: String, mimeHint: String = ""): String? {
    if (target.isBlank()) return "未找到输出文件"
    return try {
        val uri: Uri = when {
            target.startsWith("content://") -> Uri.parse(target)
            target.startsWith("file://") -> Uri.parse(target)
            else -> {
                val file = File(target)
                if (!file.exists()) return "文件不存在或已被移动"
                FileProvider.getUriForFile(context, context.packageName + ".fileprovider", file)
            }
        }
        val mime = mimeHint.ifBlank {
            StoragePublisher.mimeOf(uri.lastPathSegment ?: target)
        }
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, mime)
            clipData = android.content.ClipData.newUri(context.contentResolver, "bilidl-output", uri)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(Intent.createChooser(intent, "打开文件").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        null
    } catch (t: Throwable) {
        "无法打开文件：${t.message ?: "设备上没有可用的播放器"}"
    }
}
