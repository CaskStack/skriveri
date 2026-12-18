package skriveri_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
)

const webhookFormYAML = `title: Hook
fields:
  - {handle: name, type: name, display: Name, required: true}
  - {handle: message, type: textarea, display: Message}
connections:
  webhook:
    - {id: hook, url: "%s"}
`

// hookServer records what it is sent, and answers with status.
type hookServer struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
	heads  []http.Header
	status int
}

func newHookServer(t *testing.T, tls bool, status int) *hookServer {
	t.Helper()
	h := &hookServer{status: status}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.bodies = append(h.bodies, string(b))
		h.heads = append(h.heads, r.Header.Clone())
		h.mu.Unlock()
		w.WriteHeader(h.status)
		fmt.Fprint(w, "secret response body")
	})
	if tls {
		h.Server = httptest.NewTLSServer(handler)
	} else {
		h.Server = httptest.NewServer(handler)
	}
	t.Cleanup(h.Close)

	return h
}

func (h *hookServer) received() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return append([]string(nil), h.bodies...)
}

func newHookSite(t *testing.T, url string, env map[string]string, extra string) (*formSite, *[]string) {
	t.Helper()
	s := newFormSite(t, nil, formOptions{noContact: true, env: env})
	var warnings []string
	skriveri.SetWarn(s.cms, func(msg string) { warnings = append(warnings, msg) })
	s.saveForm(t, "hook", fmt.Sprintf(webhookFormYAML, url)+extra)

	return s, &warnings
}

func hook(s *formSite) (string, error) {
	sub, err := s.cms.SubmitForm(s.ctx(), "hook", skriveri.FormInput{Data: map[string]any{"name": "Ada", "message": "Hello"}})
	if err != nil {
		return "", err
	}

	return sub.ID, nil
}

func TestTheWebhookPostsTheSubmissionAsJSON(t *testing.T) {
	srv := newHookServer(t, false, 200)
	s, warnings := newHookSite(t, srv.URL+"/path?token=s3cret", nil, "")
	id, err := hook(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(*warnings) != 0 {
		t.Fatalf("warnings = %q", *warnings)
	}
	got := srv.received()
	if len(got) != 1 {
		t.Fatalf("%d requests", len(got))
	}
	var payload struct {
		Form       string         `json:"form"`
		Submission map[string]any `json:"submission"`
	}
	if err := json.Unmarshal([]byte(got[0]), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Form != "hook" || payload.Submission["id"] != id || payload.Submission["name"] != "Ada" || payload.Submission["message"] != "Hello" {
		t.Errorf("payload = %s", got[0])
	}
	if d, _ := payload.Submission["date"].(string); !strings.HasSuffix(d, "Z") || len(d) != len("2006-01-02T15:04:05Z") {
		t.Errorf("date = %q", d)
	}
	if ct := srv.heads[0].Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestAWebhookThatAnswersWithAFailureFailsTheDelivery(t *testing.T) {
	srv := newHookServer(t, false, 500)
	s, warnings := newHookSite(t, srv.URL+"/?token=s3cret", nil, "")
	if _, err := hook(s); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(*warnings, "\n")
	if !strings.Contains(all, `webhook connection "hook" of form "hook" answered 500`) {
		t.Errorf("warnings = %q", all)
	}
	for _, leak := range []string{"secret response body", "s3cret"} {
		if strings.Contains(all, leak) {
			t.Errorf("the warnings leak %q: %s", leak, all)
		}
	}
	c, _ := s.cms.FormConnector("webhook")
	if r, ok := c.(skriveri.ConnectorRetries); !ok || r.Attempts() != 5 {
		t.Errorf("a webhook is tried %v times", c)
	}
}

func TestAWebhookRedirectIsNotFollowed(t *testing.T) {
	target := newHookServer(t, false, 200)
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	t.Cleanup(redirector.Close)
	s, warnings := newHookSite(t, redirector.URL, nil, "")
	if _, err := hook(s); err != nil {
		t.Fatal(err)
	}
	if n := len(target.received()); n != 0 {
		t.Errorf("the redirect was followed: %d requests", n)
	}
	if all := strings.Join(*warnings, "\n"); !strings.Contains(all, "a redirect, which is not followed") {
		t.Errorf("warnings = %q", all)
	}
}

// deliverHook delivers a submission to s's webhook connection once, and
// returns the connector's error.
func deliverHook(t *testing.T, s *formSite) error {
	t.Helper()
	sub, err := s.cms.SubmitForm(s.ctx(), "hook", skriveri.FormInput{Data: map[string]any{"name": "Ada", "message": "Hello"}})
	if err != nil {
		t.Fatal(err)
	}
	form, err := s.cms.Form(s.ctx(), "hook")
	if err != nil {
		t.Fatal(err)
	}
	conn, d, err := s.cms.PrepareDelivery(form, "webhook", "hook", sub, 1)
	if err != nil {
		t.Fatal(err)
	}

	return conn.Deliver(s.ctx(), d)
}

func TestAWebhookRedirectIsAPermanentFailure(t *testing.T) {
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com/elsewhere", http.StatusMovedPermanently)
	}))
	t.Cleanup(redirector.Close)
	s, _ := newHookSite(t, redirector.URL, nil, "")
	var perm *skriveri.PermanentDeliveryError
	if err := deliverHook(t, s); !errors.As(err, &perm) {
		t.Errorf("a redirect: err = %v, want a permanent failure, as a retry gets the same redirect", err)
	}

	srv := newHookServer(t, false, 503)
	s2, _ := newHookSite(t, srv.URL, nil, "")
	if err := deliverHook(t, s2); err == nil || errors.As(err, &perm) {
		t.Errorf("a 503: err = %v, want a failure worth retrying", err)
	}
}

