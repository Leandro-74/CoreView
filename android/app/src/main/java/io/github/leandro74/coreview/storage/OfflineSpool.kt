package io.github.leandro74.coreview.storage

import io.github.leandro74.coreview.net.ApiHttpException
import io.github.leandro74.coreview.protocol.Ack
import io.github.leandro74.coreview.protocol.CoreViewProtocol
import io.github.leandro74.coreview.protocol.Report
import java.io.File

data class FlushResult(
    val lastAck: Ack? = null,
    val flushedCount: Int = 0,
    val hasMore: Boolean = false,
    val error: Throwable? = null,
)

class OfflineSpool(
    private val spoolFile: File,
    private val maxBytes: Long = DEFAULT_MAX_BYTES,
    private val trimBytes: Long = DEFAULT_TRIM_BYTES,
    private val maxFlushPerTick: Int = DEFAULT_MAX_FLUSH_PER_TICK,
) {
    private val json = CoreViewProtocol.json
    private val lock = Any()

    fun append(report: Report) {
        synchronized(lock) {
            spoolFile.parentFile?.mkdirs()
            val line = json.encodeToString(Report.serializer(), report) + "\n"
            spoolFile.appendText(line, Charsets.UTF_8)
            if (spoolFile.length() > maxBytes) {
                val lines = spoolFile.readLines(Charsets.UTF_8)
                    .filter { it.isNotBlank() }
                    .toMutableList()
                var total = lines.sumOf { it.toByteArray(Charsets.UTF_8).size.toLong() + 1L }
                while (lines.isNotEmpty() && total > trimBytes) {
                    val dropped = lines.removeAt(0)
                    total -= dropped.toByteArray(Charsets.UTF_8).size.toLong() + 1L
                }
                rewriteLocked(lines)
            }
        }
    }

    fun pendingCount(): Int {
        synchronized(lock) {
            if (!spoolFile.exists()) return 0
            return spoolFile.readLines(Charsets.UTF_8).count { it.isNotBlank() }
        }
    }

    fun clear() {
        synchronized(lock) {
            spoolFile.delete()
        }
    }

    suspend fun flush(send: suspend (Report) -> Result<Ack>): FlushResult {
        val lines = synchronized(lock) {
            if (!spoolFile.exists()) return FlushResult()
            spoolFile.readLines(Charsets.UTF_8).filter { it.isNotBlank() }
        }
        if (lines.isEmpty()) {
            synchronized(lock) { spoolFile.delete() }
            return FlushResult()
        }

        var lastAck: Ack? = null
        var sent = 0
        for (idx in lines.indices) {
            if (sent >= maxFlushPerTick) {
                synchronized(lock) { rewriteLocked(lines.subList(idx, lines.size)) }
                return FlushResult(lastAck = lastAck, flushedCount = sent, hasMore = true)
            }
            val rep = runCatching {
                json.decodeFromString(Report.serializer(), lines[idx])
            }.getOrNull() ?: continue // drop corrupt line

            val result = send(rep)
            if (result.isSuccess) {
                lastAck = result.getOrNull()
                sent++
                continue
            }
            val err = result.exceptionOrNull()
            if (err is ApiHttpException && err.status == 400) {
                // Drop permanent 400 poison pill so subsequent reports flush.
                continue
            }
            synchronized(lock) { rewriteLocked(lines.subList(idx, lines.size)) }
            return FlushResult(
                lastAck = lastAck,
                flushedCount = sent,
                hasMore = true,
                error = err,
            )
        }
        synchronized(lock) { spoolFile.delete() }
        return FlushResult(lastAck = lastAck, flushedCount = sent, hasMore = false)
    }

    private fun rewriteLocked(lines: List<String>) {
        if (lines.isEmpty()) {
            spoolFile.delete()
            return
        }
        val parent = spoolFile.parentFile
        parent?.mkdirs()
        val tmp = File(parent, ".${spoolFile.name}.tmp")
        tmp.writeText(lines.joinToString("\n") + "\n", Charsets.UTF_8)
        if (!tmp.renameTo(spoolFile)) {
            spoolFile.writeText(lines.joinToString("\n") + "\n", Charsets.UTF_8)
            tmp.delete()
        }
    }

    companion object {
        const val DEFAULT_MAX_BYTES = 10L * 1024 * 1024
        const val DEFAULT_TRIM_BYTES = 8L * 1024 * 1024
        const val DEFAULT_MAX_FLUSH_PER_TICK = 50
    }
}
