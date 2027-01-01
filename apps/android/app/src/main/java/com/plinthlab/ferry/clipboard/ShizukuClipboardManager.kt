package com.plinthlab.ferry.clipboard

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import rikka.shizuku.Shizuku
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference

enum class ShizukuState {
    NOT_INSTALLED,
    NOT_RUNNING,
    UNAUTHORIZED,
    AUTHORIZED,
}

enum class ClipboardSyncMode {
    OFF,
    SHIZUKU_REALTIME,
    SHIZUKU_POLL,
    FOREGROUND_FALLBACK,
}

data class ClipboardSyncStatus(
    val enabled: Boolean = false,
    val shizukuState: ShizukuState = ShizukuState.NOT_INSTALLED,
    val activeMode: ClipboardSyncMode = ClipboardSyncMode.OFF,
    val lastDirection: String = "", // "up" | "down"
    val lastPreview: String = "",
    val lastSyncAt: Long = 0L,
    val lastError: String = "",
)

/**
 * Coordinates rootless background bidirectional clipboard sync via Shizuku with automatic fallback:
 *
 * Tier 1 (Optimal): Shizuku authorized + IClipboard Binder listener (zero polling, instant background capture).
 * Tier 2 (OEM Fallback): Shizuku authorized + screen-on low-frequency IClipboard poll (1.5s, paused on screen off).
 * Tier 3 (No Shizuku Fallback): Standard ClipboardManager + foreground window-focus capture (no crashes, still usable).
 */
