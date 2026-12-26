package io.github.leandro74.coreview.ui

import android.app.Application
import android.os.Build
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import io.github.leandro74.coreview.R
import io.github.leandro74.coreview.net.ApiHttpException
import io.github.leandro74.coreview.net.CoreViewApiClient
import io.github.leandro74.coreview.net.DeviceStateView
import io.github.leandro74.coreview.net.IncidentView
import io.github.leandro74.coreview.net.ReportView
import io.github.leandro74.coreview.net.TimelineEventView
import io.github.leandro74.coreview.net.UrlValidator
import io.github.leandro74.coreview.protocol.CoreViewProtocol
import io.github.leandro74.coreview.service.CoreViewForegroundService
import io.github.leandro74.coreview.service.ReportSender
import io.github.leandro74.coreview.service.SendOutcome
import io.github.leandro74.coreview.service.TelemetryWorker
import io.github.leandro74.coreview.storage.AgentDiagnostics
import io.github.leandro74.coreview.storage.AgentStateStore
import io.github.leandro74.coreview.storage.EnrolledDevice
import io.github.leandro74.coreview.storage.OfflineSpool
import io.github.leandro74.coreview.storage.SavedViewerSession
import io.github.leandro74.coreview.ui.theme.ThemeMode
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import java.io.File
import java.time.Instant
import java.time.temporal.ChronoUnit

enum class AppTab { FLEET, INCIDENTS, LOCAL_AGENT, PREFERENCES }

data class CoreViewUiState(
    val booting: Boolean = true,
    val setupLocalOnly: Boolean = false,
    val activeTab: AppTab = AppTab.FLEET,
    val themeMode: ThemeMode = ThemeMode.SYSTEM,
    val session: SavedViewerSession? = null,
    val authLoading: Boolean = false,
    val authError: String? = null,
    val devices: List<DeviceStateView> = emptyList(),
    val selectedDeviceId: String? = null,
    val selectedDevice: DeviceStateView? = null,
    val reports: List<ReportView> = emptyList(),
    val reportsWindow: String = "15m",
    val timeline: List<TimelineEventView> = emptyList(),
    val incidents: List<IncidentView> = emptyList(),
    val incidentFilter: String = "all",
    val intervalSeconds: Int = 1,
    val firingCount: Int = 0,
    val enrolledDevice: EnrolledDevice? = null,
    val agentDiagnostics: AgentDiagnostics = AgentDiagnostics(false, 60, null, null, 0),
    val pendingSpoolCount: Int = 0,
    val enrollLoading: Boolean = false,
    val enrollMessage: String? = null,
    val enrollError: String? = null,
    val toastMessage: String? = null,
)

class MainViewModel(application: Application) : AndroidViewModel(application) {
    private val appContext = application.applicationContext
    private val store = AgentStateStore(appContext)
    private val api = CoreViewApiClient()
    private val spool = OfflineSpool(File(appContext.filesDir, "spool.jsonl"))
    private val sender = ReportSender(appContext, api)

    private val _state = MutableStateFlow(CoreViewUiState())
    val state: StateFlow<CoreViewUiState> = _state.asStateFlow()

    private var pollJob: Job? = null
    private var foregroundVisible = false

    init {
        boot()
    }

    private fun boot() {
        viewModelScope.launch {
            refreshLocalAgentState()
            val saved = store.loadViewerSession()
            val token = store.loadViewerToken()
            var validSession: SavedViewerSession? = null
            if (saved != null && !token.isNullOrBlank()) {
                val meRes = api.me(saved.serverUrl, saved.allowPlaintextHttp, token)
                val err = meRes.exceptionOrNull()
                if (meRes.isSuccess || (err !is ApiHttpException) || (err.status != 401 && err.status != 403)) {
                    validSession = saved
                } else {
                    store.clearViewerSession()
                }
            }
            _state.update { it.copy(booting = false, session = validSession) }
            if (validSession != null) {
                refreshViewerData()
                if (foregroundVisible) startPolling()
            }
        }
    }

