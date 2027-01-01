package com.plinthlab.ferry.vpn

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.os.UserManager
import android.util.Log
import com.plinthlab.ferry.FerryPrefs
import com.plinthlab.ferry.connect.FerryConnectService

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val action = intent?.action ?: return

        // Ferry stores config & profiles in Credential-Encrypted storage; never touch SharedPreferences
        // before the user unlocks the device (prevents Direct Boot IllegalStateException).
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
            val um = context.getSystemService(UserManager::class.java)
            if (um != null && !um.isUserUnlocked) {
                Log.i(TAG, "Skipping $action until user unlocks device")
                return
            }
        }

        val prefs = runCatching { FerryPrefs(context) }.getOrElse { err ->
            Log.w(TAG, "Unable to read FerryPrefs on $action: ${err.message}")
            return
        }

        val shouldStart = when (action) {
            Intent.ACTION_BOOT_COMPLETED -> prefs.autoStartOnBoot
            Intent.ACTION_MY_PACKAGE_REPLACED -> prefs.autoStartOnBoot || prefs.lastVpnActive
            else -> false
        }
        if (!shouldStart) return

        // Only auto-start VPN when user has already granted Android VPN permission
        runCatching {
            if (VpnService.prepare(context) == null) {
                FerryVpnService.startStandalone(context)
            }
        }.onFailure { err ->
            Log.w(TAG, "Auto-start FerryVpnService skipped: ${err.message}")
        }

        if (prefs.receiverEnabled && prefs.receiverKeepAlive) {
            runCatching {
                FerryConnectService.start(context, "", 19095, prefs.receiverVisibility, "")
            }.onFailure { err ->
                Log.w(TAG, "Auto-start FerryConnectService skipped: ${err.message}")
            }
        }
    }

    companion object {
        private const val TAG = "FerryBootReceiver"
    }
}
