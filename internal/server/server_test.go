package server

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"coreview/internal/protocol"
	"coreview/internal/store"
)

const testAdminToken = "test-admin-token-0123456789"

func setup(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv, err := New(Config{Store: st, AdminToken: testAdminToken})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts
}

func adminDo(t *testing.T, ts *httptest.Server, method, path string, body []byte) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, ts.URL+path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testAdminToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func createCode(t *testing.T, ts *httptest.Server) string {
	t.Helper()
	resp := adminDo(t, ts, "POST", "/api/v1/admin/enrollments", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create enrollment status = %d", resp.StatusCode)
	}
	var out struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out.Code
}

func enrollAgent(t *testing.T, ts *httptest.Server, code, name string) (string, ed25519.PrivateKey, ed25519.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := protocol.EncodePublicKey(pub)
	reqBody, _ := json.Marshal(protocol.EnrollRequest{
		Code:         code,
		DeviceName:   name,
		PublicKeyB64: pubB64,
		SignatureB64: protocol.SignEnroll(priv, code, name, pubB64),
	})
	resp, err := http.Post(ts.URL+"/api/v1/enroll", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("enroll status = %d", resp.StatusCode)
	}
	var out protocol.EnrollResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.IntervalSeconds != protocol.DefaultIntervalSecond {
		t.Fatalf("enroll interval = %d, want default %d", out.IntervalSeconds, protocol.DefaultIntervalSecond)
	}
	return out.DeviceID, priv, pub
}