class ShizukuClipboardManager(
    private val appContext: Context,
    private val onLocalClipboardCaptured: suspend (text: String) -> Result<Unit>,
) {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val mainHandler = Handler(Looper.getMainLooper())
    val guard = ClipboardSyncGuard()

    private val _status = MutableStateFlow(ClipboardSyncStatus())
    val status: StateFlow<ClipboardSyncStatus> = _status.asStateFlow()

    @Volatile
    private var syncEnabled: Boolean = false
    @Volatile
    private var shizukuHandle: ShizukuClipboardBridge.ListenerHandle? = null
    @Volatile
    private var pollJob: Job? = null
    @Volatile
    private var debounceJob: Job? = null
    @Volatile
    private var systemClipListenerRegistered = false

    private val systemClipListener = ClipboardManager.OnPrimaryClipChangedListener {
        if (!syncEnabled) return@OnPrimaryClipChangedListener
        // Only handle standard listener when we are not already receiving Shizuku real-time callbacks
        if (_status.value.activeMode == ClipboardSyncMode.FOREGROUND_FALLBACK) {
            scheduleLocalCapture(viaShizuku = false)
        }
    }

    private val binderReceivedListener = Shizuku.OnBinderReceivedListener {
        refreshShizukuState()
        reconcileMonitoring()
    }

    private val binderDeadListener = Shizuku.OnBinderDeadListener {
        refreshShizukuState()
        reconcileMonitoring()
    }

    private val permissionResultListener = Shizuku.OnRequestPermissionResultListener { requestCode, grantResult ->
        if (requestCode == SHIZUKU_PERMISSION_REQ_CODE) {
            val granted = grantResult == PackageManager.PERMISSION_GRANTED
            refreshShizukuState()
            if (granted) {
                reconcileMonitoring()
            }
        }
    }

    fun init(initialEnabled: Boolean) {
        syncEnabled = initialEnabled
        runCatching {
            Shizuku.addBinderReceivedListenerSticky(binderReceivedListener)
            Shizuku.addBinderDeadListener(binderDeadListener)
            Shizuku.addRequestPermissionResultListener(permissionResultListener)
        }
        refreshShizukuState()
        if (syncEnabled) {
            reconcileMonitoring()
        } else {
            _status.update { it.copy(enabled = false, activeMode = ClipboardSyncMode.OFF) }
        }
    }

    fun setEnabled(enabled: Boolean) {
        syncEnabled = enabled
        _status.update { it.copy(enabled = enabled, lastError = if (!enabled) "" else it.lastError) }
        reconcileMonitoring()
    }

    fun refreshShizukuState(): ShizukuState {
        val state = detectShizukuState()
        _status.update { it.copy(shizukuState = state) }
        return state
    }

    private fun detectShizukuState(): ShizukuState {
        val installed = isShizukuInstalled()
        val binderAlive = runCatching { Shizuku.pingBinder() }.getOrDefault(false)
        if (!binderAlive) {
            return if (installed) ShizukuState.NOT_RUNNING else ShizukuState.NOT_INSTALLED
        }
        val granted = runCatching {
            if (Shizuku.isPreV11()) false
            else Shizuku.checkSelfPermission() == PackageManager.PERMISSION_GRANTED
        }.getOrDefault(false)
        return if (granted) ShizukuState.AUTHORIZED else ShizukuState.UNAUTHORIZED
    }

    fun isShizukuInstalled(): Boolean {
        return runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                appContext.packageManager.getPackageInfo(
                    SHIZUKU_PACKAGE,
                    PackageManager.PackageInfoFlags.of(0),
                )
            } else {
                @Suppress("DEPRECATION")
                appContext.packageManager.getPackageInfo(SHIZUKU_PACKAGE, 0)
            }
            true
        }.getOrDefault(false)
    }

    /**
     * Trigger Shizuku runtime permission prompt if binder is alive and not yet granted.
     */
    fun requestShizukuPermission(): Boolean {
        val cur = refreshShizukuState()
        if (cur == ShizukuState.AUTHORIZED) {
            reconcileMonitoring()
            return true
        }
        if (cur != ShizukuState.UNAUTHORIZED) return false
        return runCatching {
            if (!Shizuku.isPreV11()) {
                Shizuku.requestPermission(SHIZUKU_PERMISSION_REQ_CODE)
                true
            } else {
                false
            }
        }.getOrDefault(false)
    }

    /**
     * Called from MainActivity.onWindowFocusChanged(true) so fallback mode seamlessly catches
     * clipboard changes whenever the user switches back into Ferry without Shizuku.
     */
    fun onAppWindowFocused() {
        if (!syncEnabled) return
        if (_status.value.activeMode == ClipboardSyncMode.FOREGROUND_FALLBACK) {
            scheduleLocalCapture(viaShizuku = false)
        }
    }

    /**
     * Apply a remote clipboard text received from Desktop / LAN Peer into Android's clipboard
     * with anti-echo guard so it never loops back.
     */
    fun applyRemoteClipboard(
        text: String,
        fromDeviceId: String,
        localDeviceIds: Set<String>,
    ): Boolean {
        if (!syncEnabled) return false
        val decision = guard.shouldApplyRemote(
            rawText = text,
            fromDeviceId = fromDeviceId,
            localDeviceIds = localDeviceIds,
        )
        if (decision !is ClipboardSyncGuard.Decision.Accept) return false

        val shizukuReady = detectShizukuState() == ShizukuState.AUTHORIZED
        var written = false
        var writeErr: String? = null
        if (shizukuReady) {
            written = runCatching { ShizukuClipboardBridge.writePrimaryClip(decision.text, "Ferry") }
                .getOrDefault(false)
        }
        if (!written) {
            val (ok, errMsg) = writeClipboardViaSystemSync(decision.text)
            written = ok
            writeErr = errMsg
        }
        if (written) {
            _status.update {
                it.copy(
                    lastDirection = "down",
                    lastPreview = decision.text.replace('\n', ' ').trim().take(48),
                    lastSyncAt = System.currentTimeMillis(),
                    lastError = "",
                )
            }
        } else {
            guard.revertRemoteApply(decision.hash)
            _status.update {
                it.copy(lastError = writeErr ?: "写入系统剪贴板失败（后台未授权 Shizuku）")
            }
        }
        return written
    }

    /**
     * Suppress transient internal clipboard writes (e.g. FerryTextExpandService paste+restore).
     */
    fun suppressInternalWrite(text: String, durationMs: Long = 2_000L) {
        guard.suppressBriefly(durationMs)
        if (text.isNotBlank()) {
            guard.markInternalWrite(text, durationMs)
        }
    }

    @Synchronized
    fun reconcileMonitoring() {
        stopMonitoringLocked()
        val shizukuState = refreshShizukuState()
        if (!syncEnabled) {
            _status.update { it.copy(enabled = false, shizukuState = shizukuState, activeMode = ClipboardSyncMode.OFF) }
            return
        }

        if (shizukuState == ShizukuState.AUTHORIZED) {
            // Seed current clipboard once so enabling sync doesn't unexpectedly broadcast stale text
            runCatching { ShizukuClipboardBridge.readPrimaryClip(appContext) }
                .getOrNull()
                ?.takeIf { !it.isSensitive && it.text.isNotBlank() }
                ?.let { guard.seedInitialLocal(it.text) }

            val handle = ShizukuClipboardBridge.registerPrimaryClipListener {
                scheduleLocalCapture(viaShizuku = true)
            }
            if (handle != null) {
                shizukuHandle = handle
                _status.update {
                    it.copy(
                        enabled = true,
                        shizukuState = shizukuState,
                        activeMode = ClipboardSyncMode.SHIZUKU_REALTIME,
                        lastError = "",
                    )
                }
                return
            }

            // Tier 2: Some OEM ROMs restrict IOnPrimaryClipChangedListener Binder registration;
            // fall back cleanly to low-frequency screen-on Shizuku polling (0 CPU when screen off).
            startShizukuPollLocked()
            _status.update {
                it.copy(
                    enabled = true,
                    shizukuState = shizukuState,
                    activeMode = ClipboardSyncMode.SHIZUKU_POLL,
                    lastError = "",
                )
            }
            return
        }

        // Tier 3: Shizuku not installed / stopped / unauthorized -> graceful foreground fallback
        registerSystemForegroundListenerLocked()
        _status.update {
            it.copy(
                enabled = true,
                shizukuState = shizukuState,
                activeMode = ClipboardSyncMode.FOREGROUND_FALLBACK,
                lastError = "",
            )
        }
    }

    private fun startShizukuPollLocked() {
        pollJob?.cancel()
        pollJob = scope.launch {
            while (isActive && syncEnabled) {
                delay(SHIZUKU_POLL_INTERVAL_MS)
                if (!isScreenInteractive()) continue
                if (detectShizukuState() != ShizukuState.AUTHORIZED) {
                    reconcileMonitoring()
                    break
                }
                captureNow(viaShizuku = true)
            }
        }
    }

    private fun registerSystemForegroundListenerLocked() {
        if (systemClipListenerRegistered) return
        mainHandler.post {
            runCatching {
                val cm = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return@post
                cm.primaryClip?.let { clip ->
                    val snap = ShizukuClipboardBridge.extractSnapshot(appContext, clip)
                    if (!snap.isSensitive && snap.text.isNotBlank()) {
                        guard.seedInitialLocal(snap.text)
                    }
                }
                cm.addPrimaryClipChangedListener(systemClipListener)
                systemClipListenerRegistered = true
            }
        }
    }

    private fun stopMonitoringLocked() {
        debounceJob?.cancel()
        debounceJob = null
        pollJob?.cancel()
        pollJob = null
        runCatching { shizukuHandle?.unregister() }
        shizukuHandle = null
        if (systemClipListenerRegistered) {
            systemClipListenerRegistered = false
            mainHandler.post {
                runCatching {
                    val cm = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
                    cm?.removePrimaryClipChangedListener(systemClipListener)
                }
            }
        }
    }

    private fun scheduleLocalCapture(viaShizuku: Boolean) {
        debounceJob?.cancel()
        debounceJob = scope.launch {
            delay(ClipboardSyncGuard.DEFAULT_DEBOUNCE_MS)
            if (!syncEnabled) return@launch
            captureNow(viaShizuku)
        }
    }

    private suspend fun captureNow(viaShizuku: Boolean) {
        val snap = if (viaShizuku) {
            runCatching { ShizukuClipboardBridge.readPrimaryClip(appContext) }.getOrNull()
        } else {
            readSystemClipboardSnapshot()
        } ?: return

        val decision = guard.shouldUploadLocal(
            rawText = snap.text,
            isSensitive = snap.isSensitive,
        )
        if (decision !is ClipboardSyncGuard.Decision.Accept) return

        val res = runCatching { onLocalClipboardCaptured(decision.text) }.getOrElse { Result.failure(it) }
        res.onSuccess {
            _status.update {
                it.copy(
                    lastDirection = "up",
                    lastPreview = decision.text.replace('\n', ' ').trim().take(48),
                    lastSyncAt = System.currentTimeMillis(),
                    lastError = "",
                )
            }
        }.onFailure { err ->
            _status.update {
                it.copy(lastError = err.message ?: "推送剪贴板失败")
            }
        }
    }

    private fun writeClipboardViaSystemSync(text: String): Pair<Boolean, String?> {
        fun doWrite(): Pair<Boolean, String?> {
            return runCatching {
                val cm = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
                    ?: return false to "系统剪贴板服务不可用"
                cm.setPrimaryClip(ClipData.newPlainText("Ferry", text))
                true to null
            }.getOrElse { e ->
                false to (e.message ?: "系统拒绝写入剪贴板")
            }
        }
        if (Looper.myLooper() == Looper.getMainLooper()) {
            return doWrite()
        }
        val latch = CountDownLatch(1)
        val okRef = AtomicBoolean(false)
        val errRef = AtomicReference<String?>(null)
        val posted = mainHandler.post {
            val (ok, err) = doWrite()
            okRef.set(ok)
            errRef.set(err)
            latch.countDown()
        }
        if (!posted) {
            return false to "主线程消息队列不可用"
        }
        val finished = runCatching { latch.await(1_500L, TimeUnit.MILLISECONDS) }.getOrDefault(false)
        if (!finished) {
            return false to "写入剪贴板超时"
        }
        return okRef.get() to errRef.get()
    }

    private fun readSystemClipboardSnapshot(): ClipSnapshot? {
        return runCatching {
            val cm = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return null
            val clip = cm.primaryClip ?: return null
            ShizukuClipboardBridge.extractSnapshot(appContext, clip)
        }.getOrNull()
    }

    private fun isScreenInteractive(): Boolean {
        val pm = appContext.getSystemService(Context.POWER_SERVICE) as? PowerManager ?: return true
        return pm.isInteractive
    }

    companion object {
        const val SHIZUKU_PACKAGE = "moe.shizuku.privileged.api"
        private const val SHIZUKU_PERMISSION_REQ_CODE = 4091
        private const val SHIZUKU_POLL_INTERVAL_MS = 1_500L
    }
}
