package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"coreview/internal/protocol"
	"coreview/internal/store"
)

func authDo(t *testing.T, ts *httptest.Server, method, path string, body []byte, cookies []*http.Cookie, headers map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, ts.URL+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func readClose(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func sessionCookie(t *testing.T, resp *http.Response) *http.Cookie {
	t.Helper()
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookieName {
			return c
		}
	}
	t.Fatal("session cookie missing")
	return nil
}

func setupPayload(username, password string) []byte {
	b, _ := json.Marshal(map[string]string{
		"username":    username,
		"password":    password,
		"admin_token": testAdminToken,
	})
	return b
}

func TestAuthSetupLoginMeLogout(t *testing.T) {
	now := time.Now().UTC()
	_, ts, st := setupWithClock(t, func() time.Time { return now })

	resp := authDo(t, ts, http.MethodGet, "/api/v1/auth/me", nil, nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me without creds = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()

	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("Operator", "short"), nil, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("weak password setup = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()

	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("Operator", "CoreView-Pass1!"), nil, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup = %d, want 201", resp.StatusCode)
	}
	cookie := sessionCookie(t, resp)
	if !cookie.HttpOnly {
		t.Fatal("session cookie not HttpOnly")
	}
	resp.Body.Close()

	user, err := st.GetUserByUsername("operator")
	if err != nil || !strings.HasPrefix(user.PasswordHash, "$argon2id$") ||
		strings.Contains(user.PasswordHash, "CoreView-Pass") {
		t.Fatalf("stored hash = %+v, %v", user, err)
	}

	resp = authDo(t, ts, http.MethodGet, "/api/v1/auth/me", nil, []*http.Cookie{cookie}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("me with cookie = %d", resp.StatusCode)
	}
	var me map[string]any
	_ = json.Unmarshal([]byte(readClose(t, resp)), &me)
	if me["username"] != "operator" || me["via"] != "session" {
		t.Fatalf("me = %v", me)
	}

	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("other", "CoreView-Pass2!"), nil, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second setup = %d, want 409", resp.StatusCode)
	}
	resp.Body.Close()

	// Logout without the CSRF header: 403, and the session survives.
	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/logout", nil, []*http.Cookie{cookie}, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("logout without CSRF header = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()
	resp = authDo(t, ts, http.MethodGet, "/api/v1/auth/me", nil, []*http.Cookie{cookie}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("me after rejected logout = %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()

	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/logout", nil, []*http.Cookie{cookie},
		map[string]string{"X-CoreView-Request": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logout = %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = authDo(t, ts, http.MethodGet, "/api/v1/auth/me", nil, []*http.Cookie{cookie}, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me after logout = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAuthLoginGenericErrorsAndThrottling(t *testing.T) {
	now := time.Now().UTC()
	_, ts, _ := setupWithClock(t, func() time.Time { return now })
	resp := authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("victim", "CoreView-Pass1!"), nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup = %d", resp.StatusCode)
	}
	login := func(username, password string) *http.Response {
		body, _ := json.Marshal(map[string]string{"username": username, "password": password})
		return authDo(t, ts, http.MethodPost, "/api/v1/auth/login", body, nil, nil)
	}
	wrong := login("victim", "wrong-password-value")
	wrongBody := readClose(t, wrong)
	if wrong.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password = %d, want 401", wrong.StatusCode)
	}
	unknown := login("ghost", "wrong-password-value")
	unknownBody := readClose(t, unknown)
	if unknown.StatusCode != http.StatusUnauthorized || unknownBody != wrongBody {
		t.Fatalf("unknown user differs: status=%d body=%q vs wrong=%q", unknown.StatusCode, unknownBody, wrongBody)
	}
	// Four more failures reach the per-user limit (5/min incl. above),
	// then even the correct password is throttled inside the window.
	for i := 0; i < 4; i++ {
		r := login("victim", "wrong-password-value")
		r.Body.Close()
	}
	r := login("victim", "CoreView-Pass1!")
	body := readClose(t, r)
	if r.StatusCode != http.StatusTooManyRequests || !strings.Contains(body, "rate limited") {
		t.Fatalf("throttled login status=%d body=%q, want 429", r.StatusCode, body)
	}
}

func TestAuthSessionExpiryIdleAndAbsolute(t *testing.T) {
	now := time.Now().UTC()
	_, ts, _ := setupWithClock(t, func() time.Time { return now })
	resp := authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("operator", "CoreView-Pass1!"), nil, nil)
	cookie := sessionCookie(t, resp)
	resp.Body.Close()

	me401 := func() bool {
		r := authDo(t, ts, http.MethodGet, "/api/v1/auth/me", nil, []*http.Cookie{cookie}, nil)
		r.Body.Close()
		return r.StatusCode == http.StatusUnauthorized
	}
	// Idle expiry: 25 h without a request exceeds the 24 h idle TTL.
	now = now.Add(25 * time.Hour)
	if !me401() {
		t.Fatal("session survived idle expiry")
	}
	// Fresh login, then keep it alive past idle with 12 h touches
	// until the 7-day absolute expiry cuts it.
	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/login",
		[]byte(`{"username":"operator","password":"CoreView-Pass1!"}`), nil, nil)
	cookie = sessionCookie(t, resp)
	resp.Body.Close()
	for i := 0; i < 13; i++ {
		now = now.Add(12 * time.Hour)
		if me401() {
			t.Fatalf("session died early at touch %d (absolute 7d not reached)", i)
		}
	}
	now = now.Add(12 * time.Hour)
	if !me401() {
		t.Fatal("session survived absolute expiry")
	}
}

func TestAuthPasswordRotationAndCSRF(t *testing.T) {
	now := time.Now().UTC()
	_, ts, st := setupWithClock(t, func() time.Time { return now })
	resp := authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("operator", "CoreView-Pass1!"), nil, nil)
	cookieA := sessionCookie(t, resp)
	resp.Body.Close()

	devID, _, _ := enrollAgent(t, ts, createCode(t, ts), "srv")
	inc, err := st.CreateIncident(store.Incident{
		Fingerprint: "r|" + devID, RuleName: "r", DeviceID: devID, Dimension: "contact",
		Severity: store.SeverityCritical, State: store.IncidentFiring, FirstSeenAt: now})
	if err != nil {
		t.Fatal(err)
	}
	// Cookie-authenticated mutation without the CSRF header: 403.
	resp = authDo(t, ts, http.MethodPost, "/api/v1/incidents/"+inc.ID+"/ack", nil,
		[]*http.Cookie{cookieA}, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("ack without CSRF header = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()
	resp = authDo(t, ts, http.MethodPost, "/api/v1/incidents/"+inc.ID+"/ack", nil,
		[]*http.Cookie{cookieA}, map[string]string{"X-CoreView-Request": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ack with CSRF header = %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()

	// Password change without the CSRF header: 403 before any
	// credential check, even with the correct current password.
	{
		body, _ := json.Marshal(map[string]string{
			"current_password": "CoreView-Pass1!",
			"new_password":     "CoreView-Pass2!"})
		resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/password", body,
			[]*http.Cookie{cookieA}, nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("password change without CSRF header = %d, want 403", resp.StatusCode)
		}
		resp.Body.Close()
	}

	change := func(current, next string) *http.Response {
		body, _ := json.Marshal(map[string]string{
			"current_password": current, "new_password": next})
		return authDo(t, ts, http.MethodPost, "/api/v1/auth/password", body,
			[]*http.Cookie{cookieA}, map[string]string{"X-CoreView-Request": "1"})
	}
	resp = change("wrong-current-value", "CoreView-Pass2!")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("password change wrong current = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()
	resp = change("CoreView-Pass1!", "CoreView-Pass2!")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("password change = %d", resp.StatusCode)
	}
	cookieB := sessionCookie(t, resp)
	resp.Body.Close()
	if cookieB.Value == cookieA.Value {
		t.Fatal("session token not rotated on password change")
	}
	resp = authDo(t, ts, http.MethodGet, "/api/v1/auth/me", nil, []*http.Cookie{cookieA}, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old session after rotation = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()
	resp = authDo(t, ts, http.MethodGet, "/api/v1/auth/me", nil, []*http.Cookie{cookieB}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new session after rotation = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAuthAgentsUnaffected(t *testing.T) {
	now := time.Now().UTC()
	_, ts, _ := setupWithClock(t, func() time.Time { return now })
	resp := authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("operator", "CoreView-Pass1!"), nil, nil)
	resp.Body.Close()

	deviceID, priv, _ := enrollAgent(t, ts, createCode(t, ts), "agentdev")
	rep := protocol.Report{BootID: "b", AgentStartID: "s", Seq: 1, CollectedAt: now, UptimeSecs: 10}
	iresp := ingest(t, ts, deviceID, priv, rep)
	if iresp.StatusCode != http.StatusOK {
		t.Fatalf("agent ingest with dashboard account present = %d", iresp.StatusCode)
	}
	iresp.Body.Close()
	// Bearer still governs admin device routes for scripts.
	var list []deviceStateView
	if status := getJSON(t, ts, "/api/v1/devices", &list); status != http.StatusOK || len(list) != 1 {
		t.Fatalf("bearer read API status=%d list=%+v", status, list)
	}
}

func TestAuthStatus(t *testing.T) {
	now := time.Now().UTC()
	_, ts, _ := setupWithClock(t, func() time.Time { return now })

	resp := authDo(t, ts, http.MethodGet, "/api/v1/auth/status", nil, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status before setup = %d, want 200", resp.StatusCode)
	}
	var body map[string]bool
	_ = json.Unmarshal([]byte(readClose(t, resp)), &body)
	if !body["setup_required"] {
		t.Fatalf("setup_required before setup = %+v, want true", body)
	}

	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("operator", "CoreView-Pass1!"), nil, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup = %d, want 201", resp.StatusCode)
	}
	cookie := sessionCookie(t, resp)
	resp.Body.Close()

	for _, cookies := range [][]*http.Cookie{nil, {cookie}} {
		resp = authDo(t, ts, http.MethodGet, "/api/v1/auth/status", nil, cookies, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status after setup = %d, want 200", resp.StatusCode)
		}
		var after map[string]bool
		_ = json.Unmarshal([]byte(readClose(t, resp)), &after)
		if after["setup_required"] {
			t.Fatalf("setup_required after setup = %+v, want false", after)
		}
	}
}

func TestPasswordPolicy(t *testing.T) {
	tooLong := "Aa1!" + strings.Repeat("a", 253)
	cases := []struct {
		pw   string
		want bool
	}{
		{"Aa1!567", false},        // 7 chars
		{"Aa1!5678", true},        // exact 8 chars with all classes
		{"aa1!5678", false},       // missing uppercase
		{"AA1!5678", false},       // missing lowercase
		{"Aa!bcdef", false},       // missing digit
		{"Aa1bcdef", false},       // missing special char
		{"CoreView1+", true},      // symbol char (+)
		{"Árvore1!", true},        // unicode uppercase
		{tooLong, false},          // > 256 runes
	}
	for _, tc := range cases {
		if got := validPassword(tc.pw); got != tc.want {
			t.Errorf("validPassword(%q) = %v, want %v", tc.pw, got, tc.want)
		}
	}
}

func TestPasswordChangeRateLimit(t *testing.T) {
	now := time.Now().UTC()
	_, ts, _ := setupWithClock(t, func() time.Time { return now })
	resp := authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("operator", "CoreView-Pass1!"), nil, nil)
	cookie := sessionCookie(t, resp)
	resp.Body.Close()

	for i := 0; i < loginUserLimit; i++ {
		body, _ := json.Marshal(map[string]string{
			"current_password": "wrong-password-1!",
			"new_password":     "CoreView-Pass2!",
		})
		r := authDo(t, ts, http.MethodPost, "/api/v1/auth/password", body,
			[]*http.Cookie{cookie}, map[string]string{"X-CoreView-Request": "1"})
		r.Body.Close()
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i, r.StatusCode)
		}
	}
	body, _ := json.Marshal(map[string]string{
		"current_password": "CoreView-Pass1!",
		"new_password":     "CoreView-Pass2!",
	})
	r := authDo(t, ts, http.MethodPost, "/api/v1/auth/password", body,
		[]*http.Cookie{cookie}, map[string]string{"X-CoreView-Request": "1"})
	r.Body.Close()
	if r.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("throttled password change = %d, want 429", r.StatusCode)
	}
}

func TestViewerLoginScopeAndReadOnlyBoundary(t *testing.T) {
	now := time.Now().UTC()
	_, ts, st := setupWithClock(t, func() time.Time { return now })

	resp := authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("operator", "CoreView-Pass1!"), nil, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup = %d", resp.StatusCode)
	}
	adminCookie := sessionCookie(t, resp)
	resp.Body.Close()

	// Invalid scope rejected with 400.
	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/login",
		[]byte(`{"username":"operator","password":"CoreView-Pass1!","scope":"superadmin"}`), nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid scope = %d, want 400", resp.StatusCode)
	}

	// Admin login omits token, sets HttpOnly cookie, and returns scope=admin.
	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/login",
		[]byte(`{"username":"operator","password":"CoreView-Pass1!"}`), nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin login = %d", resp.StatusCode)
	}
	_ = sessionCookie(t, resp)
	var adminBody map[string]any
	_ = json.Unmarshal([]byte(readClose(t, resp)), &adminBody)
	if adminBody["scope"] != store.SessionScopeAdmin || adminBody["token"] != nil {
		t.Fatalf("admin login body = %+v", adminBody)
	}

	// Viewer login returns opaque bearer token and sets no cookie.
	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/login",
		[]byte(`{"username":"operator","password":"CoreView-Pass1!","scope":"viewer"}`), nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer login = %d", resp.StatusCode)
	}
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookieName {
			t.Fatalf("viewer login must not set cookie %s", sessionCookieName)
		}
	}
	var viewerBody map[string]any
	_ = json.Unmarshal([]byte(readClose(t, resp)), &viewerBody)
	token, _ := viewerBody["token"].(string)
	if viewerBody["scope"] != store.SessionScopeViewer || viewerBody["via"] != "session" || token == "" || viewerBody["expires_at"] == nil {
		t.Fatalf("viewer login body = %+v", viewerBody)
	}

	// Admin cookie value must NOT work as a Bearer token.
	resp = authDo(t, ts, http.MethodGet, "/api/v1/devices", nil, nil,
		map[string]string{"Authorization": "Bearer " + adminCookie.Value})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("admin cookie used as bearer = %d, want 401", resp.StatusCode)
	}

	// Seed a device and incident to verify read endpoints with viewer bearer.
	devID, _, _ := enrollAgent(t, ts, createCode(t, ts), "srv")
	inc, err := st.CreateIncident(store.Incident{
		Fingerprint: "r|" + devID, RuleName: "r", DeviceID: devID, Dimension: "contact",
		Severity: store.SeverityCritical, State: store.IncidentFiring, FirstSeenAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}

	viewerHeaders := map[string]string{"Authorization": "Bearer " + token}

	// Allowed read-only endpoints return 200.
	resp = authDo(t, ts, http.MethodGet, "/api/v1/auth/me", nil, nil, viewerHeaders)
	var me map[string]any
	_ = json.Unmarshal([]byte(readClose(t, resp)), &me)
	if resp.StatusCode != http.StatusOK || me["username"] != "operator" || me["via"] != "bearer" || me["scope"] != store.SessionScopeViewer {
		t.Fatalf("viewer /me = %d %+v", resp.StatusCode, me)
	}

	resp = authDo(t, ts, http.MethodGet, "/api/v1/viewer/config", nil, nil, viewerHeaders)
	var vcfg map[string]any
	_ = json.Unmarshal([]byte(readClose(t, resp)), &vcfg)
	if resp.StatusCode != http.StatusOK || vcfg["report_interval_seconds"] == nil {
		t.Fatalf("viewer /viewer/config = %d %+v", resp.StatusCode, vcfg)
	}

	for _, path := range []string{
		"/api/v1/devices",
		"/api/v1/devices/" + devID,
		"/api/v1/devices/" + devID + "/reports",
		"/api/v1/devices/" + devID + "/timeline",
		"/api/v1/incidents",
		"/api/v1/incidents/" + inc.ID,
	} {
		r := authDo(t, ts, http.MethodGet, path, nil, nil, viewerHeaders)
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("viewer GET %s = %d, want 200", path, r.StatusCode)
		}
	}

	// Admin and mutation endpoints must return 403 for viewer sessions.
	viewerCSRFHeaders := map[string]string{
		"Authorization":      "Bearer " + token,
		"X-CoreView-Request": "1",
	}
	adminRoutes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/admin/enrollments", `{}`},
		{http.MethodGet, "/api/v1/admin/devices", ``},
		{http.MethodPost, "/api/v1/admin/devices/" + devID + "/revoke", `{}`},
		{http.MethodPut, "/api/v1/admin/devices/" + devID + "/class", `{"device_class":"android_economical"}`},
		{http.MethodGet, "/api/v1/admin/settings", ``},
		{http.MethodPut, "/api/v1/admin/settings", `{"report_interval_seconds":5}`},
		{http.MethodGet, "/api/v1/admin/report-settings", ``},
		{http.MethodPut, "/api/v1/admin/report-settings", `{"enabled":false,"timezone":"UTC","daily_hour":8,"weekly_weekday":1,"weekly_hour":9}`},
		{http.MethodGet, "/api/v1/alert-rules", ``},
		{http.MethodPost, "/api/v1/alert-rules", `{"name":"x","type":"heartbeat_loss","severity":"warning"}`},
		{http.MethodPost, "/api/v1/incidents/" + inc.ID + "/ack", `{}`},
		{http.MethodPost, "/api/v1/incidents/" + inc.ID + "/snooze", `{"until":"2099-01-01T00:00:00Z","reason":"x"}`},
		{http.MethodPost, "/api/v1/incidents/" + inc.ID + "/silence", `{"until":"2099-01-01T00:00:00Z","reason":"x"}`},
		{http.MethodGet, "/api/v1/notify/channels", ``},
		{http.MethodPost, "/api/v1/notify/channels/telegram/test", `{}`},
		{http.MethodPost, "/api/v1/auth/password", `{"current_password":"CoreView-Pass1!","new_password":"CoreView-Pass2!"}`},
	}
	for _, tc := range adminRoutes {
		var bodyBytes []byte
		if tc.body != "" {
			bodyBytes = []byte(tc.body)
		}
		r := authDo(t, ts, tc.method, tc.path, bodyBytes, nil, viewerCSRFHeaders)
		r.Body.Close()
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("viewer %s %s = %d, want 403", tc.method, tc.path, r.StatusCode)
		}
	}
}

