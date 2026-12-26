package io.github.leandro74.coreview.collector

import android.app.ActivityManager
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.TrafficStats
import android.os.BatteryManager
import android.os.Environment
import android.os.StatFs
import android.os.SystemClock
import android.provider.Settings
import io.github.leandro74.coreview.protocol.Report
import java.time.Instant
import java.util.UUID

class AndroidMetricsCollector(private val context: Context) {
    private val appContext = context.applicationContext

    fun collect(seq: Long): Report {
        val uptimeSecs = (SystemClock.elapsedRealtime() / 1000L).coerceAtLeast(0L)
        val bootId = resolveBootId()
        val battery = readBatteryPercent()
        val memory = readMemoryPercent()
        val disk = readDiskStats()
        val net = readNetworkBytes()

        return Report(
            bootId = bootId,
            agentStartId = processStartId,
            seq = seq,
            collectedAt = Instant.now().toString(),
            uptimeSeconds = uptimeSecs,
            cpuPercent = null,
            memoryPercent = memory,
            diskPercent = disk?.percent,
            diskTotalBytes = disk?.totalBytes,
            diskUsedBytes = disk?.usedBytes,
            networkRxBytes = net?.first,
            networkTxBytes = net?.second,
            batteryPercent = battery,
            loadAvg1 = null,
        )
    }

    private fun resolveBootId(): String {
        val bootCount = runCatching {
            Settings.Global.getInt(appContext.contentResolver, Settings.Global.BOOT_COUNT, -1)
        }.getOrDefault(-1)
        if (bootCount >= 0) {
            return "android-boot-$bootCount"
        }
        val bootEpochMinute = ((System.currentTimeMillis() - SystemClock.elapsedRealtime()) / 60_000L)
            .coerceAtLeast(0L)
        return "android-boot-$bootEpochMinute"
    }

    private fun readBatteryPercent(): Double? {
        val bm = appContext.getSystemService(Context.BATTERY_SERVICE) as? BatteryManager
        val cap = bm?.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)
        if (cap != null && cap in 0..100) {
            return cap.toDouble()
        }
        val intent = appContext.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
        if (intent != null) {
            val level = intent.getIntExtra(BatteryManager.EXTRA_LEVEL, -1)
            val scale = intent.getIntExtra(BatteryManager.EXTRA_SCALE, -1)
            if (level >= 0 && scale > 0) {
                return ((level.toDouble() * 100.0) / scale.toDouble()).coerceIn(0.0, 100.0)
            }
        }
        return null
    }

    private fun readMemoryPercent(): Double? {
        val am = appContext.getSystemService(Context.ACTIVITY_SERVICE) as? ActivityManager ?: return null
        val info = ActivityManager.MemoryInfo()
        am.getMemoryInfo(info)
        if (info.totalMem <= 0L) return null
        val used = (info.totalMem - info.availMem).coerceAtLeast(0L)
        return ((used.toDouble() * 100.0) / info.totalMem.toDouble()).coerceIn(0.0, 100.0)
    }

    private data class DiskStats(val totalBytes: Long, val usedBytes: Long, val percent: Double)

    private fun readDiskStats(): DiskStats? = runCatching {
        val stat = StatFs(Environment.getDataDirectory().path)
        val total = stat.totalBytes
        val avail = stat.availableBytes
        if (total <= 0L) return@runCatching null
        val used = (total - avail).coerceAtLeast(0L)
        val pct = ((used.toDouble() * 100.0) / total.toDouble()).coerceIn(0.0, 100.0)
        DiskStats(totalBytes = total, usedBytes = used, percent = pct)
    }.getOrNull()

    private fun readNetworkBytes(): Pair<Long, Long>? {
        val rx = TrafficStats.getTotalRxBytes()
        val tx = TrafficStats.getTotalTxBytes()
        if (rx < 0L || tx < 0L ||
            rx == TrafficStats.UNSUPPORTED.toLong() ||
            tx == TrafficStats.UNSUPPORTED.toLong()
        ) {
            return null
        }
        return rx to tx
    }

    companion object {
        val processStartId: String = UUID.randomUUID().toString()
    }
}