func ingest(t *testing.T, ts *httptest.Server, deviceID string, priv ed25519.PrivateKey, rep protocol.Report) *http.Response {
	t.Helper()
	body, _ := json.Marshal(rep)
	tsNano := time.Now().UnixNano()
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/ingest", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(protocol.HeaderDeviceID, deviceID)
	req.Header.Set(protocol.HeaderTimestamp, itoa(tsNano))
	req.Header.Set(protocol.HeaderSignature, protocol.SignIngest(priv, deviceID, tsNano, body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func TestFullFlowEnrollIngestDuplicateRevoke(t *testing.T) {
	_, ts := setup(t)
	code := createCode(t, ts)
	deviceID, priv, _ := enrollAgent(t, ts, code, "test-laptop")

	// Enrollment code is single-use.
	_, _, _ = enrollAgentExpect(t, ts, code, "second")

	cpu := 10.0
	rep := protocol.Report{
		BootID: "boot-1", AgentStartID: "start-1", Seq: 1,
		CollectedAt: time.Now(), CPUPercent: &cpu,
	}
	resp := ingest(t, ts, deviceID, priv, rep)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ingest status = %d", resp.StatusCode)
	}
	var ack protocol.Ack
	_ = json.NewDecoder(resp.Body).Decode(&ack)
	resp.Body.Close()
	if !ack.Accepted || ack.Duplicate || ack.IntervalSeconds != 1 {
		t.Fatalf("ack = %+v", ack)
	}

	resp = ingest(t, ts, deviceID, priv, rep)
	var ack2 protocol.Ack
	_ = json.NewDecoder(resp.Body).Decode(&ack2)
	resp.Body.Close()
	if !ack2.Duplicate {
		t.Fatalf("replayed report not marked duplicate: %+v", ack2)
	}

	// Revoke then ingest must fail.
	resp = adminDo(t, ts, "POST", "/api/v1/admin/devices/"+deviceID+"/revoke", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revoke status = %d", resp.StatusCode)
	}
	rep.Seq = 2
	resp = ingest(t, ts, deviceID, priv, rep)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("ingest after revoke status = %d, want 401", resp.StatusCode)
	}
}

func enrollAgentExpect(t *testing.T, ts *httptest.Server, code, name string) (string, ed25519.PrivateKey, ed25519.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := protocol.EncodePublicKey(pub)
	reqBody, _ := json.Marshal(protocol.EnrollRequest{
		Code:         code,
		DeviceName:   name,
		PublicKeyB64: pubB64,
		SignatureB64: protocol.SignEnroll(priv, code, name, pubB64),
	})
	resp, err := http.Post(ts.URL+"/api/v1/enroll", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reused code enroll status = %d, want 401", resp.StatusCode)
	}
	return "", priv, pub
}

func TestAdminAuthAndSettings(t *testing.T) {
	_, ts := setup(t)

	resp, _ := http.Get(ts.URL + "/api/v1/admin/devices")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-token admin status = %d, want 401", resp.StatusCode)
	}

	resp = adminDo(t, ts, "PUT", "/api/v1/admin/settings", []byte(`{"report_interval_seconds":2}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put settings status = %d", resp.StatusCode)
	}
	resp = adminDo(t, ts, "GET", "/api/v1/admin/settings", nil)
	var st protocol.Settings
	_ = json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	if st.ReportIntervalSeconds != 2 {
		t.Fatalf("settings = %+v, want interval 2", st)
	}

	resp = adminDo(t, ts, "PUT", "/api/v1/admin/settings", []byte(`{"report_interval_seconds":0}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("put interval 0 status = %d, want 400", resp.StatusCode)
	}

	// New enrollments must observe the configured interval.
	code := createCode(t, ts)
	_, priv := enrollAgentExpectInterval(t, ts, code)
	_ = priv
}

func enrollAgentExpectInterval(t *testing.T, ts *httptest.Server, code string) (string, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := protocol.EncodePublicKey(pub)
	reqBody, _ := json.Marshal(protocol.EnrollRequest{
		Code: code, DeviceName: "interval-check", PublicKeyB64: pubB64,
		SignatureB64: protocol.SignEnroll(priv, code, "interval-check", pubB64),
	})
	resp, err := http.Post(ts.URL+"/api/v1/enroll", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out protocol.EnrollResponse
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.IntervalSeconds != 2 {
		t.Fatalf("enroll after settings change interval = %d, want 2", out.IntervalSeconds)
	}
	return out.DeviceID, priv
}

func TestPlaintextAllowed(t *testing.T) {
	cases := []struct {
		addr    string
		optIn   bool
		allowed bool
	}{
		{"127.0.0.1:8080", false, true},
		{"localhost:8080", false, true},
		{"[::1]:8080", false, true},
		{"0.0.0.0:8080", false, false},
		{"192.168.1.10:8080", false, false},
		{"192.168.1.10:8080", true, true},
		{":8080", false, false},
	}
	for _, c := range cases {
		if got := PlaintextAllowed(c.addr, c.optIn); got != c.allowed {
			t.Errorf("PlaintextAllowed(%q, %v) = %v, want %v", c.addr, c.optIn, got, c.allowed)
		}
	}
}

func TestBadSignatureRejected(t *testing.T) {
	_, ts := setup(t)
	code := createCode(t, ts)
	deviceID, priv, _ := enrollAgent(t, ts, code, "sig-test")
	// Sign with another device's key by tampering the body after signing:
	// emulate by sending a report signed for different bytes.
	body, _ := json.Marshal(protocol.Report{BootID: "b", AgentStartID: "a", Seq: 1})
	tsNano := time.Now().UnixNano()
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/ingest", bytes.NewReader(body))
	req.Header.Set(protocol.HeaderDeviceID, deviceID)
	req.Header.Set(protocol.HeaderTimestamp, itoa(tsNano))
	req.Header.Set(protocol.HeaderSignature, protocol.SignIngest(priv, deviceID, tsNano, []byte("other")))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad signature status = %d, want 401", resp.StatusCode)
	}
}

func TestStrictJSONContentTypeTrailingAndIngestOrder(t *testing.T) {
	srv, ts := setup(t)
	// Reject text/plain and trailing JSON on admin/auth routes.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/setup",
		bytes.NewBufferString(`{"username":"admin","password":"CoreView-Pass1!"}`))
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain setup status = %d, want 415", resp.StatusCode)
	}

	resp = adminDo(t, ts, http.MethodPut, "/api/v1/admin/settings",
		[]byte(`{"report_interval_seconds":5}{"extra":1}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("trailing JSON status = %d, want 400", resp.StatusCode)
	}

	// Bearer requires Bearer scheme.
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/admin/settings", nil)
	req.Header.Set("Authorization", testAdminToken)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("raw token without Bearer scheme status = %d, want 401", resp.StatusCode)
	}

	// Unauthenticated ingest with bad sig must not burn per-device quota.
	code := createCode(t, ts)
	devID, priv, _ := enrollAgent(t, ts, code, "dos-target")
	for i := 0; i < ingestRatePerMinute+5; i++ {
		srv.limiter.mu.Lock()
		delete(srv.limiter.hits, "ingest-ip:127.0.0.1")
		delete(srv.limiter.hits, "ingest-ip:::1")
		srv.limiter.mu.Unlock()
		badReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/ingest", bytes.NewBufferString(`{}`))
		badReq.Header.Set(protocol.HeaderDeviceID, devID)
		badReq.Header.Set(protocol.HeaderTimestamp, itoa(time.Now().UnixNano()))
		badReq.Header.Set(protocol.HeaderSignature, "deadbeef")
		r, err := http.DefaultClient.Do(badReq)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
	}
	srv.limiter.mu.Lock()
	delete(srv.limiter.hits, "ingest-ip:127.0.0.1")
	delete(srv.limiter.hits, "ingest-ip:::1")
	srv.limiter.mu.Unlock()
	good := ingest(t, ts, devID, priv, protocol.Report{
		BootID: "b", AgentStartID: "s", Seq: 1, CollectedAt: time.Now().UTC(), UptimeSecs: 1,
	})
	good.Body.Close()
	if good.StatusCode != http.StatusOK {
		t.Fatalf("legitimate ingest after bad-sig flood = %d, want 200", good.StatusCode)
	}
}

func TestPutDeviceClass(t *testing.T) {
	_, ts := setup(t)
	devID, _, _ := enrollAgent(t, ts, createCode(t, ts), "phone-1")

	resp := adminDo(t, ts, http.MethodPut, "/api/v1/admin/devices/"+devID+"/class",
		[]byte(`{"device_class":"android_economical"}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set device_class = %d, want 200", resp.StatusCode)
	}
	var putBody map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&putBody)
	resp.Body.Close()
	if putBody["id"] != devID || putBody["device_class"] != "android_economical" {
		t.Fatalf("put response = %+v", putBody)
	}

	var dev deviceStateView
	resp = adminDo(t, ts, http.MethodGet, "/api/v1/devices/"+devID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get device = %d, want 200", resp.StatusCode)
	}
	_ = json.NewDecoder(resp.Body).Decode(&dev)
	resp.Body.Close()
	if dev.DeviceClass != "android_economical" {
		t.Fatalf("device_class = %q, want android_economical", dev.DeviceClass)
	}
	if dev.Thresholds.LateAfterSeconds != 2700 ||
		dev.Thresholds.UnresponsiveAfterSeconds != 14400 ||
		dev.Thresholds.AlertAfterSeconds != 86400 {
		t.Fatalf("android_economical thresholds = %+v, want 2700/14400/86400", dev.Thresholds)
	}

	resp = adminDo(t, ts, http.MethodPut, "/api/v1/admin/devices/"+devID+"/class",
		[]byte(`{"device_class":"toaster"}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid device_class = %d, want 400", resp.StatusCode)
	}

	resp = adminDo(t, ts, http.MethodPut, "/api/v1/admin/devices/missing-id/class",
		[]byte(`{"device_class":"server"}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown device = %d, want 404", resp.StatusCode)
	}
}

