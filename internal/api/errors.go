package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// APIError is an error reply from the API (any non-2xx status).
type APIError struct {
	StatusCode int
	// Type is the API's error type, e.g. "rate_limit_error". Empty when the
	// body wasn't the usual JSON (for example an HTML page from a proxy).
	Type string
	// Message is the API's own message (English, sometimes technical).
	Message string
	// RequestID is the request-id header, for bug reports.
	RequestID string
	// RetryAfter is the wait the API asked for, or 0 if it didn't say.
	RetryAfter time.Duration
	// NoRetry is set when the API said that sending the request again won't
	// help (x-should-retry: false).
	NoRetry bool
	// InStream is true for an error event sent part-way through a streamed
	// reply. StatusCode is then 0: the HTTP status was already 200.
	InStream bool
}

func (e *APIError) Error() string {
	var b strings.Builder
	if e.InStream {
		b.WriteString("API error during the reply")
	} else {
		fmt.Fprintf(&b, "API error %d", e.StatusCode)
	}
	if e.Type != "" {
		fmt.Fprintf(&b, " (%s)", e.Type)
	}
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	if e.RequestID != "" {
		fmt.Fprintf(&b, " [request %s]", e.RequestID)
	}
	return b.String()
}

// Retryable reports whether sending the same request again later may work:
// rate limits, overload and server-side errors.
func (e *APIError) Retryable() bool {
	if e.NoRetry {
		return false
	}
	switch e.Type {
	case "rate_limit_error", "overloaded_error", "api_error", "timeout_error":
		return true
	}
	switch {
	case e.StatusCode == http.StatusTooManyRequests,
		e.StatusCode == http.StatusRequestTimeout,
		e.StatusCode == 529,
		e.StatusCode >= 500:
		return true
	}
	return false
}

// NetworkError means the request never got a proper HTTP reply.
type NetworkError struct {
	Op  string // what was happening, e.g. "connecting to the API"
	Err error
}

func (e *NetworkError) Error() string { return e.Op + ": " + e.Err.Error() }
func (e *NetworkError) Unwrap() error { return e.Err }

// DecodeError means the reply arrived but couldn't be understood.
type DecodeError struct {
	Err     error
	Snippet string // start of the body, for bug reports
}

func (e *DecodeError) Error() string {
	if e.Snippet == "" {
		return "could not read the reply: " + e.Err.Error()
	}
	return fmt.Sprintf("could not read the reply: %v (reply began: %q)", e.Err, e.Snippet)
}
func (e *DecodeError) Unwrap() error { return e.Err }

// errorBody is the API's JSON error shape:
// {"type":"error","error":{"type":"...","message":"..."}}
type errorBody struct {
	Type  string `json:"type"`
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

func parseAPIError(resp *http.Response, body []byte) *APIError {
	e := &APIError{
		StatusCode: resp.StatusCode,
		RequestID:  resp.Header.Get("request-id"),
		RetryAfter: parseRetryAfter(resp.Header.Get("retry-after"), time.Now()),
		NoRetry:    strings.EqualFold(strings.TrimSpace(resp.Header.Get("x-should-retry")), "false"),
	}
	var eb errorBody
	if json.Unmarshal(body, &eb) == nil && eb.Error.Type != "" {
		e.Type = eb.Error.Type
		e.Message = eb.Error.Message
	} else if s := snippet(body); s != "" && !looksLikeHTML(s) {
		e.Message = s
	}
	return e
}

func looksLikeHTML(s string) bool {
	s = strings.ToLower(s)
	return strings.HasPrefix(s, "<!doctype") || strings.HasPrefix(s, "<html")
}

// parseRetryAfter reads a Retry-After header: whole seconds or an HTTP date.
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if secs, err := strconv.ParseFloat(v, 64); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs * float64(time.Second))
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}

// IsRetryable reports whether err is worth retrying after a pause:
// retryable API errors and network timeouts or dropped connections.
// A cancelled request is never retryable.
func IsRetryable(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Retryable()
	}
	var ne *NetworkError
	if !errors.As(err, &ne) {
		return false
	}
	if isCertError(err) || isNotTLS(err) || isProxyRefusal(err) {
		return false
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return dns.IsTemporary || dns.IsTimeout
	}
	return true
}

func isCertError(err error) bool {
	var ua x509.UnknownAuthorityError
	var ci x509.CertificateInvalidError
	var he x509.HostnameError
	var sys x509.SystemRootsError
	return errors.As(err, &ua) || errors.As(err, &ci) || errors.As(err, &he) || errors.As(err, &sys)
}

// isNotTLS reports whether the other side answered a secure connection with
// something else, as Wi-Fi login pages and some proxies do.
func isNotTLS(err error) bool {
	var rh tls.RecordHeaderError
	return errors.As(err, &rh) ||
		strings.Contains(err.Error(), "server gave HTTP response to HTTPS client")
}

