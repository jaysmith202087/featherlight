package api

import (
	"context"
	"errors"
	"math/rand"
	"net"
	"net/http"
	"time"
)

// Retry defaults, used for RetryPolicy fields left at zero.
const (
	// DefaultAttempts is how many times a request is tried in all.
	DefaultAttempts = 4
	// defaultNetworkDelay and defaultBusyDelay are the waits before the
	// second try after a connection problem and after a rate limit, overload
	// or server error. Each further wait doubles.
	defaultNetworkDelay = 1 * time.Second
	defaultBusyDelay    = 2 * time.Second
	// defaultMaxDelay caps the waits Featherlight picks itself.
	defaultMaxDelay = 20 * time.Second
	// defaultMaxServerDelay is the longest Retry-After it waits out. When
	// the API asks for more, the user is told how long instead of being
	// left in front of a silent window.
	defaultMaxServerDelay = 60 * time.Second
	// defaultMaxElapsed stops new tries once a request has taken this long,
	// so slow failures (90-second silences) don't add up to many minutes.
	defaultMaxElapsed = 2 * time.Minute
)

// RetryPolicy says how often and how patiently to send a failed request
// again. The zero value is the normal policy: up to 4 tries, waiting about
// 1, 2 and 4 seconds after connection problems and 2, 4 and 8 seconds when
// the API is busy, or as long as the API asks (up to a minute).
type RetryPolicy struct {
	// Attempts is the number of tries in all; 1 means never try again and
	// 0 means DefaultAttempts.
	Attempts int
	// MaxElapsed is how long after the first try a new one may still start.
	MaxElapsed time.Duration

	// Sleep waits for d or until ctx is done, returning ctx's error then.
	// Tests replace it so they don't really wait.
	Sleep func(ctx context.Context, d time.Duration) error
	// Rand returns a number in [0, 1), used to spread waits out so many
	// clients don't all come back at once. Tests replace it.
	Rand func() float64
	// Now is the clock; time.Now if nil.
	Now func() time.Time
}

// Retry describes a wait that is about to start.
type Retry struct {
	Err      error         // what went wrong
	Wait     time.Duration // how long until the next try
	Try      int           // the number of the next try (2 for the first retry)
	Attempts int           // the most tries there will be
}

// RetryError is the last error of a request that was tried more than once.
type RetryError struct {
	Tries int
	Err   error
}

func (e *RetryError) Error() string { return e.Err.Error() }
func (e *RetryError) Unwrap() error { return e.Err }

func (p RetryPolicy) attempts() int {
	if p.Attempts <= 0 {
		return DefaultAttempts
	}
	return p.Attempts
}

func (p RetryPolicy) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// delay returns how long to wait after the failed try number try (1 is the
// first), or ok=false when err isn't worth another one.
func (p RetryPolicy) delay(err error, try int) (d time.Duration, ok bool) {
	if !IsRetryable(err) {
		return 0, false
	}
	base := defaultNetworkDelay
	var ae *APIError
	if errors.As(err, &ae) {
		if ae.RetryAfter > defaultMaxServerDelay {
			return 0, false
		}
		base = defaultBusyDelay
	}
	d = base
	for i := 1; i < try && d < defaultMaxDelay; i++ {
		d *= 2
	}
	if d > defaultMaxDelay {
		d = defaultMaxDelay
	}
	r := p.Rand
	if r == nil {
		r = rand.Float64 // seeded by itself since Go 1.20
	}
	// Between three quarters of the wait and all of it.
	d -= time.Duration(r() * float64(d) / 4)
	if ae != nil && ae.RetryAfter > d {
		// The API knows best; never come back earlier than it asked.
		d = ae.RetryAfter
	}
	return d, true
}

