package com.plinthlab.ferry.ui.screens

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.os.PowerManager
import android.provider.Settings
import android.security.KeyChain
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.BatteryChargingFull
import androidx.compose.material.icons.rounded.ContentPasteGo
import androidx.compose.material.icons.rounded.Terminal
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.CloudSync
import androidx.compose.material.icons.rounded.Info
import androidx.compose.material.icons.rounded.InstallMobile
import androidx.compose.material.icons.rounded.LaptopMac
import androidx.compose.material.icons.rounded.NotificationsActive
import androidx.compose.material.icons.rounded.PowerSettingsNew
import androidx.compose.material.icons.rounded.QrCodeScanner
import androidx.compose.material.icons.rounded.Security
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material.icons.rounded.VpnLock
import androidx.compose.material.icons.rounded.WifiTethering
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.plinthlab.ferry.clipboard.ClipboardSyncMode
import com.plinthlab.ferry.clipboard.ShizukuClipboardManager
import com.plinthlab.ferry.clipboard.ShizukuState
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.FerryUiState
import com.plinthlab.ferry.ui.components.InsetDivider
import com.plinthlab.ferry.ui.components.InsetGroupedCard
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryGreen
import kotlinx.coroutines.launch
import java.io.File

@Composable
fun SettingsScreen(
    state: FerryUiState,
    onOpenScan: () -> Unit,
    onToast: (String) -> Unit,
) {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val scope = rememberCoroutineScope()

    var ignoringBattery by remember { mutableStateOf(checkBatteryOptIgnored(context)) }
    var notifEnabled by remember { mutableStateOf(checkNotificationsEnabled(context)) }
    var installPkgGranted by remember { mutableStateOf(checkCanInstallPackages(context)) }
    var cameraGranted by remember { mutableStateOf(checkCameraGranted(context)) }
    var cloudSyncSheet by remember { mutableStateOf(false) }
    var cloudModeLabel by remember { mutableStateOf("未配置") }

    fun refreshPermissions() {
        ignoringBattery = checkBatteryOptIgnored(context)
        notifEnabled = checkNotificationsEnabled(context)
        installPkgGranted = checkCanInstallPackages(context)
        cameraGranted = checkCameraGranted(context)
        FerryRepository.refreshShizukuStatus()
    }

    val notifPermLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission()
    ) { granted ->
        refreshPermissions()
        if (!granted || !checkNotificationsEnabled(context)) {
            openAppNotificationSettings(context, onToast)
        } else {
            onToast("通知权限已开启")
        }
    }

    val cameraPermLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission()
    ) { granted ->
        refreshPermissions()
        if (granted) {
            onToast("相机权限已开启")
        } else {
            openAppDetailsSettings(context, onToast)
        }
    }

    fun refreshCloudBadge() {
        scope.launch {
            FerryRepository.loadCloudSyncStatus().onSuccess { b ->
                cloudModeLabel = when {
                    b.config.endpoint.isBlank() -> "未配置"
                    b.config.mode == "unified" -> "统一模式 · v${b.config.lastSyncRev}"
                    else -> "隔离模式 · v${b.config.lastSyncRev}"
                }
            }
        }
    }

    LaunchedEffect(Unit) {
        refreshPermissions()
        refreshCloudBadge()
    }

    DisposableEffect(lifecycleOwner) {
        val obs = LifecycleEventObserver { _, ev ->
            if (ev == Lifecycle.Event.ON_RESUME) {
                refreshPermissions()
                refreshCloudBadge()
            }
        }
        lifecycleOwner.lifecycle.addObserver(obs)
        onDispose { lifecycleOwner.lifecycle.removeObserver(obs) }
    }

    val appVersion = remember {
        runCatching {
            val pi = context.packageManager.getPackageInfo(context.packageName, 0)
            pi.versionName ?: "0.2.0"
        }.getOrDefault("0.2.0")
    }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        item {
            Text("设置", style = MaterialTheme.typography.headlineSmall)
        }

        // Section 1: System Permissions (Live-checked, 1-tap grant)
        item {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = "系统权限",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 4.dp),
                )
                InsetGroupedCard {
                    SettingsActionRow(
                        icon = Icons.Rounded.NotificationsActive,
                        title = "通知与来件提醒",
                        subtitle = "后台收到文件时弹出横幅提醒",
                        badge = if (notifEnabled) "已开启" else "去开启",
                        badgeColor = if (notifEnabled) FerryGreen else FerryAmberDeep,
                        onClick = {
                            if (notifEnabled) {
                                openAppNotificationSettings(context, onToast)
                            } else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
                                ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
                            ) {
                                notifPermLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
                            } else {
                                openAppNotificationSettings(context, onToast)
                            }
                        },
                    )

                    InsetDivider()

                    SettingsActionRow(
                        icon = Icons.Rounded.BatteryChargingFull,
                        title = "忽略电池优化",
                        subtitle = "防止锁屏或后台被系统清理",
                        badge = if (ignoringBattery) "已开启" else "建议开启",
                        badgeColor = if (ignoringBattery) FerryGreen else FerryAmberDeep,
                        onClick = { requestBatteryOptWhitelist(context, onToast) },
                    )

                    InsetDivider()

                    SettingsActionRow(
                        icon = Icons.Rounded.InstallMobile,
                        title = "安装应用权限",
                        subtitle = "互传收到 APK 后直接调起安装",
                        badge = if (installPkgGranted) "已授权" else "去授权",
                        badgeColor = if (installPkgGranted) FerryGreen else FerryAmberDeep,
                        onClick = { openUnknownSourcesSettings(context, onToast) },
                    )

                    InsetDivider()

                    SettingsActionRow(
                        icon = Icons.Rounded.QrCodeScanner,
                        title = "相机权限",
                        subtitle = "扫码配对电脑与加入协作组",
                        badge = if (cameraGranted) "已授权" else "去授权",
                        badgeColor = if (cameraGranted) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                        onClick = {
                            if (cameraGranted) {
                                onToast("已授予相机权限")
                            } else {
                                cameraPermLauncher.launch(Manifest.permission.CAMERA)
                            }
                        },
                    )

                    InsetDivider()

                    val shizukuState = state.clipboardSync.shizukuState
                    val shizukuBadge = when (shizukuState) {
                        ShizukuState.AUTHORIZED -> "已授权"
                        ShizukuState.UNAUTHORIZED -> "去授权"
                        ShizukuState.NOT_RUNNING -> "未启动"
                        ShizukuState.NOT_INSTALLED -> "未安装"
                    }
                    val shizukuBadgeColor = when (shizukuState) {
                        ShizukuState.AUTHORIZED -> FerryGreen
                        ShizukuState.UNAUTHORIZED, ShizukuState.NOT_RUNNING -> FerryAmberDeep
                        ShizukuState.NOT_INSTALLED -> MaterialTheme.colorScheme.onSurfaceVariant
                    }
                    val shizukuSub = when (shizukuState) {
                        ShizukuState.AUTHORIZED -> when (state.clipboardSync.activeMode) {
                            ClipboardSyncMode.SHIZUKU_REALTIME -> "Binder 零轮询实时监听就绪"
                            ClipboardSyncMode.SHIZUKU_POLL -> "亮屏低频后台同步就绪"
                            else -> "已授权，开启下方后台剪切板同步生效"
                        }
                        ShizukuState.UNAUTHORIZED -> "免 Root 后台读/写剪贴板（点击授权）"
                        ShizukuState.NOT_RUNNING -> "请先在 Shizuku 中通过无线调试启动服务"
                        ShizukuState.NOT_INSTALLED -> "安装 Shizuku 后解锁免 Root 后台同步（未装则自动降级前台同步）"
                    }
                    SettingsActionRow(
                        icon = Icons.Rounded.Terminal,
                        title = "Shizuku 免 Root 授权",
                        subtitle = shizukuSub,
                        badge = shizukuBadge,
                        badgeColor = shizukuBadgeColor,
                        onClick = {
                            when (FerryRepository.refreshShizukuStatus()) {
                                ShizukuState.AUTHORIZED -> {
                                    onToast("Shizuku 已授权，免 Root 后台剪切板可用")
                                }
                                ShizukuState.UNAUTHORIZED -> {
                                    if (!FerryRepository.requestShizukuPermission()) {
                                        onToast("无法拉起 Shizuku 授权弹窗，请确认 Shizuku 版本 >= v11")
                                    }
                                }
                                ShizukuState.NOT_RUNNING -> {
                                    val launch = context.packageManager.getLaunchIntentForPackage(ShizukuClipboardManager.SHIZUKU_PACKAGE)
                                    if (launch != null) {
                                        runCatching { context.startActivity(launch) }
                                    } else {
                                        onToast("请打开 Shizuku 并通过无线调试启动服务")
                                    }
                                }
                                ShizukuState.NOT_INSTALLED -> {
                                    onToast("未检测到 Shizuku：安装并通过无线调试启动即可解锁后台同步")
                                }
                            }
                        },
                    )
                }
            }
        }

        // Section 2: Background Keep-Alive & Auto-Start
        item {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = "后台常驻与自启",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 4.dp),
                )
                InsetGroupedCard {
                    // LAN Receiver Keep-Alive
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                            modifier = Modifier.weight(1f),
                        ) {
                            Icon(Icons.Rounded.WifiTethering, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
                            Column {
                                Text("局域网接收后台保活", style = MaterialTheme.typography.titleSmall)
                                Text(
                                    text = "切后台保持 :${state.receiver.port} 待命收文件",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                        Switch(
                            checked = state.receiver.keepAlive,
                            onCheckedChange = { enabled ->
                                FerryRepository.setReceiverKeepAlive(enabled)
                                onToast(if (enabled) "已开启局域网接收后台保活" else "已关闭后台保活")
                            },
                        )
                    }

                    InsetDivider()

                    // Background Bidirectional Clipboard Sync (Shizuku + foreground fallback)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        val cs = state.clipboardSync
                        val modeDesc = when {
                            !cs.enabled -> "复制即同步电脑与设备（局域网明文 HTTP，仅建议可信私网开启）"
                            cs.activeMode == ClipboardSyncMode.SHIZUKU_REALTIME -> "运行中 · Shizuku 后台实时监听（局域网 HTTP 双向）"
                            cs.activeMode == ClipboardSyncMode.SHIZUKU_POLL -> "运行中 · Shizuku 亮屏后台同步（局域网 HTTP 双向）"
                            else -> "已降级 · 仅切回 Ferry 前台同步（授权 Shizuku 解锁后台）"
                        }
                        val previewSuffix = when {
                            cs.enabled && cs.lastError.isNotBlank() -> "\n异常：${cs.lastError}"
                            cs.enabled && cs.lastPreview.isNotBlank() -> {
                                val arrow = if (cs.lastDirection == "up") "↑" else "↓"
                                "\n最近 $arrow ${cs.lastPreview}"
                            }
                            else -> ""
                        }
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                            modifier = Modifier.weight(1f),
                        ) {
                            Icon(Icons.Rounded.ContentPasteGo, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
                            Column {
                                Text("后台剪切板实时双向同步", style = MaterialTheme.typography.titleSmall)
                                Text(
                                    text = modeDesc + previewSuffix,
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                        Switch(
                            checked = cs.enabled,
                            onCheckedChange = { enabled ->
                                FerryRepository.setBgClipboardSync(enabled)
                                val stNow = FerryRepository.refreshShizukuStatus()
                                if (enabled && stNow == ShizukuState.UNAUTHORIZED) {
                                    FerryRepository.requestShizukuPermission()
                                }
                                onToast(
                                    when {
                                        !enabled -> "已关闭后台剪切板同步"
                                        stNow == ShizukuState.AUTHORIZED -> "已开启 Shizuku 免 Root 后台剪切板实时同步"
                                        else -> "已开启剪切板同步（未授权 Shizuku 时自动降级前台同步）"
                                    }
                                )
                            },
                        )
                    }

                    InsetDivider()

                    // Auto-start on boot
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                            modifier = Modifier.weight(1f),
                        ) {
                            Icon(Icons.Rounded.PowerSettingsNew, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
                            Column {
                                Text("开机自动启动", style = MaterialTheme.typography.titleSmall)
                                Text(
                                    text = "重启后自动恢复代理与接收服务",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                        Switch(
                            checked = state.autoStartOnBoot,
                            onCheckedChange = { enabled ->
                                FerryRepository.setAutoStartOnBoot(enabled)
                                onToast(if (enabled) "已开启开机自启" else "已关闭开机自启")
                            },
                        )
                    }

                    InsetDivider()

                    // Always-on VPN system setting
                    SettingsActionRow(
                        icon = Icons.Rounded.VpnLock,
                        title = "始终开启的 VPN",
                        subtitle = "在系统 VPN 设置中锁定 Ferry",
                        badge = "前往设置",
                        badgeColor = MaterialTheme.colorScheme.onSurfaceVariant,
                        onClick = {
                            runCatching {
                                context.startActivity(Intent(Settings.ACTION_VPN_SETTINGS))
                            }.onFailure { onToast("无法打开系统 VPN 设置") }
                        },
                    )

                    InsetDivider()

                    // App background permissions (vivo/OriginOS/MIUI autostart)
                    SettingsActionRow(
                        icon = Icons.Rounded.Tune,
                        title = "应用自启与耗电管理",
                        subtitle = "允许自启动 / 允许后台高耗电",
                        badge = "系统详情",
                        badgeColor = MaterialTheme.colorScheme.onSurfaceVariant,
                        onClick = { openAppDetailsSettings(context, onToast) },
                    )
                }
            }
        }

        // Section 3: Sync & Desktop Pairing
        item {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = "云同步",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 4.dp),
                )
                InsetGroupedCard {
                    SettingsActionRow(
                        icon = Icons.Rounded.CloudSync,
                        title = "云同步",
                        subtitle = "WebDAV / S3 跨设备加密同步",
                        badge = cloudModeLabel,
                        badgeColor = if (cloudModeLabel == "未配置") MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.primary,
                        onClick = { cloudSyncSheet = true },
                    )


                }
            }
        }

        // Section 4: Local CA & About
        item {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = "证书与关于",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 4.dp),
                )
                InsetGroupedCard {
                    SettingsActionRow(
                        icon = Icons.Rounded.Security,
                        title = "本机抓包 CA 证书",
                        subtitle = if (state.localCaInstalled) "系统信任库已检测到本机根证书" else "用于本机自抓包解密 HTTPS（未检测到）",
                        badge = if (state.localCaInstalled) "已安装" else "未安装",
                        badgeColor = if (state.localCaInstalled) FerryGreen else FerryAmberDeep,
                        onClick = {
                            scope.launch {
                                val pem = FerryRepository.getLocalMitmCACertPEM()
                                if (pem.isBlank()) {
                                    onToast("证书尚未就绪")
                                    return@launch
                                }
                                runCatching {
                                    val dir = context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS) ?: context.filesDir
                                    File(dir, "Ferry-Local-CA.crt").writeText(pem)
                                }
                                runCatching {
                                    val intent = KeyChain.createInstallIntent().apply {
                                        putExtra(KeyChain.EXTRA_NAME, "Ferry Local Root CA")
                                        putExtra(KeyChain.EXTRA_CERTIFICATE, pem.toByteArray(Charsets.UTF_8))
                                    }
                                    context.startActivity(intent)
                                }.onFailure { onToast("已保存至 Ferry-Local-CA.crt") }
                            }
                        },
                    )

                    InsetDivider()

                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp, vertical = 13.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            Icon(Icons.Rounded.Info, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(20.dp))
                            Column {
                                Text("Ferry v$appVersion", style = MaterialTheme.typography.titleSmall)
                                Text(
                                    text = state.coreVersion.ifBlank { "Mihomo" },
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                }
            }
        }

        item { Spacer(Modifier.width(0.dp)) }
    }

    if (cloudSyncSheet) {
        CloudSyncSheet(
            onDismiss = {
                cloudSyncSheet = false
                refreshCloudBadge()
            },
            onToast = onToast,
        )
    }
}