// isProxyRefusal reports whether a proxy wants a user name and password.
func isProxyRefusal(err error) bool {
	return strings.Contains(err.Error(), "Proxy Authentication Required")
}

// isProxy reports whether the connection to a proxy (HTTPS_PROXY) failed.
func isProxy(err error) bool {
	var oe *net.OpError
	return errors.As(err, &oe) && oe.Op == "proxyconnect"
}

// isOffline reports whether the computer has no route to the internet at
// all. Windows' WSAENETUNREACH and WSAEHOSTUNREACH are matched by their text.
func isOffline(err error) bool {
	if errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETDOWN) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "unreachable network") || strings.Contains(s, "unreachable host") ||
		strings.Contains(s, "network is unreachable") || strings.Contains(s, "no route to host") ||
		strings.Contains(s, "network is down")
}

// Reason says in a few words why a request failed, for a short "trying
// again" note. Explain gives the full story.
func Reason(err error) string {
	var ae *APIError
	if errors.As(err, &ae) {
		switch {
		case ae.StatusCode == http.StatusTooManyRequests || ae.Type == "rate_limit_error":
			return "Rate limit reached"
		case ae.StatusCode == 529 || ae.Type == "overloaded_error":
			return "Claude is busy"
		}
		return "The API had a problem"
	}
	var dns *net.DNSError
	switch {
	case isOffline(err) || errors.As(err, &dns):
		return "No internet connection"
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return "The connection timed out"
	case isRefused(err):
		return "The connection was refused"
	case isReset(err):
		return "The connection dropped"
	}
	return "Couldn't connect"
}

// Explain turns any error from this package into a short, plain-English
// message that says what went wrong and what the user can do about it.
// It never includes the API key.
func Explain(err error) string {
	if err == nil {
		return ""
	}
	var re *RetryError
	if errors.As(err, &re) {
		// Keep the note on the first line; details may follow on others.
		msg, rest := Explain(re.Err), ""
		if i := strings.IndexByte(msg, '\n'); i >= 0 {
			msg, rest = msg[:i], msg[i:]
		}
		return fmt.Sprintf("%s (Tried %d times.)%s", msg, re.Tries, rest)
	}

	if errors.Is(err, ErrNoAPIKey) {
		return "No API key is set. Run 'featherlight setup' to add your Anthropic API key, " +
			"or set the ANTHROPIC_API_KEY environment variable."
	}
	var ve *ValidationError
	if errors.As(err, &ve) {
		return "Featherlight didn't send this request: " + ve.Problem + "."
	}
	if errors.Is(err, context.Canceled) {
		return "Stopped."
	}

	var ae *APIError
	if errors.As(err, &ae) {
		return explainAPI(ae)
	}

	var de *DecodeError
	if errors.As(err, &de) {
		return "The reply from the API couldn't be read. Something between you and the API " +
			"(a proxy, captive Wi-Fi page or firewall) may have changed it. Try again; " +
			"if it keeps happening, please report it with the details below.\n  Details: " + de.Error()
	}

	return explainNetwork(err)
}

func explainAPI(e *APIError) string {
	var msg string
	lower := strings.ToLower(e.Message)
	switch {
	case e.StatusCode == http.StatusUnauthorized || e.Type == "authentication_error":
		msg = "Your API key was not accepted. Check that you copied the whole key from " +
			"console.anthropic.com and that it hasn't been deleted, then run 'featherlight setup' to enter it again."
	case strings.Contains(lower, "credit balance") || e.StatusCode == http.StatusPaymentRequired || e.Type == "billing_error":
		msg = "Your Anthropic account is out of credit. Add credit under Billing at " +
			"console.anthropic.com, then try again."
	case e.StatusCode == http.StatusForbidden || e.Type == "permission_error":
		msg = "Your API key isn't allowed to do this. It may belong to a workspace without " +
			"access to this model. Try another model, or check the key's workspace at console.anthropic.com."
	case e.StatusCode == http.StatusNotFound || e.Type == "not_found_error":
		msg = "The API didn't recognise that request. Most often the model name is wrong or " +
			"the model has been retired. Pick another model with '/model' or 'featherlight models'."
	case e.StatusCode == http.StatusRequestEntityTooLarge || e.Type == "request_too_large":
		msg = "This message is too large to send. Shorten it, attach a smaller file, or start a new chat."
	case e.StatusCode == http.StatusTooManyRequests || e.Type == "rate_limit_error":
		msg = "You're sending requests faster than your API plan allows (rate limit)."
		if e.RetryAfter > 0 {
			msg += " Wait " + humanDuration(e.RetryAfter) + " and try again."
		} else {
			msg += " Wait a minute and try again."
		}
	case e.StatusCode == 529 || e.Type == "overloaded_error":
		msg = "Claude is very busy right now (overloaded). This isn't a problem on your side. " +
			"Try again in a minute, or switch to another model."
	case e.StatusCode == http.StatusRequestTimeout || e.StatusCode == http.StatusGatewayTimeout || e.Type == "timeout_error":
		msg = "The API took too long to answer. Try again; asking for a shorter reply can help."
	case e.StatusCode >= 500 || e.Type == "api_error":
		msg = "The API had an internal problem. This isn't a problem on your side; try again shortly."
	case e.StatusCode == http.StatusBadRequest || e.Type == "invalid_request_error":
		msg = "The API rejected the request."
		if e.Message != "" {
			msg += " It said: " + e.Message
		}
	case e.InStream:
		msg = "The API reported an unexpected error."
		if e.Message != "" {
			msg += " It said: " + e.Message
		}
	default:
		msg = fmt.Sprintf("The API returned an unexpected error (HTTP %d).", e.StatusCode)
		if e.Message != "" {
			msg += " It said: " + e.Message
		}
	}
	if e.InStream {
		msg = "The reply stopped part-way. " + msg
	}
	if e.RequestID != "" {
		msg += "\n  Request ID (for support): " + e.RequestID
	}
	return msg
}

