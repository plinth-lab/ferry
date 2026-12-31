package com.plinthlab.ferry.vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import androidx.core.app.NotificationCompat
import com.plinthlab.ferry.MainActivity
import com.plinthlab.ferry.R
import com.plinthlab.ferry.core.FerryRepository
import ferrycore.Ferrycore
import ferrycore.SocketProtector
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

class FerryVpnService : VpnService(), SocketProtector {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var tunPfd: ParcelFileDescriptor? = null

    override fun protect(fd: Int): Boolean {
        return super.protect(fd)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val action = intent?.action ?: ACTION_START
        if (action == ACTION_STOP) {
            FerryRepository.prefs.lastVpnActive = false
            stopVpnInternal()
            stopSelf()
            return START_NOT_STICKY
        }
        if (intent == null && !FerryRepository.prefs.lastVpnActive) {
            stopSelf()
            return START_NOT_STICKY
        }

        val mode = intent?.getStringExtra(EXTRA_MODE) ?: MODE_STANDALONE
        val upstreamHost = intent?.getStringExtra(EXTRA_UPSTREAM_HOST).orEmpty()
        val upstreamPort = intent?.getIntExtra(EXTRA_UPSTREAM_PORT, 18888) ?: 18888
        val decryptMode = intent?.getStringExtra(EXTRA_DECRYPT_MODE) ?: "smart"
        val allowedPkgs = intent?.getStringArrayListExtra(EXTRA_ALLOWED_PACKAGES) ?: arrayListOf()

        startForeground(NOTIF_ID, buildNotification(mode, upstreamHost, upstreamPort, allowedPkgs.size))
        FerryRepository.markVpnState(running = false, mode = "", busy = true)

        scope.launch {
            try {
                stopExistingTunnelOnly()
                FerryRepository.ensureCoreInitialized(this@FerryVpnService)

                val builder = Builder()
                    .setSession(when (mode) { MODE_LOCAL_MITM -> "Ferry 本机自抓包"; MODE_DESKTOP_MITM -> "Ferry 电脑抓包"; else -> "Ferry 分流代理" })
                    .setMtu(9000)
                    .addAddress("172.19.0.1", 30)
                    .addRoute("0.0.0.0", 0)
                    .addDnsServer("172.19.0.2")

                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                    builder.setMetered(false)
                }

                if ((mode == MODE_DESKTOP_MITM || mode == MODE_LOCAL_MITM) && allowedPkgs.isNotEmpty()) {
                    for (pkg in allowedPkgs) {
                        if (pkg != packageName) {
                            runCatching { builder.addAllowedApplication(pkg) }
                        }
                    }
                } else {
                    runCatching { builder.addDisallowedApplication(packageName) }
                }

                val pfd = builder.establish() ?: throw IllegalStateException("系统未授予 VPN 通道权限")
                tunPfd = pfd
                val fd = pfd.detachFd()
                // After detachFd, Go/Mihomo owns closing the fd; clear our reference to avoid double close
                tunPfd = null

                when (mode) {
                    MODE_STANDALONE -> Ferrycore.startStandaloneVPN(fd)
                    MODE_LOCAL_MITM -> Ferrycore.startLocalMitmVPN(fd, decryptMode)
                    else -> Ferrycore.startUpstreamRelayVPN(fd, upstreamHost, upstreamPort, mode)
                }
                FerryRepository.prefs.lastVpnActive = (mode == MODE_STANDALONE)
                FerryRepository.markVpnState(running = true, mode = mode, busy = false)
                FerryTileService.requestUpdate(this@FerryVpnService)
            } catch (e: Exception) {
                stopExistingTunnelOnly()
                FerryRepository.markVpnState(
                    running = false,
                    mode = "",
                    busy = false,
                    error = e.message ?: "启动 VPN 失败",
                )
                stopForeground(STOP_FOREGROUND_REMOVE)
                stopSelf()
            }
        }
        return START_STICKY
    }

    private fun stopExistingTunnelOnly() {
        runCatching { Ferrycore.stopVPN() }
        runCatching { tunPfd?.close() }
        tunPfd = null
    }

    private fun stopVpnInternal() {
        stopExistingTunnelOnly()
        FerryRepository.markVpnState(running = false, mode = "", busy = false)
        FerryTileService.requestUpdate(this)
        stopForeground(STOP_FOREGROUND_REMOVE)
    }

    override fun onTaskRemoved(rootIntent: Intent?) {
        // Keep foreground VPN running when user swipes app away from Recents
        super.onTaskRemoved(rootIntent)
    }

    override fun onRevoke() {
        FerryRepository.prefs.lastVpnActive = false
        stopVpnInternal()
        super.onRevoke()
    }

    override fun onDestroy() {
        stopExistingTunnelOnly()
        super.onDestroy()
    }

    private fun buildNotification(mode: String, host: String, port: Int, appCount: Int): Notification {
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val ch = NotificationChannel(CHANNEL_ID, "Ferry 网络服务", NotificationManager.IMPORTANCE_LOW).apply {
                description = "Ferry 代理分流与开发者抓包通道"
                setShowBadge(false)
            }
            nm.createNotificationChannel(ch)
        }

        val openIntent = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val stopIntent = PendingIntent.getService(
            this,
            1,
            Intent(this, FerryVpnService::class.java).apply { action = ACTION_STOP },
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )

        val title = when (mode) {
            MODE_LOCAL_MITM -> "Ferry 本机自抓包中"
            MODE_DESKTOP_MITM -> "Ferry 电脑抓包中"
            MODE_DESKTOP_PROXY -> "Ferry 借道电脑代理"
            else -> "Ferry 独立代理分流中"
        }
        val content = when (mode) {
            MODE_LOCAL_MITM -> if (appCount > 0) "本机抓包（$appCount 个 App）+ 代理分流" else "本机整机自抓包 + 代理分流"
            MODE_DESKTOP_MITM -> if (appCount > 0) "仅抓 $appCount 个指定 App · 电脑 $host:$port" else "整机抓包 · 电脑 $host:$port"
            MODE_DESKTOP_PROXY -> "经由电脑 $host:$port 分流"
            else -> "代理分流运行中"
        }

        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_ferry_tile)
            .setContentTitle(title)
            .setContentText(content)
            .setOngoing(true)
            .setContentIntent(openIntent)
            .addAction(0, "断开连接", stopIntent)
            .build()
    }

    companion object {
        const val CHANNEL_ID = "ferry_vpn_channel"
        const val NOTIF_ID = 2026
        const val ACTION_START = "com.plinthlab.ferry.VPN_START"
        const val ACTION_STOP = "com.plinthlab.ferry.VPN_STOP"
        const val EXTRA_MODE = "mode"
        const val EXTRA_UPSTREAM_HOST = "upstream_host"
        const val EXTRA_UPSTREAM_PORT = "upstream_port"
        const val EXTRA_ALLOWED_PACKAGES = "allowed_packages"
        const val EXTRA_DECRYPT_MODE = "decrypt_mode"

        const val MODE_STANDALONE = "standalone"
        const val MODE_LOCAL_MITM = "local_mitm"
        const val MODE_DESKTOP_MITM = "desktop_mitm"
        const val MODE_DESKTOP_PROXY = "desktop_proxy"

        fun startStandalone(context: Context) {
            val intent = Intent(context, FerryVpnService::class.java).apply {
                action = ACTION_START
                putExtra(EXTRA_MODE, MODE_STANDALONE)
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) context.startForegroundService(intent)
            else context.startService(intent)
        }

        fun startLocalMitm(
            context: Context,
            decryptMode: String = "smart",
            allowedPackages: Collection<String> = emptyList(),
        ) {
            val intent = Intent(context, FerryVpnService::class.java).apply {
                action = ACTION_START
                putExtra(EXTRA_MODE, MODE_LOCAL_MITM)
                putExtra(EXTRA_DECRYPT_MODE, decryptMode)
                putStringArrayListExtra(EXTRA_ALLOWED_PACKAGES, ArrayList(allowedPackages))
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) context.startForegroundService(intent)
            else context.startService(intent)
        }

        fun startDesktopRelay(
            context: Context,
            host: String,
            port: Int,
            mode: String = MODE_DESKTOP_MITM,
            allowedPackages: Collection<String> = emptyList(),
        ) {
            val intent = Intent(context, FerryVpnService::class.java).apply {
                action = ACTION_START
                putExtra(EXTRA_MODE, mode)
                putExtra(EXTRA_UPSTREAM_HOST, host)
                putExtra(EXTRA_UPSTREAM_PORT, port)
                putStringArrayListExtra(EXTRA_ALLOWED_PACKAGES, ArrayList(allowedPackages))
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) context.startForegroundService(intent)
            else context.startService(intent)
        }

        fun stop(context: Context) {
            val intent = Intent(context, FerryVpnService::class.java).apply { action = ACTION_STOP }
            context.startService(intent)
        }
    }
}
