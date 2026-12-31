package com.plinthlab.ferry.vpn

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.VpnService
import com.plinthlab.ferry.FerryPrefs
import com.plinthlab.ferry.connect.FerryConnectService

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val action = intent?.action ?: return
        val prefs = FerryPrefs(context)
        val shouldStart = when (action) {
            Intent.ACTION_BOOT_COMPLETED,
            Intent.ACTION_LOCKED_BOOT_COMPLETED -> prefs.autoStartOnBoot
            Intent.ACTION_MY_PACKAGE_REPLACED -> prefs.autoStartOnBoot || prefs.lastVpnActive
            else -> false
        }
        if (!shouldStart) return

        // Only auto-start when user has already granted Android VPN permission
        if (VpnService.prepare(context) == null) {
            runCatching { FerryVpnService.startStandalone(context) }
        }
        if (prefs.receiverEnabled && prefs.receiverKeepAlive) {
            runCatching {
                FerryConnectService.start(context, "", 19095, prefs.receiverVisibility, "")
            }
        }
    }
}
