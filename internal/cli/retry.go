package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/jaysmith202087/featherlight/internal/api"
	"github.com/jaysmith202087/featherlight/internal/cost"
)

// maxRetries is the largest --retries accepted by 'ask'.
const maxRetries = 10

// sendWithRetry calls send, which makes one request and prints the reply to
// out, and calls it again when it fails in a way that may pass (busy API,
// dropped connection). It stops trying once any of the reply has been
// printed: a second reply would be worded differently and be billed again.
//
// While waiting it says so: in place of the "..." marker on a terminal, as
// a line on stderr otherwise. discard is given what a thrown-away try
// used, so its tokens can still be counted; it isn't called when there were
// none.
func sendWithRetry(ctx context.Context, client *api.Client, stderr io.Writer, out *replyWriter,
	send func() (*api.MessageResponse, error), discard func(*api.MessageResponse)) (*api.MessageResponse, error) {
	var resp *api.MessageResponse
	err := client.WithRetry(ctx, func() error {
		out.start()
		var err error
		resp, err = send()
		return err
	}, func(r api.Retry) bool {
		if out.wrote() {
			return false
		}
		if resp != nil && hasTokens(resp.Usage) {
			discard(resp)
		}
		resp = nil
		if !out.status(retryStatus(r)...) {
			fmt.Fprintf(stderr, "(%s.)\n", retryStatus(r)[0])
		}
		return true
	})
	return resp, err
}

// hasTokens reports whether a try got as far as using any tokens.
func hasTokens(u api.Usage) bool {
	return cost.PromptTokens(u)+u.OutputTokens > 0
}

// retryStatus words a coming retry, longest first, for narrow windows.
func retryStatus(r api.Retry) []string {
	wait := waitText(r.Wait)
	return []string{
		fmt.Sprintf("%s. Trying again in %s, try %d of %d", api.Reason(r.Err), wait, r.Try, r.Attempts),
		fmt.Sprintf("%s. Trying again...", api.Reason(r.Err)),
		"Trying again...",
	}
}

// waitText rounds a short wait to whole seconds.
func waitText(d time.Duration) string {
	s := int((d + time.Second/2) / time.Second)
	if s <= 1 {
		return "1 second"
	}
	return fmt.Sprintf("%d seconds", s)
}