func TestViewerSessionExpiryLogoutAndPasswordRevocation(t *testing.T) {
	now := time.Now().UTC()
	_, ts, _ := setupWithClock(t, func() time.Time { return now })

	resp := authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("operator", "CoreView-Pass1!"), nil, nil)
	adminCookie := sessionCookie(t, resp)
	resp.Body.Close()

	getViewerToken := func() string {
		r := authDo(t, ts, http.MethodPost, "/api/v1/auth/login",
			[]byte(`{"username":"operator","password":"CoreView-Pass1!","scope":"viewer"}`), nil, nil)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("viewer login = %d", r.StatusCode)
		}
		var body map[string]any
		_ = json.Unmarshal([]byte(readClose(t, r)), &body)
		return body["token"].(string)
	}
	meStatus := func(tok string) int {
		r := authDo(t, ts, http.MethodGet, "/api/v1/auth/me", nil, nil,
			map[string]string{"Authorization": "Bearer " + tok})
		r.Body.Close()
		return r.StatusCode
	}

	// 1) Viewer logout revokes token without requiring X-CoreView-Request.
	tok1 := getViewerToken()
	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/logout", nil, nil,
		map[string]string{"Authorization": "Bearer " + tok1})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer logout = %d, want 200", resp.StatusCode)
	}
	if st := meStatus(tok1); st != http.StatusUnauthorized {
		t.Fatalf("viewer /me after logout = %d, want 401", st)
	}

	// 2) Password change on web admin session revokes active viewer sessions.
	tok2 := getViewerToken()
	if st := meStatus(tok2); st != http.StatusOK {
		t.Fatalf("tok2 before pw change = %d", st)
	}
	pwBody, _ := json.Marshal(map[string]string{
		"current_password": "CoreView-Pass1!",
		"new_password":     "CoreView-Pass2!",
	})
	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/password", pwBody,
		[]*http.Cookie{adminCookie}, map[string]string{"X-CoreView-Request": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("password change = %d", resp.StatusCode)
	}
	resp.Body.Close()
	if st := meStatus(tok2); st != http.StatusUnauthorized {
		t.Fatalf("viewer token after password change = %d, want 401", st)
	}

	// 3) Viewer idle (7d) and absolute (30d) expiry.
	r := authDo(t, ts, http.MethodPost, "/api/v1/auth/login",
		[]byte(`{"username":"operator","password":"CoreView-Pass2!","scope":"viewer"}`), nil, nil)
	var b3 map[string]any
	_ = json.Unmarshal([]byte(readClose(t, r)), &b3)
	tokIdle := b3["token"].(string)
	now = now.Add(7*24*time.Hour + time.Minute)
	if st := meStatus(tokIdle); st != http.StatusUnauthorized {
		t.Fatalf("viewer token survived 7d idle = %d, want 401", st)
	}

	r = authDo(t, ts, http.MethodPost, "/api/v1/auth/login",
		[]byte(`{"username":"operator","password":"CoreView-Pass2!","scope":"viewer"}`), nil, nil)
	var b4 map[string]any
	_ = json.Unmarshal([]byte(readClose(t, r)), &b4)
	tokAbs := b4["token"].(string)
	// Touch every 5 days for 25 days (5 * 5d = 25d < 30d).
	for i := 0; i < 5; i++ {
		now = now.Add(5 * 24 * time.Hour)
		if st := meStatus(tokAbs); st != http.StatusOK {
			t.Fatalf("viewer token died early at day %d: %d", (i+1)*5, st)
		}
	}
	// Cross 30d absolute limit.
	now = now.Add(5*24*time.Hour + time.Minute)
	if st := meStatus(tokAbs); st != http.StatusUnauthorized {
		t.Fatalf("viewer token survived 30d absolute = %d, want 401", st)
	}
}

