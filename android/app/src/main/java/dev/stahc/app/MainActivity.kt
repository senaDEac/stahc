package dev.stahc.app

import android.app.Activity
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.view.View
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast

class MainActivity : Activity() {

    private lateinit var configScroll: ScrollView
    private lateinit var configEdit: EditText
    private lateinit var connectBtn: Button
    private lateinit var statusText: TextView
    private lateinit var webView: WebView

    private val urlReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            when (intent.action) {
                StahcVpnService.ACTION_URL -> {
                    val url = intent.getStringExtra(StahcVpnService.EXTRA_URL)
                    if (!url.isNullOrEmpty()) showChat(url)
                }
                StahcVpnService.ACTION_ERROR -> {
                    val err = intent.getStringExtra(StahcVpnService.EXTRA_ERROR)
                    Toast.makeText(this@MainActivity, "stahc: $err", Toast.LENGTH_LONG).show()
                    statusText.text = "erro: $err"
                }
            }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
        }

        statusText = TextView(this).apply {
            text = "stahc"
            textSize = 12f
            setPadding(16, 8, 16, 8)
        }
        root.addView(statusText)

        configScroll = ScrollView(this)
        val configBox = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }

        configEdit = EditText(this).apply {
            setText(getSharedPreferences(StahcVpnService.PREFS, MODE_PRIVATE)
                .getString(StahcVpnService.KEY_CONFIG, EXAMPLE_CONFIG))
            minLines = 10
            textSize = 11f
            typeface = android.graphics.Typeface.MONOSPACE
            setPadding(16, 8, 16, 8)
            hint = "config JSON do nó"
        }
        configBox.addView(configEdit)

        connectBtn = Button(this).apply {
            text = "Conectar"
            setOnClickListener { onConnectClick() }
        }
        configBox.addView(connectBtn)
        configScroll.addView(configBox)
        root.addView(configScroll, LinearLayout.LayoutParams(
            LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f))

        webView = WebView(this).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.mediaPlaybackRequiresUserGesture = false
            webViewClient = WebViewClient()
            visibility = View.GONE
        }
        root.addView(webView, LinearLayout.LayoutParams(
            LinearLayout.LayoutParams.MATCH_PARENT, 0, 2f))

        setContentView(root)

        val filter = IntentFilter().apply {
            addAction(StahcVpnService.ACTION_URL)
            addAction(StahcVpnService.ACTION_ERROR)
        }
        if (Build.VERSION.SDK_INT >= 33) {
            registerReceiver(urlReceiver, filter, RECEIVER_NOT_EXPORTED)
        } else {
            registerReceiver(urlReceiver, filter)
        }

        // Se o nó já está rodando (processo sobreviveu), mostra a UI direto.
        if (stahc.Stahc.running()) {
            statusText.text = "nó ativo — aguardando URL…"
        }

        // Android 13+: notificação do foreground service precisa de
        // permissão runtime — sem ela o serviço pode ser morto.
        if (Build.VERSION.SDK_INT >= 33) {
            requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIF)
        }
    }

    private fun onConnectClick() {
        if (stahc.Stahc.running()) {
            startService(Intent(this, StahcVpnService::class.java)
                .setAction(StahcVpnService.ACTION_STOP))
            connectBtn.text = "Conectar"
            statusText.text = "parando…"
            webView.visibility = View.GONE
            configScroll.visibility = View.VISIBLE
            return
        }

        val config = configEdit.text.toString().trim()
        getSharedPreferences(StahcVpnService.PREFS, MODE_PRIVATE).edit()
            .putString(StahcVpnService.KEY_CONFIG, config).apply()

        val prepare = VpnService.prepare(this)
        if (prepare != null) {
            statusText.text = "autorize a VPN…"
            startActivityForResult(prepare, REQ_VPN)
        } else {
            startVpn()
        }
    }

    @Deprecated("usar ActivityResult")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == REQ_VPN) {
            if (resultCode == RESULT_OK) startVpn() else statusText.text = "VPN negada"
        }
    }

    private fun startVpn() {
        statusText.text = "subindo túnel…"
        connectBtn.text = "Desconectar"
        // watchdog: se em 15s não veio URL nem erro, algo travou —
        // provável consentimento VPN pendente ou establish() nulo.
        webView.postDelayed({
            if (webView.visibility != View.VISIBLE && stahc.Stahc.running().not()) {
                statusText.text = "sem resposta do túnel — verifique a autorização VPN (logcat: StahcVpn)"
            }
        }, 15_000)
        startForegroundService(Intent(this, StahcVpnService::class.java)
            .setAction(StahcVpnService.ACTION_START))
    }

    private fun showChat(url: String) {
        configScroll.visibility = View.GONE
        webView.visibility = View.VISIBLE
        webView.loadUrl(url + "/contacts.html")
        statusText.text = url
    }

    override fun onDestroy() {
        unregisterReceiver(urlReceiver)
        super.onDestroy()
    }

    companion object {
        private const val REQ_VPN = 1
        private const val REQ_NOTIF = 2
        private const val EXAMPLE_CONFIG = """{
  "name": "stahc-membro",
  "listen": 51820,
  "addr": "fd00:57ac::3/128",
  "priv": "<sua-chave-privada-wg-base64>",
  "endpoint": "<seu-ip-publico>:51820",
  "meshPort": 7777,
  "presenceSec": 15,
  "peers": [
    {"pub": "<wg-pub-do-seed>", "endpoint": "<ip-do-seed>:51820", "cidr": "fd00:57ac::2/128"}
  ]
}"""
    }
}