    fun setForegroundVisible(visible: Boolean) {
        foregroundVisible = visible
        if (visible && _state.value.session != null) {
            startPolling()
        } else {
            pollJob?.cancel()
            pollJob = null
        }
    }

    private fun startPolling() {
        if (pollJob?.isActive == true) return
        pollJob = viewModelScope.launch {
            while (isActive) {
                refreshViewerData()
                val sec = _state.value.intervalSeconds.coerceIn(1, 3600)
                delay(sec * 1000L)
            }
        }
    }

    fun setTab(tab: AppTab) {
        _state.update { it.copy(activeTab = tab, selectedDeviceId = null, selectedDevice = null) }
        if (tab == AppTab.LOCAL_AGENT) {
            refreshLocalAgentState()
        } else if (_state.value.session != null) {
            viewModelScope.launch { refreshViewerData() }
        }
    }

    fun setSetupLocalOnly(enabled: Boolean) {
        _state.update { it.copy(setupLocalOnly = enabled) }
        if (enabled) refreshLocalAgentState()
    }

    fun setThemeMode(mode: ThemeMode) {
        _state.update { it.copy(themeMode = mode) }
    }

    fun clearToast() {
        _state.update { it.copy(toastMessage = null) }
    }

    fun loginViewer(serverUrl: String, allowPlaintextHttp: Boolean, username: String, password: String) {
        viewModelScope.launch {
            _state.update { it.copy(authLoading = true, authError = null) }
            val cleanRes = UrlValidator.validateServerUrl(serverUrl, allowPlaintextHttp)
            if (cleanRes.isFailure) {
                _state.update {
                    it.copy(
                        authLoading = false,
                        authError = cleanRes.exceptionOrNull()?.message ?: appContext.getString(R.string.err_invalid_server_url),
                    )
                }
                return@launch
            }
            val cleanUrl = cleanRes.getOrThrow()
            val res = api.loginViewer(cleanUrl, allowPlaintextHttp, username.trim(), password)
            res.fold(
                onSuccess = { login ->
                    store.saveViewerSession(
                        serverUrl = cleanUrl,
                        allowPlaintextHttp = allowPlaintextHttp,
                        username = login.username,
                        expiresAt = login.expiresAt,
                        token = login.token,
                    )
                    val saved = store.loadViewerSession()
                    _state.update {
                        it.copy(
                            authLoading = false,
                            authError = null,
                            setupLocalOnly = false,
                            session = saved,
                            activeTab = AppTab.FLEET,
                        )
                    }
                    refreshViewerData()
                    if (foregroundVisible) startPolling()
                },
                onFailure = { err ->
                    _state.update {
                        it.copy(authLoading = false, authError = err.message ?: appContext.getString(R.string.err_sign_in_failed))
                    }
                },
            )
        }
    }

    fun logoutViewer() {
        pollJob?.cancel()
        pollJob = null
        viewModelScope.launch {
            val sess = _state.value.session
            val tok = store.loadViewerToken()
            if (sess != null && !tok.isNullOrBlank()) {
                api.logoutViewer(sess.serverUrl, sess.allowPlaintextHttp, tok)
            }
            store.clearViewerSession()
            _state.update {
                it.copy(
                    session = null,
                    devices = emptyList(),
                    selectedDeviceId = null,
                    selectedDevice = null,
                    reports = emptyList(),
                    timeline = emptyList(),
                    incidents = emptyList(),
                    firingCount = 0,
                )
            }
        }
    }

    fun selectDevice(deviceId: String?) {
        _state.update {
            it.copy(
                selectedDeviceId = deviceId,
                selectedDevice = null,
                reports = emptyList(),
                timeline = emptyList(),
            )
        }
        if (deviceId != null) {
            viewModelScope.launch { refreshViewerData() }
        }
    }

