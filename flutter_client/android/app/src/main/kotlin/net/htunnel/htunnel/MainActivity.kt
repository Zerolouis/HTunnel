package net.htunnel.htunnel

import android.app.*
import android.content.Intent
import android.os.Build
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

class MainActivity : FlutterActivity() {
    override fun configureFlutterEngine(engine: FlutterEngine) {
        super.configureFlutterEngine(engine)
        MethodChannel(engine.dartExecutor.binaryMessenger, "htunnel/forwarding")
            .setMethodCallHandler { call, result ->
                val service = Intent(this, ForwardingService::class.java)
                try {
                    when (call.method) {
                        "start" -> if (Build.VERSION.SDK_INT >= 26) startForegroundService(service)
                                   else startService(service)
                        "stop" -> stopService(service)
                        else -> return@setMethodCallHandler result.notImplemented()
                    }
                    result.success(null)
                } catch (e: RuntimeException) {
                    result.error("UNAVAILABLE", "Background forwarding unavailable", null)
                }
            }
    }
}

class ForwardingService : Service() {
    override fun onBind(intent: Intent?) = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val channel = "tunnel"
        val notification = if (Build.VERSION.SDK_INT >= 26) {
            getSystemService(NotificationManager::class.java).createNotificationChannel(
                NotificationChannel(channel, "隧道连接", NotificationManager.IMPORTANCE_LOW)
            )
            Notification.Builder(this, channel)
        } else {
            @Suppress("DEPRECATION")
            Notification.Builder(this)
        }
        val open = Intent(this, MainActivity::class.java).addFlags(
            Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        startForeground(1, notification.setContentTitle("HTunnel 正在转发")
            .setContentText("点按查看映射或断开连接")
            .setSmallIcon(android.R.drawable.stat_sys_upload_done)
            .setOngoing(true)
            .setContentIntent(PendingIntent.getActivity(this, 0, open, PendingIntent.FLAG_IMMUTABLE))
            .build())
        return START_NOT_STICKY
    }
}
