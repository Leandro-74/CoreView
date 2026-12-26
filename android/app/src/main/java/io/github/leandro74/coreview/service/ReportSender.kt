package io.github.leandro74.coreview.service

import android.content.Context
import io.github.leandro74.coreview.collector.AndroidMetricsCollector
import io.github.leandro74.coreview.net.ApiHttpException
import io.github.leandro74.coreview.net.CoreViewApiClient
import io.github.leandro74.coreview.storage.AgentStateStore
import io.github.leandro74.coreview.storage.OfflineSpool
import java.io.File
import java.time.Instant

sealed class SendOutcome {
    data object NotEnrolled : SendOutcome()
    data class Sent(val intervalSeconds: Int) : SendOutcome()
    data class Spooled(val reason: String, val permanent: Boolean = false) : SendOutcome()
}

class ReportSender(
    context: Context,
    private val api: CoreViewApiClient = CoreViewApiClient(),
) {
    private val appContext = context.applicationContext
    private val store = AgentStateStore(appContext)
    private val collector = AndroidMetricsCollector(appContext)
    private val spool = OfflineSpool(File(appContext.filesDir, "spool.jsonl"))

    fun pendingSpoolCount(): Int = spool.pendingCount()

    suspend fun sendOnce(): SendOutcome {
        val enrolled = store.loadEnrolledDevice() ?: return SendOutcome.NotEnrolled
        val seed = store.loadSeed() ?: run {
            store.recordSendError("Device identity key unavailable in Android Keystore")
            return SendOutcome.Spooled("Device identity key unavailable", permanent = true)
        }

        val seq = store.nextSeq()
        val rep = collector.collect(seq)

        val flush = spool.flush { buffered ->
            api.ingest(
                baseUrl = enrolled.serverUrl,
                allowPlaintextHttp = enrolled.allowPlaintextHttp,
                deviceId = enrolled.deviceId,
                seed = seed,
                report = buffered,
            )
        }

        if (flush.error != null) {
            spool.append(rep)
            val msg = flush.error.message ?: "ingest failed"
            store.recordSendError(msg)
            val perm = flush.error is ApiHttpException && flush.error.status == 401
            return SendOutcome.Spooled(msg, permanent = perm)
        }

        if (flush.hasMore) {
            // Preserve chronological FIFO order across capped flush batches.
            spool.append(rep)
            val interval = flush.lastAck?.intervalSeconds ?: store.diagnostics().serverIntervalSeconds
            store.recordSendSuccess(Instant.now().toString(), interval)
            return SendOutcome.Sent(interval)
        }

        val liveRes = api.ingest(
            baseUrl = enrolled.serverUrl,
            allowPlaintextHttp = enrolled.allowPlaintextHttp,
            deviceId = enrolled.deviceId,
            seed = seed,
            report = rep,
        )
        return liveRes.fold(
            onSuccess = { ack ->
                store.recordSendSuccess(Instant.now().toString(), ack.intervalSeconds)
                SendOutcome.Sent(ack.intervalSeconds)
            },
            onFailure = { err ->
                if (err !is ApiHttpException || err.status != 400) {
                    spool.append(rep)
                }
                val msg = err.message ?: "ingest failed"
                store.recordSendError(msg)
                val perm = err is ApiHttpException && err.status == 401
                SendOutcome.Spooled(msg, permanent = perm)
            },
        )
    }
}