    fun setReportsWindow(window: String) {
        _state.update { it.copy(reportsWindow = window, reports = emptyList()) }
        viewModelScope.launch { refreshViewerData() }
    }

    fun setIncidentFilter(filter: String) {
        _state.update { it.copy(incidentFilter = filter) }
        viewModelScope.launch { refreshViewerData() }
    }

    fun refreshNow() {
        viewModelScope.launch { refreshViewerData() }
    }

    private suspend fun refreshViewerData() {
        val sess = _state.value.session ?: return
        val tok = store.loadViewerToken() ?: return
        val base = sess.serverUrl
        val allowHttp = sess.allowPlaintextHttp

        val cfgRes = api.viewerConfig(base, allowHttp, tok)
        if (handleAuthFailure(cfgRes.exceptionOrNull())) return
        val interval = cfgRes.getOrNull()?.reportIntervalSeconds ?: _state.value.intervalSeconds

        val devRes = api.listDevices(base, allowHttp, tok)
        if (handleAuthFailure(devRes.exceptionOrNull())) return
        val devices = devRes.getOrNull() ?: _state.value.devices

        val firingRes = api.listIncidents(base, allowHttp, tok, state = "firing", limit = 200)
        val firingCount = firingRes.getOrNull()?.count { it.ackedAt == null } ?: _state.value.firingCount

        val selectedId = _state.value.selectedDeviceId
        var detail: DeviceStateView? = _state.value.selectedDevice
        var reports = _state.value.reports
        var timeline = _state.value.timeline
        if (selectedId != null) {
            val dRes = api.getDevice(base, allowHttp, tok, selectedId)
            if (handleAuthFailure(dRes.exceptionOrNull())) return
            detail = dRes.getOrNull() ?: detail

            val since = windowSinceIso(_state.value.reportsWindow)
            val rRes = api.getDeviceReports(base, allowHttp, tok, selectedId, since = since, order = "desc", limit = 300)
            if (rRes.isSuccess) {
                reports = rRes.getOrNull()?.reversed().orEmpty()
            }
            val tRes = api.getDeviceTimeline(base, allowHttp, tok, selectedId, order = "desc", limit = 50)
            if (tRes.isSuccess) {
                timeline = tRes.getOrNull()?.reversed().orEmpty()
            }
        }

        val incidents = if (_state.value.activeTab == AppTab.INCIDENTS) {
            val filter = _state.value.incidentFilter.takeIf { it != "all" }
            api.listIncidents(base, allowHttp, tok, state = filter, limit = 200).getOrNull()
                ?: _state.value.incidents
        } else {
            _state.value.incidents
        }

        _state.update {
            it.copy(
                devices = devices,
                selectedDevice = detail,
                reports = reports,
                timeline = timeline,
                incidents = incidents,
                intervalSeconds = interval,
                firingCount = firingCount,
            )
        }
    }

    private fun handleAuthFailure(err: Throwable?): Boolean {
        if (err is ApiHttpException && err.status == 401) {
            pollJob?.cancel()
            pollJob = null
            store.clearViewerSession()
            _state.update {
                it.copy(
                    session = null,
                    authError = appContext.getString(R.string.err_session_expired),
                )
            }
            return true
        }
        return false
    }

    private fun windowSinceIso(win: String): String {
        val minutes = when (win) {
            "15m" -> 15L
            "1h" -> 60L
            "6h" -> 360L
            "24h" -> 1440L
            else -> 15L
        }
        return Instant.now().minus(minutes, ChronoUnit.MINUTES).toString()
    }

    fun refreshLocalAgentState() {
        _state.update {
            it.copy(
                enrolledDevice = store.loadEnrolledDevice(),
                agentDiagnostics = store.diagnostics(),
                pendingSpoolCount = spool.pendingCount(),
            )
        }
    }

