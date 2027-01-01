package com.plinthlab.ferry.connect

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import com.plinthlab.ferry.MainActivity
import com.plinthlab.ferry.QuickChatActivity
import com.plinthlab.ferry.R
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.LocalPendingOffer

/**
 * Lightweight foreground keep-alive service for Ferry's embedded Go LAN receiver (:19095 / UDP :19096).
 * Holds zero CPU wakelocks and zero polling loops: Go's net.Listener & ReadFromUDP stay parked in kernel epoll.
 */
class FerryConnectService : Service() {

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                FerryRepository.markKeepAliveRunning(false)
                stopForeground(STOP_FOREGROUND_REMOVE)
                stopSelf()
                return START_NOT_STICKY
            }
            ACTION_STOP_FROM_NOTIF -> {
                FerryRepository.setReceiverKeepAlive(false)
                FerryRepository.markKeepAliveRunning(false)
                stopForeground(STOP_FOREGROUND_REMOVE)
                stopSelf()
                return START_NOT_STICKY
            }
        }

        ensureChannels(this)
        val ip = intent?.getStringExtra(EXTRA_IP).orEmpty()
        val port = intent?.getIntExtra(EXTRA_PORT, 19095) ?: 19095
        val vis = intent?.getStringExtra(EXTRA_VIS).orEmpty().ifBlank { "nearby" }
        val pin = intent?.getStringExtra(EXTRA_PIN).orEmpty()

        startForeground(NOTIF_ID, buildStatusNotification(ip, port, vis, pin))
        FerryRepository.markKeepAliveRunning(true)

        // Ensure embedded Go receiver is active even if service was recreated by OS (START_STICKY)
        FerryRepository.ensureLocalReceiverActiveFromService()
        return START_STICKY
    }

    override fun onDestroy() {
        FerryRepository.markKeepAliveRunning(false)
        super.onDestroy()
    }

    private fun buildStatusNotification(ip: String, port: Int, vis: String, pin: String): Notification {
        val openIntent = PendingIntent.getActivity(
            this,
            101,
            Intent(this, MainActivity::class.java).apply {
                putExtra(MainActivity.EXTRA_OPEN_TAB, 2)
                addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
            },
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val quickChatIntent = PendingIntent.getActivity(
            this,
            104,
            Intent(this, QuickChatActivity::class.java).apply {
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            },
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val stopIntent = PendingIntent.getService(
            this,
            102,
            Intent(this, FerryConnectService::class.java).apply { action = ACTION_STOP_FROM_NOTIF },
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val visLabel = when (vis) {
            "nearby" -> "附近可见"
            "groups" -> "仅组内"
            else -> "隐身"
        }
        val addrText = if (ip.isNotBlank()) "$ip:$port" else ":$port"
        val pinSuffix = if (pin.isNotBlank()) " · 码 $pin" else ""
        val clipMode = FerryRepository.state.value.clipboardSync.activeMode
        val clipSuffix = when (clipMode) {
            com.plinthlab.ferry.clipboard.ClipboardSyncMode.SHIZUKU_REALTIME -> " · Shizuku 剪贴板实时同步"
            com.plinthlab.ferry.clipboard.ClipboardSyncMode.SHIZUKU_POLL -> " · Shizuku 剪贴板同步"
            else -> ""
        }

        return NotificationCompat.Builder(this, CHANNEL_STATUS_ID)
            .setSmallIcon(R.drawable.ic_ferry_tile)
            .setContentTitle("Ferry 局域网接收待命中")
            .setContentText("$visLabel · $addrText$pinSuffix$clipSuffix")
            .setOngoing(true)
            .setSilent(true)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .setContentIntent(openIntent)
            .addAction(0, "快捷消息", quickChatIntent)
            .addAction(0, "关闭保活", stopIntent)
            .build()
    }

    companion object {
        const val CHANNEL_STATUS_ID = "ferry_connect_keepalive"
        const val CHANNEL_OFFER_ID = "ferry_connect_offer_alert"
        const val NOTIF_ID = 2028
        const val OFFER_NOTIF_ID = 2029

        const val ACTION_START = "com.plinthlab.ferry.CONNECT_START"
        const val ACTION_STOP = "com.plinthlab.ferry.CONNECT_STOP"
        const val ACTION_STOP_FROM_NOTIF = "com.plinthlab.ferry.CONNECT_STOP_NOTIF"

        const val EXTRA_IP = "ip"
        const val EXTRA_PORT = "port"
        const val EXTRA_VIS = "vis"
        const val EXTRA_PIN = "pin"

        private fun ensureChannels(context: Context) {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                val nm = context.getSystemService(NotificationManager::class.java) ?: return
                if (nm.getNotificationChannel(CHANNEL_STATUS_ID) == null) {
                    nm.createNotificationChannel(
                        NotificationChannel(
                            CHANNEL_STATUS_ID,
                            "局域网文件接收保活",
                            NotificationManager.IMPORTANCE_LOW,
                        ).apply {
                            description = "后台保持 Ferry 局域网接收待命，低功耗静音通知"
                            setShowBadge(false)
                        }
                    )
                }
                if (nm.getNotificationChannel(CHANNEL_OFFER_ID) == null) {
                    nm.createNotificationChannel(
                        NotificationChannel(
                            CHANNEL_OFFER_ID,
                            "收到局域网文件提醒",
                            NotificationManager.IMPORTANCE_HIGH,
                        ).apply {
                            description = "其他手机或电脑发来文件时弹出确认提醒"
                        }
                    )
                }
            }
        }

        fun start(context: Context, ip: String, port: Int, vis: String, pin: String) {
            val intent = Intent(context, FerryConnectService::class.java).apply {
                action = ACTION_START
                putExtra(EXTRA_IP, ip)
                putExtra(EXTRA_PORT, port)
                putExtra(EXTRA_VIS, vis)
                putExtra(EXTRA_PIN, pin)
            }
            runCatching {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) context.startForegroundService(intent)
                else context.startService(intent)
            }
        }

        fun stop(context: Context) {
            runCatching {
                val intent = Intent(context, FerryConnectService::class.java).apply { action = ACTION_STOP }
                context.startService(intent)
            }
        }

        fun notifyPendingOffer(context: Context, offer: LocalPendingOffer, queueCount: Int) {
            runCatching {
                ensureChannels(context)
                val nm = context.getSystemService(NotificationManager::class.java) ?: return
                val openIntent = PendingIntent.getActivity(
                    context,
                    103,
                    Intent(context, MainActivity::class.java).apply {
                        putExtra(MainActivity.EXTRA_OPEN_TAB, 2)
                        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
                    },
                    PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
                )
                val encTag = if (offer.encrypted) " [AES-256 加密]" else ""
                val title = if (queueCount > 1) {
                    "收到 $queueCount 批局域网文件待确认"
                } else {
                    "${offer.fromDeviceName} 发来 ${offer.files.size} 个文件$encTag"
                }
                val firstName = offer.files.firstOrNull()?.name.orEmpty()
                val text = if (firstName.isNotBlank()) {
                    "$firstName (${fmtSize(offer.totalSize)}) · 点击确认接收"
                } else {
                    "共 ${fmtSize(offer.totalSize)} · 点击确认接收"
                }
                val notif = NotificationCompat.Builder(context, CHANNEL_OFFER_ID)
                    .setSmallIcon(R.drawable.ic_ferry_tile)
                    .setContentTitle(title)
                    .setContentText(text)
                    .setPriority(NotificationCompat.PRIORITY_HIGH)
                    .setAutoCancel(true)
                    .setContentIntent(openIntent)
                    .build()
                nm.notify(OFFER_NOTIF_ID, notif)
            }
        }

        fun cancelOfferAlert(context: Context) {
            runCatching {
                val nm = context.getSystemService(NotificationManager::class.java)
                nm?.cancel(OFFER_NOTIF_ID)
            }
        }

        private fun fmtSize(n: Long): String {
            if (n <= 0) return "0 B"
            val kb = 1024.0
            val mb = kb * 1024.0
            return when {
                n >= mb * 1024 -> String.format("%.2f GB", n / (mb * 1024))
                n >= mb -> String.format("%.1f MB", n / mb)
                n >= kb -> String.format("%.0f KB", n / kb)
                else -> "$n B"
            }
        }
    }
}
