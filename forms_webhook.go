package skriveri

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"syscall"
	"time"

	"go.laravel.com/config"

	"github.com/caskstack/skriveri/content"
)

// The webhook connector: it POSTs a submission as JSON to a URL.

const (
	// webhookConnectTimeout is how long connecting to a webhook may take.
	webhookConnectTimeout = 5 * time.Second
	// webhookTimeout is how long a whole request to a webhook may take.
	webhookTimeout = 30 * time.Second
	// webhookAttempts is how many times a webhook delivery is tried.
	webhookAttempts = 5
	// webhookDrainLimit is how much of a response is read before it is
	// dropped; the body is never kept or logged.
	webhookDrainLimit = 64 << 10
)

// webhookConnector is the built-in "webhook" connector.
type webhookConnector struct {
	// secret signs each request when it is not empty
	// ([Config.FormsWebhookSecret]).
	secret string
}

func (webhookConnector) Handle() string { return "webhook" }

func (webhookConnector) Title() string { return "Webhook" }

func (webhookConnector) Description() string {
	return "Sends each submission as JSON to a URL."
}

// Attempts makes a webhook delivery try five times.
func (webhookConnector) Attempts() int { return webhookAttempts }

// Settings describes a connection: the URL, and whether its certificate is
// checked.
func (webhookConnector) Settings(*content.Form) []content.Field {
	return []content.Field{
		{Handle: "url", Type: "form_url", Display: "URL", Required: true, Instructions: "The http or https address that receives each submission as a POST of JSON. Outside the local environment it must be a public address."},
		{Handle: "verify_tls", Type: "toggle", Display: "Verify the certificate", Instructions: "On unless set to false. Turn it off only for a service whose certificate cannot be verified."},
	}
}

// Deliver POSTs the submission, signed when the connector has a secret. A
// redirect, a refused address, and any answer that is not 2xx fail the
// delivery; the first two cannot succeed on a retry, so they fail it
// permanently, and the last may.
func (w webhookConnector) Deliver(ctx context.Context, d FormDelivery) error {
	where := fmt.Sprintf("the webhook connection %q of form %q", d.ConnectionID, d.Form.Handle)
	raw := settingString(d.Settings["url"])
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return PermanentDelivery(fmt.Errorf("skriveri: the url of %s is not an http or https address: set it to one, such as https://example.com/hooks/contact", where))
	}
	verify := true
	if v, ok := d.Settings["verify_tls"].(bool); ok {
		verify = v
	}
	values := content.PlainData(d.Submission.Data)
	sub := make(map[string]any, len(values)+2)
	for k, v := range values {
		sub[k] = v
	}
	sub["id"] = d.Submission.ID
	sub["date"] = d.Submission.CreatedAt.UTC().Format(time.RFC3339)
	body, err := json.Marshal(map[string]any{"form": d.Form.Handle, "submission": sub})
	if err != nil {
		return PermanentDelivery(fmt.Errorf("skriveri: the submission to %s cannot be encoded as JSON: %w", where, err))
	}

	client := webhookClient(isLocal(ctx), verify)
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, webhookTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return PermanentDelivery(fmt.Errorf("skriveri: the request to %s cannot be made: %w", where, err))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Skriveri")
	if w.secret != "" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		req.Header.Set("X-Skriveri-Timestamp", ts)
		req.Header.Set("X-Skriveri-Signature", webhookSignature(w.secret, ts, body))
	}
	resp, err := client.Do(req)
	if err != nil {
		// The URL may carry a secret, so only the host is named.
		var blocked *blockedAddressError
		var urlErr *url.Error
		cause := err
		if errors.As(err, &urlErr) {
			cause = urlErr.Err
		}
		if errors.As(err, &blocked) {
			return PermanentDelivery(fmt.Errorf("skriveri: %s was not sent to %s: %w", where, u.Hostname(), blocked))
		}

		return fmt.Errorf("skriveri: %s could not reach %s: %w", where, u.Hostname(), cause)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, webhookDrainLimit))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return PermanentDelivery(fmt.Errorf("skriveri: %s answered %d, a redirect, which is not followed: set its url to the address that takes the request", where, resp.StatusCode))
	}

	return fmt.Errorf("skriveri: %s answered %d, not a success", where, resp.StatusCode)
}

