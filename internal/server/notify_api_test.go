package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"coreview/internal/notify"
	"coreview/internal/store"
)

type fakeNotifyChannel struct {
	typ string
	err error
}

func (f *fakeNotifyChannel) Type() string                   { return f.typ }
func (f *fakeNotifyChannel) Validate() error                { return nil }
func (f *fakeNotifyChannel) Test(ctx context.Context) error { return f.err }
func (f *fakeNotifyChannel) Send(ctx context.Context, m notify.Message) error {
	return f.err
}

func setupNotifyServer(t *testing.T, channels []notify.Channel) *httptest.Server {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv, err := New(Config{Store: st, AdminToken: testAdminToken, NotifyChannels: channels})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func TestNotifyChannelsStatusAndTest(t *testing.T) {
	ts := setupNotifyServer(t, []notify.Channel{
		&fakeNotifyChannel{typ: notify.ChannelTelegram},
		&fakeNotifyChannel{typ: notify.ChannelWebhook, err: errors.New("down")},
	})
	var views []channelView
	if status := getJSON(t, ts, "/api/v1/notify/channels", &views); status != http.StatusOK ||
		len(views) != 2 || views[0].LastSuccessAt != nil {
		t.Fatalf("channels status=%d views=%+v", status, views)
	}
	resp := adminDo(t, ts, http.MethodPost, "/api/v1/notify/channels/telegram/test", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("telegram test status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = adminDo(t, ts, http.MethodPost, "/api/v1/notify/channels/webhook/test", nil)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("webhook failing test status = %d, want 502", resp.StatusCode)
	}
	resp.Body.Close()
	resp = adminDo(t, ts, http.MethodPost, "/api/v1/notify/channels/smtp/test", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unconfigured channel test status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()

	views = nil
	getJSON(t, ts, "/api/v1/notify/channels", &views)
	byType := map[string]channelView{}
	for _, v := range views {
		byType[v.Type] = v
	}
	if byType[notify.ChannelTelegram].LastSuccessAt == nil {
		t.Fatalf("telegram health after test = %+v", byType[notify.ChannelTelegram])
	}
	if byType[notify.ChannelWebhook].LastError == "" {
		t.Fatalf("webhook health after failure = %+v", byType[notify.ChannelWebhook])
	}
}
