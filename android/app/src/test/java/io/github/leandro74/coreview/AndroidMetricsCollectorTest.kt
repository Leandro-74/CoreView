package io.github.leandro74.coreview

import io.github.leandro74.coreview.collector.CpuFreqReading
import io.github.leandro74.coreview.collector.CpuTelemetryReader
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class AndroidMetricsCollectorTest {
    @Test
    fun procStatDeltaComputesBusyPercent() {
        var calls = 0
        val samples = listOf(
            "cpu  100 0 50 850 0 0 0 0 0 0\ncpu0 50 0 25 425\n",
            "cpu  130 0 70 900 0 0 0 0 0 0\ncpu0 65 0 35 450\n",
        )
        val pct = CpuTelemetryReader.readCpuPercent(
            readProcStat = { samples.getOrNull(calls++) },
            sleepMs = {},
            coreCount = 4,
            readCoreFreq = { null },
            readPoliciesFreq = { emptyList() },
        )
        assertNotNull(pct)
        // delta total = 100, delta idle = 50 => 50.0%
        assertEquals(50.0, pct!!, 0.01)
    }

    @Test
    fun cpuFreqFallbackNormalizesMinMaxAndSkipsOfflineCores() {
        val coreMap = mapOf(
            0 to CpuFreqReading(cur = 1500, max = 2000, min = 1000), // 50%
            1 to null,                                               // offline / denied
            2 to CpuFreqReading(cur = 2000, max = 2000, min = 1000), // 100%
        )
        val pct = CpuTelemetryReader.readCpuPercent(
            readProcStat = { null },
            sleepMs = {},
            coreCount = 3,
            readCoreFreq = { coreMap[it] },
            readPoliciesFreq = { emptyList() },
        )
        assertNotNull(pct)
        assertEquals(75.0, pct!!, 0.01)
    }

    @Test
    fun deniedProcStatAndCpuFreqReturnsNullHonestly() {
        val pct = CpuTelemetryReader.readCpuPercent(
            readProcStat = { null },
            sleepMs = {},
            coreCount = 8,
            readCoreFreq = { null },
            readPoliciesFreq = { emptyList() },
        )
        assertNull(pct)
    }

    @Test
    fun loadAvgParserHandlesValidAndInvalidInputs() {
        val v = CpuTelemetryReader.readLoadAvg1 { "1.42 0.95 0.71 2/412 1923\n" }
        assertNotNull(v)
        assertEquals(1.42, v!!, 0.001)

        assertNull(CpuTelemetryReader.readLoadAvg1 { null })
        assertNull(CpuTelemetryReader.readLoadAvg1 { "" })
        assertNull(CpuTelemetryReader.readLoadAvg1 { "-0.5 0.1 0.1" })
        assertNull(CpuTelemetryReader.readLoadAvg1 { "NaN 0.1 0.1" })
    }
}