// do calls try until it succeeds, fails for good or the policy gives up.
// before, if not nil, is called ahead of each wait and can stop the retries
// by returning false. See Client.WithRetry.
func (p RetryPolicy) do(ctx context.Context, try func() error, before func(Retry) bool) error {
	start := p.now()
	limit := p.MaxElapsed
	if limit <= 0 {
		limit = defaultMaxElapsed
	}
	for n := 1; ; n++ {
		err := try()
		if err == nil {
			return nil
		}
		giveUp := func() error {
			if n > 1 {
				return &RetryError{Tries: n, Err: err}
			}
			return err
		}
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			return err // stopped by the user
		}
		if n >= p.attempts() || ctx.Err() != nil {
			return giveUp()
		}
		d, ok := p.delay(err, n)
		if !ok || p.now().Sub(start)+d > limit {
			return giveUp()
		}
		if dl, has := ctx.Deadline(); has && time.Until(dl) <= d {
			return giveUp() // the caller's time would run out during the wait
		}
		if before != nil && !before(Retry{Err: err, Wait: d, Try: n + 1, Attempts: p.attempts()}) {
			return giveUp()
		}
		sleep := p.Sleep
		if sleep == nil {
			sleep = sleepContext
		}
		if serr := sleep(ctx, d); serr != nil {
			if errors.Is(serr, context.Canceled) {
				return serr // the user stopped waiting
			}
			return giveUp()
		}
	}
}

// WithRetry calls try, which should make one request with c, and calls it
// again after a pause when it fails in a way that may pass: a rate limit,
// overload, a server error or a connection problem (see IsRetryable). Client's
// Retry field sets how often.
//
// before, if not nil, is called ahead of each wait, to tell the user; it
// returns false to give up, for example because part of a reply is already on
// screen. When every try fails the last error comes back, as a *RetryError
// if there was more than one. Cancelling ctx during a wait returns
// context.Canceled.
//
// CreateMessage and CreateMessageStream never retry by themselves: only the
// caller knows whether a half-shown reply can be thrown away.
func (c *Client) WithRetry(ctx context.Context, try func() error, before func(Retry) bool) error {
	return c.Retry.do(ctx, func() error {
		err := try()
		var ne *NetworkError
		if errors.As(err, &ne) {
			// Kept-open connections may be dead too (the laptop slept or
			// changed Wi-Fi): make the next try open a new one.
			c.httpClient().CloseIdleConnections()
		}
		return err
	}, before)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Connection settings, chosen for old laptops on slow or patchy links.
const (
	// dialTimeout: a working link connects within a few seconds; a dead one
	// should fail soon enough to try again.
	dialTimeout = 20 * time.Second
	// tlsTimeout is generous: the handshake takes several round trips and,
	// on a Pentium-class CPU, noticeable computing time.
	tlsTimeout = 30 * time.Second
	// idleConnTimeout closes unused connections after a minute, so a
	// message typed after a pause isn't sent into a connection the router
	// has long forgotten.
	idleConnTimeout = 60 * time.Second
)

// newTransport returns the HTTP transport for the real API: Go's default
// (including proxy settings from the environment) with the timeouts above.
func newTransport() http.RoundTripper {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport // replaced, for example by a test
	}
	t := base.Clone()
	t.DialContext = (&net.Dialer{Timeout: dialTimeout, KeepAlive: 15 * time.Second}).DialContext
	t.ForceAttemptHTTP2 = true // needed with a custom DialContext
	t.TLSHandshakeTimeout = tlsTimeout
	t.IdleConnTimeout = idleConnTimeout
	return t
}

// slowestUpload is the upload speed, in bytes a second, that time limits
// allow for: a poor mobile or dial-up link.
const slowestUpload = 4 << 10

// maxUploadAllowance caps the extra time given to big requests.
const maxUploadAllowance = 5 * time.Minute

// uploadAllowance is extra time for sending r. Nothing comes back while a
// long conversation or a big piped file is still going out, and on a slow
// link that alone can outlast the normal limits.
func uploadAllowance(r MessageRequest) time.Duration {
	n := len(r.System)
	for _, m := range r.Messages {
		for _, b := range m.Content {
			n += len(b.Text)
		}
	}
	d := time.Duration(n) * time.Second / slowestUpload
	if d > maxUploadAllowance {
		return maxUploadAllowance
	}
	return d
}
