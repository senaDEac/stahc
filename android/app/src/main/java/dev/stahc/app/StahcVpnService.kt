package dev.stahc.app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import org.json.JSONObject
import java.net.InetAddress

/**
 * VpnService do stahc: establish() entrega o fd que vira o TUN do
 * wireguard-go (stahc.Stahc.start). Endereço e rotas dos peers são
 * configurados aqui no Builder — no Android não existe netlink.
 */
class StahcVpnService : VpnService() {

    private var pfd: ParcelFileDescriptor? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            stopStahc()
            return START_NOT_STICKY
        }
        val config = getSharedPreferences(PREFS, Context.MODE_PRIVATE)
            .getString(KEY_CONFIG, null)
        if (config.isNullOrBlank()) {
            sendBroadcast(Intent(ACTION_ERROR).putExtra(EXTRA_ERROR, "config vazia"))
            stopStahc()
            return START_NOT_STICKY
        }

        startForegroundWithNotification()

        val builder = Builder()
            .setSession("stahc")
            .setMtu(MTU)
        try {
            val cfg = JSONObject(config)
            val addr = cfg.getString("addr") // "fd00:57ac::3/128"
            val (ip, prefix) = addr.split("/")
            builder.addAddress(InetAddress.getByName(ip), prefix.toInt())
            cfg.optJSONArray("peers")?.let { arr ->
                for (i in 0 until arr.length()) {
                    val cidr = arr.getJSONObject(i).optString("cidr", "")
                    val (rip, rprefix) = cidr.split("/")
                    if (rip.isNotEmpty() && rprefix.isNotEmpty()) {
                        builder.addRoute(InetAddress.getByName(rip), rprefix.toInt())
                    }
                }
            }
        } catch (e: Exception) {
            android.util.Log.e(TAG, "config inválida", e)
            stopStahc()
            return START_NOT_STICKY
        }

        val parcel = builder.establish() ?: run {
            android.util.Log.e(TAG, "VpnService.establish() retornou null — VPN não autorizada ou outra VPN ativa")
            sendBroadcast(Intent(ACTION_ERROR).putExtra(
                EXTRA_ERROR, "VPN não autorizada ou outra VPN ativa"))
            stopStahc()
            return START_NOT_STICKY
        }
        pfd = parcel

        Thread {
            try {
                val url = stahc.Stahc.start(config, parcel.getFd().toLong(), filesDir.path)
                sendBroadcast(Intent(ACTION_URL).putExtra(EXTRA_URL, url))
            } catch (e: Exception) {
                android.util.Log.e(TAG, "stahc.Start falhou", e)
                sendBroadcast(Intent(ACTION_ERROR).putExtra(EXTRA_ERROR, e.message))
                stopStahc()
            }
        }.start()
        return START_STICKY
    }

    private fun startForegroundWithNotification() {
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        if (Build.VERSION.SDK_INT >= 26) {
            nm.createNotificationChannel(
                NotificationChannel(CHANNEL, "stahc", NotificationManager.IMPORTANCE_LOW)
            )
        }
        val notif = Notification.Builder(this, CHANNEL)
            .setContentTitle("stahc")
            .setContentText("Malha P2P ativa")
            .setSmallIcon(R.drawable.ic_stat_stahc)
            .setOngoing(true)
            .build()
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(NOTIF_ID, notif, ServiceInfo.FOREGROUND_SERVICE_TYPE_SYSTEM_EXEMPTED)
        } else {
            startForeground(NOTIF_ID, notif)
        }
    }

    private fun stopStahc() {
        stahc.Stahc.stop()
        pfd?.close()
        pfd = null
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    override fun onDestroy() {
        stopStahc()
        super.onDestroy()
    }

    override fun onRevoke() {
        stopStahc()
        super.onRevoke()
    }

    companion object {
        const val ACTION_START = "dev.stahc.app.START"
        const val ACTION_STOP = "dev.stahc.app.STOP"
        const val ACTION_URL = "dev.stahc.app.URL"
        const val ACTION_ERROR = "dev.stahc.app.ERROR"
        const val EXTRA_URL = "url"
        const val EXTRA_ERROR = "error"
        const val PREFS = "stahc_prefs"
        const val KEY_CONFIG = "config"
        private const val TAG = "StahcVpn"
        private const val CHANNEL = "stahc"
        private const val NOTIF_ID = 1
        private const val MTU = 1420
    }
}
