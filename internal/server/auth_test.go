package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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

func TestAuthSetupLoginMeLogout(t *testing.T) {
	now := time.Now().UTC()
	_, ts, st := setupWithClock(t, func() time.Time { return now })

	resp := authDo(t, ts, http.MethodGet, "/api/v1/auth/me", nil, nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me without creds = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()

	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		[]byte(`{"username":"Operator","password":"short"}`), nil, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("weak password setup = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()

	resp = authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		[]byte(`{"username":"Operator","password":"CoreView-Pass1!"}`), nil, nil)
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
		[]byte(`{"username":"other","password":"CoreView-Pass2!"}`), nil, nil)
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
		[]byte(`{"username":"victim","password":"CoreView-Pass1!"}`), nil, nil)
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
		[]byte(`{"username":"operator","password":"CoreView-Pass1!"}`), nil, nil)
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
		[]byte(`{"username":"operator","password":"CoreView-Pass1!"}`), nil, nil)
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
		[]byte(`{"username":"operator","password":"CoreView-Pass1!"}`), nil, nil)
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
		[]byte(`{"username":"operator","password":"CoreView-Pass1!"}`), nil, nil)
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
		[]byte(`{"username":"operator","password":"CoreView-Pass1!"}`), nil, nil)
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
