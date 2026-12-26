package io.github.leandro74.coreview

import io.github.leandro74.coreview.net.ApiHttpException
import io.github.leandro74.coreview.protocol.Ack
import io.github.leandro74.coreview.protocol.Report
import io.github.leandro74.coreview.storage.OfflineSpool
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import java.io.IOException

class OfflineSpoolTest {
    @get:Rule
    val tmp = TemporaryFolder()

    private fun sampleReport(seq: Long) = Report(
        bootId = "b1",
        agentStartId = "s1",
        seq = seq,
        collectedAt = "2026-12-26T12:00:00Z",
        uptimeSeconds = seq,
    )

    @Test
    fun fifoFlushAndDropPoisonPill400() = runTest {
        val file = File(tmp.root, "spool.jsonl")
        val spool = OfflineSpool(file, maxFlushPerTick = 50)
        spool.append(sampleReport(1))
        spool.append(sampleReport(2))
        spool.append(sampleReport(3))
        assertEquals(3, spool.pendingCount())

        val sentSeqs = mutableListOf<Long>()
        val res = spool.flush { rep ->
            if (rep.seq == 2L) {
                Result.failure(ApiHttpException(400, "invalid report"))
            } else {
                sentSeqs.add(rep.seq)
                Result.success(Ack(accepted = true, intervalSeconds = 1, serverTime = "2026-12-26T12:00:01Z"))
            }
        }
        assertEquals(listOf(1L, 3L), sentSeqs)
        assertEquals(2, res.flushedCount)
        assertFalse(res.hasMore)
        assertEquals(0, spool.pendingCount())
    }

    @Test
    fun stopsOnTransientErrorAndCapsPerTick() = runTest {
        val file = File(tmp.root, "spool.jsonl")
        val spool = OfflineSpool(file, maxFlushPerTick = 2)
        for (i in 1L..4L) {
            spool.append(sampleReport(i))
        }

        val first = spool.flush { _ ->
            Result.success(Ack(accepted = true, intervalSeconds = 1, serverTime = "2026-12-26T12:00:01Z"))
        }
        assertEquals(2, first.flushedCount)
        assertTrue(first.hasMore)
        assertEquals(2, spool.pendingCount())

        val second = spool.flush { rep ->
            if (rep.seq == 3L) Result.failure(IOException("offline"))
            else Result.success(Ack(accepted = true, intervalSeconds = 1, serverTime = "2026-12-26T12:00:01Z"))
        }
        assertEquals(0, second.flushedCount)
        assertTrue(second.hasMore)
        assertEquals(2, spool.pendingCount())
    }

    @Test
    fun trimsOldestReportsPastByteCap() {
        val file = File(tmp.root, "spool.jsonl")
        val spool = OfflineSpool(file, maxBytes = 400, trimBytes = 250)
        for (i in 1L..10L) {
            spool.append(sampleReport(i))
        }
        assertTrue(file.length() <= 400)
        assertTrue(spool.pendingCount() in 1..4)
    }
}