@Composable
private fun SettingsActionRow(
    icon: ImageVector,
    title: String,
    subtitle: String,
    badge: String,
    badgeColor: Color,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 13.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            modifier = Modifier.weight(1f),
        ) {
            Icon(icon, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
            Column {
                Text(title, style = MaterialTheme.typography.titleSmall)
                Text(
                    text = subtitle,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        Spacer(Modifier.width(8.dp))
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            Surface(
                shape = RoundedCornerShape(8.dp),
                color = badgeColor.copy(alpha = 0.12f),
            ) {
                Text(
                    text = badge,
                    style = MaterialTheme.typography.labelSmall,
                    fontWeight = FontWeight.Medium,
                    color = badgeColor,
                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
                )
            }
            Icon(Icons.Rounded.ChevronRight, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(18.dp))
        }
    }
}

private fun checkNotificationsEnabled(context: Context): Boolean {
    if (!NotificationManagerCompat.from(context).areNotificationsEnabled()) return false
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        return ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED
    }
    return true
}

private fun checkCanInstallPackages(context: Context): Boolean {
    return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
        runCatching { context.packageManager.canRequestPackageInstalls() }.getOrDefault(false)
    } else true
}

private fun checkCameraGranted(context: Context): Boolean {
    return ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED
}

private fun checkBatteryOptIgnored(context: Context): Boolean {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) return true
    val pm = context.getSystemService(Context.POWER_SERVICE) as? PowerManager ?: return false
    return pm.isIgnoringBatteryOptimizations(context.packageName)
}

