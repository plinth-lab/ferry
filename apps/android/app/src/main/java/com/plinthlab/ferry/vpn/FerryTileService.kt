package com.plinthlab.ferry.vpn

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import com.plinthlab.ferry.MainActivity
import com.plinthlab.ferry.core.FerryRepository

class FerryTileService : TileService() {
    override fun onStartListening() {
        super.onStartListening()
        refreshTile()
    }

    override fun onClick() {
        super.onClick()
        val st = FerryRepository.state.value
        if (st.vpnRunning) {
            FerryVpnService.stop(this)
        } else {
            val prep = VpnService.prepare(this)
            if (prep != null) {
                val i = Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                    startActivityAndCollapse(
                        android.app.PendingIntent.getActivity(this, 10, i, android.app.PendingIntent.FLAG_IMMUTABLE)
                    )
                } else {
                    @Suppress("DEPRECATION")
                    startActivityAndCollapse(i)
                }
            } else {
                FerryVpnService.startStandalone(this)
            }
        }
        refreshTile()
    }

    private fun refreshTile() {
        val tile = qsTile ?: return
        val st = FerryRepository.state.value
        tile.state = if (st.vpnRunning) Tile.STATE_ACTIVE else Tile.STATE_INACTIVE
        tile.label = if (st.vpnRunning) {
            if (st.vpnMode == FerryVpnService.MODE_DESKTOP_MITM) "Ferry 抓包中" else "Ferry 已连接"
        } else {
            "Ferry 代理"
        }
        tile.updateTile()
    }

    companion object {
        fun requestUpdate(context: Context) {
            runCatching {
                requestListeningState(context, ComponentName(context, FerryTileService::class.java))
            }
        }
    }
}