// webhookSignature returns the X-Skriveri-Signature of a request: "sha256="
// and the hex HMAC-SHA256, keyed by secret, of the timestamp, a dot, and
// the body.
func webhookSignature(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)

	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// webhookClient returns a client for one delivery. Redirects are not
// followed, and outside the local environment every connection is checked
// at the moment it is made, against the address actually dialled.
func webhookClient(local, verify bool) *http.Client {
	dialer := &net.Dialer{Timeout: webhookConnectTimeout}
	if !local {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return &blockedAddressError{Address: address, Reason: "it is not an IP address and port"}
			}

			return checkPublicAddress(ap.Addr())
		}
	}
	transport := &http.Transport{
		// No proxy: it would be dialled instead of the webhook, and the
		// address check would see the proxy's address.
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   webhookConnectTimeout,
		ResponseHeaderTimeout: webhookTimeout,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: !verify}, //nolint:gosec // the connection chose it
	}

	return &http.Client{
		Transport:     transport,
		Timeout:       webhookTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// isLocal reports whether the application runs in the local environment.
func isLocal(ctx context.Context) (local bool) {
	defer func() {
		if recover() != nil {
			local = false
		}
	}()

	return config.From(ctx).App.Env == config.Local
}

// blockedAddressError reports a connection refused because its address is
// not a public one.
type blockedAddressError struct {
	Address string
	Reason  string
}

func (e *blockedAddressError) Error() string {
	return fmt.Sprintf("the address %s is not allowed: %s; a webhook outside the local environment may only reach public addresses", e.Address, e.Reason)
}

// blockedPrefixes are address ranges that are not public and that the
// standard library does not name.
var blockedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{
		"0.0.0.0/8",       // "this" network
		"100.64.0.0/10",   // carrier-grade NAT
		"192.0.0.0/24",    // IETF protocol assignments
		"192.0.2.0/24",    // documentation
		"198.18.0.0/15",   // benchmarking
		"198.51.100.0/24", // documentation
		"203.0.113.0/24",  // documentation
		"240.0.0.0/4",     // reserved, and broadcast
		"2001:db8::/32",   // documentation
		"2001::/32",       // Teredo tunnelling: an IPv4 address and a server hide inside
		"64:ff9b:1::/48",  // local-use NAT64
		"100::/64",        // discard-only
		"fec0::/10",       // site-local, deprecated but still routed in some networks
		"ff00::/8",        // multicast
		"fc00::/7",        // unique local
	} {
		out = append(out, netip.MustParsePrefix(p))
	}

	return out
}()

// checkPublicAddress returns a *blockedAddressError unless ip is a public
// address: not loopback, private, link-local, carrier-grade NAT,
// unique-local, multicast, unspecified, or reserved, in its own form or as
// an IPv4 address inside an IPv6 one (mapped, NAT64, or the deprecated
// compatible form).
func checkPublicAddress(ip netip.Addr) error {
	ip = ip.WithZone("")
	if ip.Is4In6() {
		ip = ip.Unmap()
	}
	if ip.Is6() {
		b := ip.As16()
		switch {
		case bytes.Equal(b[:12], []byte{0, 0x64, 0xff, 0x9b, 0, 0, 0, 0, 0, 0, 0, 0}): // 64:ff9b::/96
			return checkPublicAddress(netip.AddrFrom4([4]byte(b[12:])))
		case bytes.Equal(b[:12], make([]byte, 12)) && !ip.IsUnspecified() && ip != netip.IPv6Loopback(): // ::a.b.c.d
			return checkPublicAddress(netip.AddrFrom4([4]byte(b[12:])))
		case b[0] == 0x20 && b[1] == 0x02: // 2002::/16, 6to4: the IPv4 address is inside
			return checkPublicAddress(netip.AddrFrom4([4]byte(b[2:6])))
		}
	}
	block := func(reason string) error { return &blockedAddressError{Address: ip.String(), Reason: reason} }
	switch {
	case !ip.IsValid():
		return block("it is not an address")
	case ip.IsUnspecified():
		return block("it is the unspecified address")
	case ip.IsLoopback():
		return block("it is a loopback address")
	case ip.IsPrivate():
		return block("it is a private address")
	case ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast():
		return block("it is a link-local address")
	case ip.IsMulticast(), ip.IsInterfaceLocalMulticast():
		return block("it is a multicast address")
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return block("it is in " + p.String() + ", which is not public")
		}
	}

	return nil
}