func TestEnrollWithDeviceClass(t *testing.T) {
	_, ts := setup(t)

	enrollReq := func(code, name, deviceClass string) *http.Response {
		t.Helper()
		pub, priv, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		pubB64 := protocol.EncodePublicKey(pub)
		body, _ := json.Marshal(protocol.EnrollRequest{
			Code:         code,
			DeviceName:   name,
			PublicKeyB64: pubB64,
			SignatureB64: protocol.SignEnroll(priv, code, name, pubB64),
			DeviceClass:  deviceClass,
		})
		resp, err := http.Post(ts.URL+"/api/v1/enroll", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// Valid android_economical hint assigns mobile thresholds immediately.
	ecoCode := createCode(t, ts)
	resp := enrollReq(ecoCode, "phone-eco", store.DeviceClassAndroidEconomical)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("enroll android_economical = %d, want 201", resp.StatusCode)
	}
	var outEco protocol.EnrollResponse
	_ = json.NewDecoder(resp.Body).Decode(&outEco)
	resp.Body.Close()
	if outEco.DeviceClass != store.DeviceClassAndroidEconomical {
		t.Fatalf("enroll response device_class = %q, want %q", outEco.DeviceClass, store.DeviceClassAndroidEconomical)
	}
	var dev deviceStateView
	getResp := adminDo(t, ts, http.MethodGet, "/api/v1/devices/"+outEco.DeviceID, nil)
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("get device = %d, want 200", getResp.StatusCode)
	}
	_ = json.NewDecoder(getResp.Body).Decode(&dev)
	getResp.Body.Close()
	if dev.DeviceClass != store.DeviceClassAndroidEconomical {
		t.Fatalf("stored device_class = %q, want %q", dev.DeviceClass, store.DeviceClassAndroidEconomical)
	}
	if dev.Thresholds.LateAfterSeconds != 2700 ||
		dev.Thresholds.UnresponsiveAfterSeconds != 14400 ||
		dev.Thresholds.AlertAfterSeconds != 86400 {
		t.Fatalf("android_economical thresholds = %+v, want 2700/14400/86400", dev.Thresholds)
	}

	// Invalid device_class returns 400 without consuming the pairing code.
	fgsCode := createCode(t, ts)
	badResp := enrollReq(fgsCode, "phone-fgs", "toaster")
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid device_class = %d, want 400", badResp.StatusCode)
	}
	goodResp := enrollReq(fgsCode, "phone-fgs", store.DeviceClassAndroidFGS)
	if goodResp.StatusCode != http.StatusCreated {
		t.Fatalf("reuse code after 400 = %d, want 201", goodResp.StatusCode)
	}
	var outFGS protocol.EnrollResponse
	_ = json.NewDecoder(goodResp.Body).Decode(&outFGS)
	goodResp.Body.Close()
	if outFGS.DeviceClass != store.DeviceClassAndroidFGS {
		t.Fatalf("fgs response device_class = %q, want %q", outFGS.DeviceClass, store.DeviceClassAndroidFGS)
	}
}
