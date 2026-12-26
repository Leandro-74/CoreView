package io.github.leandro74.coreview.service

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import io.github.leandro74.coreview.storage.AgentStateStore

class BootCompletedReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val action = intent.action ?: return
        if (action != Intent.ACTION_BOOT_COMPLETED && action != Intent.ACTION_MY_PACKAGE_REPLACED) {
            return
        }
        val store = AgentStateStore(context)
        if (store.loadEnrolledDevice() == null) {
            return
        }
        TelemetryWorker.schedulePeriodic(context)
        if (store.isFgsEnabled()) {
            runCatching { CoreViewForegroundService.start(context) }
        }
    }
}