func TestAWebhookIsSignedWhenASecretIsSet(t *testing.T) {
	srv := newHookServer(t, false, 200)
	s, _ := newHookSite(t, srv.URL, nil, "")
	if err := deliverHook(t, s); err != nil {
		t.Fatal(err)
	}
	if h := srv.heads[len(srv.heads)-1]; h.Get("X-Skriveri-Signature") != "" || h.Get("X-Skriveri-Timestamp") != "" {
		t.Errorf("an unsigned webhook carries a signature: %v", h)
	}

	s2, _ := newHookSite(t, srv.URL, map[string]string{"SKRIVERI_FORMS_WEBHOOK_SECRET": "shh"}, "")
	if err := deliverHook(t, s2); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	h, body := srv.heads[len(srv.heads)-1], srv.bodies[len(srv.bodies)-1]
	srv.mu.Unlock()
	ts := h.Get("X-Skriveri-Timestamp")
	if ts == "" {
		t.Fatalf("no X-Skriveri-Timestamp: %v", h)
	}
	mac := hmac.New(sha256.New, []byte("shh"))
	mac.Write([]byte(ts + "." + body))
	if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); h.Get("X-Skriveri-Signature") != want {
		t.Errorf("X-Skriveri-Signature = %q, want %q", h.Get("X-Skriveri-Signature"), want)
	}
}

func TestAWebhookChecksTheCertificateUnlessToldNotTo(t *testing.T) {
	srv := newHookServer(t, true, 200)
	s, warnings := newHookSite(t, srv.URL, nil, "")
	if _, err := hook(s); err != nil {
		t.Fatal(err)
	}
	if len(srv.received()) != 0 || len(*warnings) == 0 {
		t.Errorf("a self-signed certificate was accepted: %d requests, warnings %q", len(srv.received()), *warnings)
	}

	s2, warnings2 := newHookSite(t, srv.URL, nil, "")
	form, _ := s2.cms.Form(s2.ctx(), "hook")
	form.Connections["webhook"][0]["verify_tls"] = false
	if err := s2.cms.SaveForm(s2.ctx(), form, false); err != nil {
		t.Fatal(err)
	}
	if _, err := hook(s2); err != nil {
		t.Fatal(err)
	}
	if len(srv.received()) != 1 || len(*warnings2) != 0 {
		t.Errorf("verify_tls: false: %d requests, warnings %q", len(srv.received()), *warnings2)
	}
}

func TestAWebhookOutsideLocalRefusesPrivateAddressesAndLocalhost(t *testing.T) {
	srv := newHookServer(t, false, 200)
	prod := map[string]string{"APP_ENV": "production"}
	for name, url := range map[string]string{
		"an IP literal":              srv.URL,
		"a name that resolves to it": strings.Replace(srv.URL, "127.0.0.1", "localhost", 1),
		"the metadata address":       "http://169.254.169.254/latest/meta-data",
	} {
		s, warnings := newHookSite(t, url, prod, "")
		if _, err := hook(s); err != nil {
			t.Fatal(name, err)
		}
		if n := len(srv.received()); n != 0 {
			t.Fatalf("%s: the server got %d requests", name, n)
		}
		if all := strings.Join(*warnings, "\n"); !strings.Contains(all, "is not allowed") || !strings.Contains(all, "public addresses") {
			t.Errorf("%s: warnings = %q", name, all)
		}
	}
}

