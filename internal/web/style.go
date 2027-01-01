package web

import (
	"crypto/sha256"
	_ "embed" // for style.css
	"encoding/hex"
	"net/http"
	"strconv"
)

//go:embed static/style.css
var styleCSS []byte

const stylePath = "/style.css"

// styleTag identifies this version of the stylesheet. It is part of the
// link, so browsers can keep their copy for good and still pick up a new one
// after an update.
var styleTag = func() string {
	sum := sha256.Sum256(styleCSS)
	return hex.EncodeToString(sum[:6])
}()

// styleURL is the address pages link to.
func styleURL() string { return stylePath + "?v=" + styleTag }

// style serves the stylesheet. It is the one thing that needs no sign-in:
// the page that asks for the access code uses it too, and it holds nothing
// private.
func style(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	if r.URL.RawQuery == "v="+styleTag {
		// The page reloads every 3 seconds while Claude writes; this keeps
		// it from fetching the stylesheet each time.
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	}
	h.Set("Content-Type", "text/css; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(styleCSS)))
	w.Write(styleCSS) // net/http drops the body for HEAD
}
