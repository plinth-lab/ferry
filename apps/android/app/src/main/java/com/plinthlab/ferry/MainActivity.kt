package com.plinthlab.ferry

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Apps
import androidx.compose.material.icons.rounded.BugReport
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Devices
import androidx.compose.material.icons.rounded.Public
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.lifecycleScope
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.ui.screens.CaptureScreen
import com.plinthlab.ferry.ui.screens.ConnectScreen
import com.plinthlab.ferry.ui.screens.IncomingOfferDialog
import com.plinthlab.ferry.ui.screens.ProxyScreen
import com.plinthlab.ferry.ui.screens.ScanScreen
import com.plinthlab.ferry.ui.screens.SettingsScreen
import com.plinthlab.ferry.ui.screens.ToolsScreen
import com.plinthlab.ferry.ui.theme.FerryTheme
import com.plinthlab.ferry.vpn.FerryVpnService
import kotlinx.coroutines.launch

private data class NavTab(val label: String, val icon: ImageVector)

class MainActivity : ComponentActivity() {
    private var pendingVpnStart: (() -> Unit)? = null
    private val snackbarHostState = SnackbarHostState()
    private val activeTabState = mutableIntStateOf(0)

    private val vpnPermLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult()
    ) { result ->
        if (result.resultCode == Activity.RESULT_OK) {
            pendingVpnStart?.invoke()
        } else {
            showToast("未授予 VPN 权限")
        }
        pendingVpnStart = null
    }

    private val notifPermLauncher = registerForActivityResult(
        ActivityResultContracts.RequestPermission()
    ) { }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) {
            FerryRepository.onAppWindowFocused()
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            if (ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS)
                != PackageManager.PERMISSION_GRANTED
            ) {
                notifPermLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            }
        }

        handleIncomingShareIntent(intent)
        applyOpenTabExtra(intent)

        setContent {
            var activeTab by remember { activeTabState }
            var showScanner by remember { mutableStateOf(false) }
            var inConnectChatRoom by remember { mutableStateOf(false) }
            // Keep tabs alive once visited so switching tabs is 0ms instant without rebuilding trees
            var visitedTabs by remember { mutableStateOf(setOf(0)) }
            LaunchedEffect(activeTab) {
                if (activeTab !in visitedTabs) {
                    visitedTabs = visitedTabs + activeTab
                }
            }

            FerryTheme(forceDarkStatusBar = showScanner) {
                val state by FerryRepository.state.collectAsState()
                val scope = rememberCoroutineScope()
                val haptics = LocalHapticFeedback.current

                val tabs = remember {
                    listOf(
                        NavTab("代理", Icons.Rounded.Public),
                        NavTab("抓包", Icons.Rounded.BugReport),
                        NavTab("互联", Icons.Rounded.Devices),
                        NavTab("工具", Icons.Rounded.Apps),
                        NavTab("设置", Icons.Rounded.Settings),
                    )
                }

                Box(modifier = Modifier.fillMaxSize()) {
                    Scaffold(
                        modifier = Modifier.fillMaxSize(),
                        snackbarHost = { SnackbarHost(snackbarHostState) },
                        bottomBar = {
                            if (!(activeTab == 2 && inConnectChatRoom)) NavigationBar(
                                containerColor = MaterialTheme.colorScheme.surface,
                                tonalElevation = 0.dp,
                            ) {
                                tabs.forEachIndexed { idx, tab ->
                                    NavigationBarItem(
                                        selected = activeTab == idx,
                                        onClick = {
                                            if (activeTab != idx) {
                                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                                activeTab = idx
                                            }
                                        },
                                        icon = {
                                            if (idx == 2 && state.localPendingOffers.isNotEmpty()) {
                                                BadgedBox(badge = { Badge { Text("${state.localPendingOffers.size}") } }) {
                                                    Icon(tab.icon, contentDescription = tab.label)
                                                }
                                            } else {
                                                Icon(tab.icon, contentDescription = tab.label)
                                            }
                                        },
                                        label = { Text(tab.label, style = MaterialTheme.typography.labelSmall) },
                                    )
                                }
                            }
                        },
                    ) { innerPadding ->
                        Box(
                            modifier = Modifier
                                .fillMaxSize()
                                .padding(innerPadding),
                        ) {
                            if (0 in visitedTabs) {
                                KeepAliveTab(visible = activeTab == 0) {
                                    ProxyScreen(
                                        state = state,
                                        onToggleStandaloneVpn = {
                                            if (state.vpnRunning) {
                                                FerryVpnService.stop(this@MainActivity)
                                                showToast("已断开")
                                            } else {
                                                ensureVpnThen {
                                                    FerryVpnService.startStandalone(this@MainActivity)
                                                }
                                            }
                                        },
                                        onOpenCaptureTab = { activeTab = 1 },
                                        onOpenScanTab = { showScanner = true },
                                        onToast = { showToast(it) },
                                    )
                                }
                            }

                            if (1 in visitedTabs) {
                                KeepAliveTab(visible = activeTab == 1) {
                                    CaptureScreen(
                                        state = state,
                                        isActiveTab = activeTab == 1 && !showScanner,
                                        onStartLocalCaptureVpn = { decryptMode ->
                                            val pkgs = if (state.capturePerAppOnly) state.capturePackages else emptySet()
                                            ensureVpnThen {
                                                FerryVpnService.startLocalMitm(
                                                    context = this@MainActivity,
                                                    decryptMode = decryptMode,
                                                    allowedPackages = pkgs,
                                                )
                                            }
                                        },
                                        onStartCaptureVpn = {
                                            val ip = state.hostIp
                                            val port = state.desktopInfo?.mitmPort ?: FerryRepository.prefs.mitmPort
                                            val pkgs = if (state.capturePerAppOnly) state.capturePackages else emptySet()
                                            ensureVpnThen {
                                                FerryVpnService.startDesktopRelay(
                                                    context = this@MainActivity,
                                                    host = ip,
                                                    port = port,
                                                    mode = FerryVpnService.MODE_DESKTOP_MITM,
                                                    allowedPackages = pkgs,
                                                )
                                            }
                                        },
                                        onStopVpn = {
                                            FerryVpnService.stop(this@MainActivity)
                                            showToast("已停止抓包")
                                        },
                                        onOpenScanTab = { showScanner = true },
                                        onToast = { showToast(it) },
                                    )
                                }
                            }

                            if (2 in visitedTabs) {
                                KeepAliveTab(visible = activeTab == 2) {
                                    ConnectScreen(
                                        state = state,
                                        onOpenScanTab = { showScanner = true },
                                        onChatRoomActiveChange = { inConnectChatRoom = it },
                                        onToast = { showToast(it) },
                                    )
                                }
                            }

                            if (3 in visitedTabs) {
                                KeepAliveTab(visible = activeTab == 3) {
                                    ToolsScreen(
                                        state = state,
                                        onToast = { showToast(it) },
                                    )
                                }
                            }

                            if (4 in visitedTabs) {
                                KeepAliveTab(visible = activeTab == 4) {
                                    SettingsScreen(
                                        state = state,
                                        onOpenScan = { showScanner = true },
                                        onToast = { showToast(it) },
                                    )
                                }
                            }
                        }
                    }

                    state.localPendingOffers.firstOrNull()?.let { pendingOffer ->
                        IncomingOfferDialog(
                            offer = pendingOffer,
                            queueCount = state.localPendingOffers.size,
                            onToast = { showToast(it) },
                        )
                    }

                    if (showScanner) {
                        BackHandler { showScanner = false }
                        Box(modifier = Modifier.fillMaxSize()) {
                            ScanScreen(
                                state = state,
                                onPairedSuccess = {
                                    showScanner = false
                                    activeTab = 0
                                    scope.launch {
                                        FerryRepository.syncDesktopConfigBundle("merge")
                                            .onSuccess { showToast(it) }
                                    }
                                },
                                onToast = { showToast(it) },
                            )
                            Surface(
                                shape = CircleShape,
                                color = Color.Black.copy(alpha = 0.55f),
                                modifier = Modifier
                                    .align(Alignment.TopEnd)
                                    .statusBarsPadding()
                                    .padding(14.dp),
                            ) {
                                IconButton(onClick = { showScanner = false }) {
                                    Icon(Icons.Rounded.Close, "关闭扫码", tint = Color.White)
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        handleIncomingShareIntent(intent)
        applyOpenTabExtra(intent)
    }

    private fun applyOpenTabExtra(intent: Intent?) {
        val tab = intent?.getIntExtra(EXTRA_OPEN_TAB, -1) ?: -1
        if (tab in 0..4) {
            activeTabState.intValue = tab
        }
    }

    companion object {
        const val EXTRA_OPEN_TAB = "open_tab"
    }

    private fun ensureVpnThen(action: () -> Unit) {
        val prep = VpnService.prepare(this)
        if (prep != null) {
            pendingVpnStart = action
            vpnPermLauncher.launch(prep)
        } else {
            action()
        }
    }

    private fun showToast(text: String) {
        lifecycleScope.launch {
            snackbarHostState.currentSnackbarData?.dismiss()
            snackbarHostState.showSnackbar(text)
        }
    }

    private fun handleIncomingShareIntent(intent: Intent?) {
        if (intent == null) return
        when (intent.action) {
            Intent.ACTION_SEND -> {
                @Suppress("DEPRECATION")
                val streamUri = intent.getParcelableExtra<Uri>(Intent.EXTRA_STREAM)
                val sharedText = intent.getStringExtra(Intent.EXTRA_TEXT)
                if (streamUri != null) {
                    activeTabState.intValue = 2
                    lifecycleScope.launch {
                        FerryRepository.uploadUrisToDesktop(listOf(streamUri))
                            .onSuccess { showToast("已发送文件到电脑") }
                            .onFailure { showToast("发送失败: ${it.message}") }
                    }
                } else if (!sharedText.isNullOrBlank()) {
                    activeTabState.intValue = 2
                    lifecycleScope.launch {
                        FerryRepository.pushClipboardToDesktop(sharedText)
                            .onSuccess { showToast("已推送到电脑剪切板") }
                            .onFailure { showToast("发送失败: ${it.message}") }
                    }
                }
            }

            Intent.ACTION_SEND_MULTIPLE -> {
                @Suppress("DEPRECATION")
                val uris = intent.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM).orEmpty()
                if (uris.isNotEmpty()) {
                    activeTabState.intValue = 2
                    lifecycleScope.launch {
                        FerryRepository.uploadUrisToDesktop(uris)
                            .onSuccess { cnt -> showToast("已发送 $cnt 个文件到电脑") }
                            .onFailure { showToast("发送失败: ${it.message}") }
                    }
                }
            }
        }
    }
}

@Composable
private fun KeepAliveTab(
    visible: Boolean,
    content: @Composable () -> Unit,
) {
    Box(
        modifier = Modifier
            .fillMaxSize()
            .layout { measurable, constraints ->
                val placeable = measurable.measure(constraints)
                if (visible) {
                    layout(placeable.width, placeable.height) {
                        placeable.place(0, 0)
                    }
                } else {
                    layout(0, 0) {}
                }
            },
    ) {
        content()
    }
}