private fun openAppNotificationSettings(context: Context, onToast: (String) -> Unit) {
    runCatching {
        val intent = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).apply {
                putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
            }
        } else {
            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null))
        }
        context.startActivity(intent)
    }.onFailure { onToast("无法打开系统通知设置") }
}

private fun openUnknownSourcesSettings(context: Context, onToast: (String) -> Unit) {
    runCatching {
        val intent = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${context.packageName}"))
        } else {
            Intent(Settings.ACTION_SECURITY_SETTINGS)
        }
        context.startActivity(intent)
    }.onFailure { openAppDetailsSettings(context, onToast) }
}

private fun openAppDetailsSettings(context: Context, onToast: (String) -> Unit) {
    runCatching {
        val intent = Intent(
            Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
            Uri.fromParts("package", context.packageName, null),
        )
        context.startActivity(intent)
    }.onFailure { onToast("无法打开应用详情") }
}

@SuppressLint("BatteryLife")
private fun requestBatteryOptWhitelist(context: Context, onToast: (String) -> Unit) {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) {
        onToast("当前系统无需设置电池白名单")
        return
    }
    if (checkBatteryOptIgnored(context)) {
        onToast("已加入系统电池优化白名单")
        return
    }
    runCatching {
        val intent = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS).apply {
            data = Uri.parse("package:${context.packageName}")
        }
        context.startActivity(intent)
    }.onFailure {
        runCatching {
            context.startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
        }.onFailure { onToast("请在系统电池设置中允许 Ferry 后台运行") }
    }
}
