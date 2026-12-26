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
import java.io.File
import java.time.Instant
import java.util.UUID

internal data class ProcStatSample(
    val total: Long,
    val idleAll: Long,
)

internal data class CpuFreqReading(
    val cur: Long,
    val max: Long,
    val min: Long? = null,
)

internal object CpuTelemetryReader {
    private val whitespace = Regex("\\s+")

    fun parseProcStatCpuLine(content: String): ProcStatSample? {
        val cpuLine = content.lineSequence()
            .map { it.trim() }
            .firstOrNull { it.startsWith("cpu ") || it.startsWith("cpu\t") }
            ?: return null
        val parts = cpuLine.split(whitespace)
        if (parts.size < 5) return null
        val nums = parts.drop(1).take(8).mapNotNull { it.toLongOrNull() }
        if (nums.size < 4 || nums.any { it < 0L }) return null
        val total = nums.sum()
        if (total <= 0L) return null
        val idle = nums[3]
        val iowait = nums.getOrElse(4) { 0L }
        return ProcStatSample(total = total, idleAll = idle + iowait)
    }

    fun computeProcStatBusyPercent(first: ProcStatSample, second: ProcStatSample): Double? {
        val dTotal = second.total - first.total
        if (dTotal <= 0L) return null
        val dIdle = (second.idleAll - first.idleAll).coerceAtLeast(0L)
        val busy = (dTotal - dIdle).coerceAtLeast(0L)
        return ((busy.toDouble() * 100.0) / dTotal.toDouble()).coerceIn(0.0, 100.0)
    }

    fun computeFreqPercent(reading: CpuFreqReading): Double? {
        if (reading.max <= 0L || reading.cur < 0L) return null
        val min = reading.min
        val pct = if (min != null && min > 0L && reading.max > min && reading.cur >= min) {
            ((reading.cur - min).toDouble() / (reading.max - min).toDouble()) * 100.0
        } else {
            (reading.cur.toDouble() / reading.max.toDouble()) * 100.0
        }
        return pct.coerceIn(0.0, 100.0)
    }

    fun readCpuPercent(
        readProcStat: () -> String? = { readTextOrNull("/proc/stat") },
        sleepMs: (Long) -> Unit = { Thread.sleep(it) },
        coreCount: Int = Runtime.getRuntime().availableProcessors(),
        readCoreFreq: (Int) -> CpuFreqReading? = ::readSysCoreFreq,
        readPoliciesFreq: () -> List<CpuFreqReading> = ::readSysPolicyFreqs,
    ): Double? {
        val first = readProcStat()?.let(::parseProcStatCpuLine)
        if (first != null) {
            runCatching { sleepMs(250L) }
            val second = readProcStat()?.let(::parseProcStatCpuLine)
            if (second != null) {
                computeProcStatBusyPercent(first, second)?.let { return it }
            }
        }

        val perCore = (0 until coreCount.coerceAtLeast(1))
            .mapNotNull { idx -> readCoreFreq(idx)?.let(::computeFreqPercent) }
        if (perCore.isNotEmpty()) {
            return (perCore.sum() / perCore.size).coerceIn(0.0, 100.0)
        }

        val policies = readPoliciesFreq().mapNotNull(::computeFreqPercent)
        if (policies.isNotEmpty()) {
            return (policies.sum() / policies.size).coerceIn(0.0, 100.0)
        }
        return null
    }

    fun parseLoadAvg1(content: String): Double? {
        val token = content.trim().split(whitespace).firstOrNull() ?: return null
        val value = token.toDoubleOrNull() ?: return null
        if (!value.isFinite() || value < 0.0) return null
        return value
    }

    fun readLoadAvg1(readLoadAvg: () -> String? = { readTextOrNull("/proc/loadavg") }): Double? =
        readLoadAvg()?.let(::parseLoadAvg1)

    private fun readTextOrNull(path: String): String? =
        runCatching { File(path).readText() }.getOrNull()

    private fun readLongOrNull(path: String): Long? =
        readTextOrNull(path)?.trim()?.toLongOrNull()

    private fun readFreqDir(dir: String): CpuFreqReading? {
        val cur = readLongOrNull("$dir/scaling_cur_freq") ?: return null
        val max = readLongOrNull("$dir/cpuinfo_max_freq")
            ?: readLongOrNull("$dir/scaling_max_freq")
            ?: return null
        val min = readLongOrNull("$dir/cpuinfo_min_freq")
            ?: readLongOrNull("$dir/scaling_min_freq")
        return CpuFreqReading(cur = cur, max = max, min = min)
    }

    private fun readSysCoreFreq(core: Int): CpuFreqReading? {
        val online = readTextOrNull("/sys/devices/system/cpu/cpu$core/online")?.trim()
        if (online == "0") return null
        return readFreqDir("/sys/devices/system/cpu/cpu$core/cpufreq")
    }

    private fun readSysPolicyFreqs(): List<CpuFreqReading> {
        val base = File("/sys/devices/system/cpu/cpufreq")
        val children = runCatching {
            base.listFiles { f -> f.isDirectory && f.name.startsWith("policy") }
        }.getOrNull() ?: return emptyList()
        return children.sortedBy { it.name }.mapNotNull { readFreqDir(it.absolutePath) }
    }
}

class AndroidMetricsCollector(private val context: Context) {
    private val appContext = context.applicationContext

    fun collect(seq: Long): Report {
        val uptimeSecs = (SystemClock.elapsedRealtime() / 1000L).coerceAtLeast(0L)
        val bootId = resolveBootId()
        val cpu = CpuTelemetryReader.readCpuPercent()
        val load1 = CpuTelemetryReader.readLoadAvg1()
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
            cpuPercent = cpu,
            memoryPercent = memory,
            diskPercent = disk?.percent,
            diskTotalBytes = disk?.totalBytes,
            diskUsedBytes = disk?.usedBytes,
            networkRxBytes = net?.first,
            networkTxBytes = net?.second,
            batteryPercent = battery,
            loadAvg1 = load1,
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