func explainNetwork(err error) string {
	var ua x509.UnknownAuthorityError
	var ci x509.CertificateInvalidError
	var he x509.HostnameError
	var sys x509.SystemRootsError
	var dns *net.DNSError

	switch {
	case errors.As(err, &ci) && ci.Reason == x509.Expired:
		return "The secure connection failed because a certificate looks expired or not yet valid. " +
			"This usually means the computer's date and time are wrong. Fix the clock and try again."
	case errors.As(err, &ua) || errors.As(err, &sys):
		return "The secure connection failed because this computer doesn't trust the API's certificate. " +
			"Old systems (such as Windows 7) often have outdated root certificates. Install the latest " +
			"system updates, or see the troubleshooting guide. A proxy or antivirus that inspects " +
			"HTTPS traffic can also cause this."
	case errors.As(err, &he) || errors.As(err, &ci):
		return "The secure connection failed: the certificate didn't match api.anthropic.com. " +
			"A proxy, captive Wi-Fi page or antivirus may be intercepting the connection."
	case isProxyRefusal(err):
		return "The proxy this computer uses (HTTPS_PROXY) wants a user name and password. " +
			"Ask whoever runs the network, then set HTTPS_PROXY to http://user:password@server:port."
	case isProxy(err):
		return "Couldn't connect through the proxy this computer is set to use. Check the HTTPS_PROXY " +
			"environment variable, or remove it if you don't need a proxy any more."
	case isNotTLS(err):
		return "Something answered instead of the API, probably a Wi-Fi login page or a proxy. " +
			"Open any web page in your browser, sign in to the network if it asks, and try again."
	case isOffline(err):
		return "You seem to be offline: this computer has no route to the internet. " +
			"Check your Wi-Fi or network cable, then try again."
	case errors.As(err, &dns):
		return "Couldn't find the API server (" + dns.Name + "). You're probably offline: check your Wi-Fi or " +
			"network cable. On public Wi-Fi, open a web page in your browser first, in case you need to sign in."
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return "The connection timed out. Your internet may be slow or down. Try again."
	case isRefused(err):
		return "The connection was refused. A firewall or proxy may be blocking Featherlight."
	case isReset(err):
		return "The connection dropped before the reply finished. Check your internet and try again."
	}
	var ne *NetworkError
	if errors.As(err, &ne) {
		return "Couldn't reach the API. Check your internet connection and try again.\n  Details: " + ne.Err.Error()
	}
	return "Something went wrong: " + err.Error()
}

// isRefused and isReset also match by text, because Windows reports these as
// WSAECONNREFUSED / WSAECONNRESET, which don't match the syscall constants.
func isRefused(err error) bool {
	s := strings.ToLower(err.Error())
	return errors.Is(err, syscall.ECONNREFUSED) ||
		strings.Contains(s, "connection refused") || strings.Contains(s, "actively refused")
}

func isReset(err error) bool {
	s := strings.ToLower(err.Error())
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		strings.Contains(s, "connection reset") || strings.Contains(s, "forcibly closed") ||
		strings.Contains(s, "broken pipe") || strings.Contains(s, "eof")
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}

// humanDuration rounds a wait to whole seconds or minutes for messages.
func humanDuration(d time.Duration) string {
	if d < time.Second {
		d = time.Second
	}
	if d < 90*time.Second {
		s := int((d + time.Second - 1) / time.Second)
		if s == 1 {
			return "1 second"
		}
		return strconv.Itoa(s) + " seconds"
	}
	m := int((d + time.Minute - 1) / time.Minute)
	return strconv.Itoa(m) + " minutes"
}