func TestAuthSetupRequiresAdminToken(t *testing.T) {
	now := time.Now().UTC()
	_, ts, _ := setupWithClock(t, func() time.Time { return now })

	// Missing admin_token -> 401.
	r := authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		[]byte(`{"username":"operator","password":"CoreView-Pass1!"}`), nil, nil)
	r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("setup without admin_token = %d, want 401", r.StatusCode)
	}

	// Wrong admin_token -> 401.
	r = authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		[]byte(`{"username":"operator","password":"CoreView-Pass1!","admin_token":"wrong-token-value"}`), nil, nil)
	r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("setup with wrong admin_token = %d, want 401", r.StatusCode)
	}

	// Bearer admin token works even without admin_token in JSON body.
	r = authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		[]byte(`{"username":"operator","password":"CoreView-Pass1!"}`), nil,
		map[string]string{"Authorization": "Bearer " + testAdminToken})
	r.Body.Close()
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("setup with bearer token = %d, want 201", r.StatusCode)
	}

	// After setup completes, missing admin_token returns 401 (not 409) so
	// unauthenticated probes cannot distinguish configuration state.
	r = authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		[]byte(`{"username":"other","password":"CoreView-Pass2!"}`), nil, nil)
	r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("post-setup unauthenticated probe = %d, want 401", r.StatusCode)
	}
}

func TestAuthLimiterFailClosed(t *testing.T) {
	now := time.Now().UTC()
	lim := newAuthLimiter(func() time.Time { return now })
	if !lim.allow("login-user:victim", 2, time.Minute) {
		t.Fatal("initial allow failed")
	}
	for i := 0; i < maxLimiterEntries-1; i++ {
		if !lim.allow("noise:"+strconv.Itoa(i), 5, time.Minute) {
			t.Fatalf("fill failed at %d", i)
		}
	}
	// Table is at capacity with active windows; new key must fail closed.
	if lim.allow("new-key", 5, time.Minute) {
		t.Fatal("authLimiter allowed new key over capacity instead of failing closed")
	}
	// Existing victim counter must NOT have been evicted.
	if !lim.allow("login-user:victim", 2, time.Minute) {
		t.Fatal("second allow for existing victim failed")
	}
	if lim.allow("login-user:victim", 2, time.Minute) {
		t.Fatal("existing victim rate limit was bypassed/evicted")
	}
}
