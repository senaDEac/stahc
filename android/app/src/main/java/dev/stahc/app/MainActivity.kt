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
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import java.io.File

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

        val root = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }

        statusText = TextView(this).apply {
            text = "stahc"
            textSize = 12f
            setPadding(16, 8, 16, 8)
        }
        root.addView(statusText)

        // Barra de botões sempre visível.
        connectBtn = Button(this).apply {
            text = "Conectar"
            setOnClickListener { onConnectClick() }
        }
        val advancedBtn = Button(this).apply {
            text = "Avançado"
            textSize = 11f
            setOnClickListener {
                configScroll.visibility =
                    if (configScroll.visibility == View.VISIBLE) View.GONE else View.VISIBLE
            }
        }
        root.addView(LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            addView(connectBtn)
            addView(advancedBtn)
        })

        // Credenciais do membro (chaves WG) NUNCA aparecem por padrão:
        // a config vem de SharedPreferences ou de
        // <externalFilesDir>/stahc-config.json (adb push). O editor
        // JSON só existe dentro do painel "Avançado" (nascido oculto).
        configScroll = ScrollView(this).apply { visibility = View.GONE }
        configEdit = EditText(this).apply {
            minLines = 10
            textSize = 11f
            typeface = android.graphics.Typeface.MONOSPACE
            setPadding(16, 8, 16, 8)
            hint = "config JSON do nó"
        }
        configScroll.addView(configEdit)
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

        if (stahc.Stahc.running()) {
            statusText.text = "nó ativo — aguardando URL…"
        }

        // Android 13+: notificação do foreground service precisa de
        // permissão runtime — sem ela o serviço pode ser morto.
        if (Build.VERSION.SDK_INT >= 33) {
            requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIF)
        }
    }

    // resolveConfig: prefs → arquivo externalFilesDir/stahc-config.json.
    // O arquivo é o caminho "oficial" de provisionamento (adb push) —
    // as chaves WG nunca passam pela tela.
    private fun resolveConfig(): String {
        val prefs = getSharedPreferences(StahcVpnService.PREFS, MODE_PRIVATE)
        val fromPrefs = prefs.getString(StahcVpnService.KEY_CONFIG, "")?.trim().orEmpty()
        if (fromPrefs.isNotEmpty()) return fromPrefs
        // filesDir (interno): provisionável via `adb shell run-as
        // dev.stahc.app` — /sdcard/Android/data é bloqueado pelo
        // scoped storage para adb push.
        val internal = File(filesDir, "stahc-config.json")
        if (internal.exists()) return internal.readText().trim()
        val external = File(getExternalFilesDir(null), "stahc-config.json")
        return if (external.exists()) external.readText().trim() else ""
    }

    private fun onConnectClick() {
        if (stahc.Stahc.running()) {
            startService(Intent(this, StahcVpnService::class.java)
                .setAction(StahcVpnService.ACTION_STOP))
            connectBtn.text = "Conectar"
            statusText.text = "parando…"
            webView.visibility = View.GONE
            configScroll.visibility = View.GONE
            return
        }

        val config = resolveConfig()
        if (config.isEmpty()) {
            statusText.text = "config não encontrada — provisionar stahc-config.json"
            configScroll.visibility = View.VISIBLE
            return
        }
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
        webView.postDelayed({
            if (webView.visibility != View.VISIBLE && stahc.Stahc.running().not()) {
                statusText.text = "sem resposta do túnel — verifique a autorização VPN (logcat: StahcVpn)"
            }
        }, 15_000)
        startForegroundService(Intent(this, StahcVpnService::class.java)
            .setAction(StahcVpnService.ACTION_START))
    }

    private fun showChat(url: String) {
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
    }
}