    fun enrollDevice(serverUrl: String, allowPlaintextHttp: Boolean, code: String, deviceName: String) {
        viewModelScope.launch {
            _state.update { it.copy(enrollLoading = true, enrollError = null, enrollMessage = null) }
            val cleanRes = UrlValidator.validateServerUrl(serverUrl, allowPlaintextHttp)
            if (cleanRes.isFailure) {
                _state.update {
                    it.copy(
                        enrollLoading = false,
                        enrollError = cleanRes.exceptionOrNull()?.message ?: appContext.getString(R.string.err_invalid_server_url),
                    )
                }
                return@launch
            }
            val cleanUrl = cleanRes.getOrThrow()
            val trimmedCode = code.trim()
            if (trimmedCode.isEmpty()) {
                _state.update { it.copy(enrollLoading = false, enrollError = appContext.getString(R.string.err_pairing_code_required)) }
                return@launch
            }
            val finalName = deviceName.trim().ifEmpty {
                "${Build.MANUFACTURER} ${Build.MODEL}".trim().ifEmpty { "android-device" }
            }

            val seed = CoreViewProtocol.generateSeed()
            val deviceClass = if (store.diagnostics().fgsEnabled) {
                "android_fgs"
            } else {
                "android_economical"
            }
            val res = api.enroll(cleanUrl, allowPlaintextHttp, trimmedCode, finalName, seed, deviceClass)
            res.fold(
                onSuccess = { resp ->
                    store.saveEnrollment(
                        deviceId = resp.deviceId,
                        fingerprint = resp.fingerprint,
                        serverUrl = cleanUrl,
                        allowPlaintextHttp = allowPlaintextHttp,
                        deviceName = finalName,
                        seed = seed,
                        intervalSeconds = resp.intervalSeconds,
                    )
                    TelemetryWorker.schedulePeriodic(appContext)
                    TelemetryWorker.triggerImmediate(appContext)
                    refreshLocalAgentState()
                    _state.update {
                        it.copy(
                            enrollLoading = false,
                            enrollMessage = appContext.getString(R.string.msg_enrolled_as, finalName),
                            toastMessage = appContext.getString(R.string.msg_enrolled_toast),
                        )
                    }
                },
                onFailure = { err ->
                    _state.update {
                        it.copy(enrollLoading = false, enrollError = err.message ?: appContext.getString(R.string.err_enroll_failed))
                    }
                },
            )
        }
    }

    fun setForegroundServiceEnabled(enabled: Boolean) {
        store.setFgsEnabled(enabled)
        if (enabled && store.loadEnrolledDevice() != null) {
            runCatching { CoreViewForegroundService.start(appContext) }
                .onFailure { err ->
                    store.setFgsEnabled(false)
                    _state.update { it.copy(toastMessage = err.message ?: appContext.getString(R.string.err_fgs_start)) }
                }
        } else {
            CoreViewForegroundService.stop(appContext)
        }
        refreshLocalAgentState()
    }

    fun reportNow() {
        viewModelScope.launch(Dispatchers.IO) {
            val outcome = sender.sendOnce()
            val msg = when (outcome) {
                SendOutcome.NotEnrolled -> appContext.getString(R.string.msg_not_enrolled)
                is SendOutcome.Sent -> appContext.getString(R.string.msg_report_sent, outcome.intervalSeconds)
                is SendOutcome.Spooled -> appContext.getString(R.string.msg_report_spooled, outcome.reason)
            }
            refreshLocalAgentState()
            _state.update { it.copy(toastMessage = msg) }
        }
    }

    fun resetLocalEnrollment() {
        CoreViewForegroundService.stop(appContext)
        TelemetryWorker.cancelPeriodic(appContext)
        store.setFgsEnabled(false)
        store.clearEnrollment()
        spool.clear()
        refreshLocalAgentState()
        _state.update { it.copy(toastMessage = appContext.getString(R.string.msg_enrollment_cleared)) }
    }
}