func TestAWebhookTakesOnlyHTTPAndHTTPS(t *testing.T) {
	s := newFormSite(t, nil, formOptions{noContact: true})
	for _, url := range []string{"ftp://example.com/x", "example.com/hook", "https://", "https://example.com/a b"} {
		f := parseForm(t, "hook", fmt.Sprintf(webhookFormYAML, url))
		err := s.cms.SaveForm(s.ctx(), f, true)
		if err == nil || !strings.Contains(err.Error(), "url must be an http or https address") {
			t.Errorf("saving a webhook to %q: err = %v, want the url refused", url, err)
		}
	}
}

func TestWhichAddressesAWebhookMayReach(t *testing.T) {
	for addr, refused := range map[string]bool{
		"8.8.8.8":                              false,
		"93.184.216.34":                        false,
		"2606:4700:4700::1111":                 false,
		"::ffff:8.8.8.8":                       false,
		"127.0.0.1":                            true,
		"127.1.2.3":                            true,
		"::1":                                  true,
		"10.0.0.1":                             true,
		"172.16.5.4":                           true,
		"172.31.255.255":                       true,
		"192.168.1.1":                          true,
		"169.254.169.254":                      true,
		"fe80::1":                              true,
		"100.64.0.1":                           true,
		"100.127.255.255":                      true,
		"fc00::1":                              true,
		"fd12:3456::1":                         true,
		"224.0.0.1":                            true,
		"ff02::1":                              true,
		"0.0.0.0":                              true,
		"::":                                   true,
		"::ffff:127.0.0.1":                     true,
		"::ffff:10.1.2.3":                      true,
		"::ffff:169.254.169.254":               true,
		"64:ff9b::7f00:1":                      true,
		"2002:7f00:1::":                        true,
		"255.255.255.255":                      true,
		"198.18.0.1":                           true,
		"100.63.255.255":                       false,
		"172.32.0.1":                           false,
		"::ffff:100.64.0.1":                    true,
		"0.1.2.3":                              true,
		"192.0.0.1":                            true,
		"fe80::1%eth0":                         true,
		"2001:db8::1":                          true,
		"::127.0.0.1":                          true,
		"64:ff9b::808:808":                     false,
		"100.128.0.1":                          false,
		"::ffff:192.168.0.1":                   true,
		"fec0::1":                              true,
		"feff::1":                              true,
		"64:ff9b:1::1":                         true,
		"64:ff9b:1:ffff::1":                    true,
		"100::1":                               true,
		"100:0:0:1::1":                         false,
		"2001::1":                              true,
		"2001:0:4136:e378:8000:63bf:3fff:fdd2": true,
		"2001:1::1":                            false,
		"2001:db8:ffff::1":                     true,
		"ff00::1":                              true,
		"ff05::2":                              true,
		"0.255.255.255":                        true,
		"255.255.255.254":                      true,
		"192.0.0.255":                          true,
		"192.0.1.1":                            false,
		"198.19.255.255":                       true,
		"198.20.0.1":                           false,
		"::ffff:240.0.0.1":                     true,
		"::ffff:a00:1":                         true,
		"2002:c0a8:101::":                      true,
		"2002:808:808::":                       false,
		"64:ff9b::a00:1":                       true,
		"ff0e::1":                              true,
		"ff01::1":                              true,
		"224.0.0.251":                          true,
		"239.255.255.250":                      true,
		"240.0.0.1":                            true,
		"192.0.2.1":                            true,
		"203.0.113.9":                          true,
		"198.51.100.7":                         true,
		"fe80::a:b:c:d":                        true,
		"2a00:1450:4001:81b::200e":             false,
	} {
		got := skriveri.CheckPublicAddress(addr)
		if refused && got == "" {
			t.Errorf("%s is allowed", addr)
		}
		if !refused && got != "" {
			t.Errorf("%s is refused: %s", addr, got)
		}
	}
}

var _ = laraveltest.Env
