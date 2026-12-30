package web

import (
	"bytes"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
)

// pageData is what the templates can use.
type pageData struct {
	Title   string
	Text    string
	Status  Status
	CSRF    string
	Version string
	Home    bool // show a link back to the first page
}

// The pages are plain HTML that Internet Explorer 8 can show: no scripts,
// and no styles yet (Day 20). html/template escapes every value.
var pages = template.Must(template.New("").Parse(`
{{define "top"}}<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
</head>
<body>
<h1>{{.Title}}</h1>
{{end}}

{{define "home"}}{{template "top" .}}
<p>Featherlight is running on this computer.</p>
{{if .Status.Problem}}<p><strong>Your settings couldn't be read:</strong> {{.Status.Problem}}</p>
{{else if .Status.KeySet}}<p>Your API key is set.
{{- if .Status.Model}} Model: {{.Status.Model}}.{{end}}</p>
{{else}}<p><strong>No API key is set yet.</strong> In a command window, run
<code>featherlight setup</code>, then reload this page.</p>
{{end}}<p>Chatting on this page isn't ready yet. Until it is, chat in a command
window: run <code>featherlight</code>.</p>
<form method="post" action="/stop">
<input type="hidden" name="csrf" value="{{.CSRF}}">
<p><input type="submit" value="Stop Featherlight"></p>
</form>
<p><small>{{.Version}}</small></p>
</body>
</html>
{{end}}

{{define "code"}}{{template "top" .}}
{{if .Text}}<p><strong>{{.Text}}</strong></p>
{{end}}<p>To keep your chats and API key private, this page only opens with the link
shown in the window where Featherlight is running. Open that link, or type the
access code at the end of it here:</p>
<form method="post" action="/signin">
<p><label for="code">Access code</label>
<input type="text" id="code" name="code" size="16" autocomplete="off">
<input type="submit" value="Open"></p>
</form>
</body>
</html>
{{end}}

{{define "message"}}{{template "top" .}}
<p>{{.Text}}</p>
{{if .Home}}<p><a href="/">Back to Featherlight</a></p>
{{end}}</body>
</html>
{{end}}
`))

// ieMinError is the size under which Internet Explorer replaces an error
// page with its own "friendly" one, hiding what we have to say.
const ieMinError = 512

// render writes a page. The CSRF token and version are filled in here.
func (s *Server) render(w http.ResponseWriter, status int, name string, d pageData) {
	d.CSRF, d.Version = s.csrf, s.opts.Version
	var b bytes.Buffer
	if err := pages.ExecuteTemplate(&b, name, d); err != nil {
		fmt.Fprintln(s.opts.Log, "featherlight: couldn't make the page:", err)
		http.Error(w, "Featherlight couldn't make this page.", http.StatusInternalServerError)
		return
	}
	if n := ieMinError + 1 - b.Len(); status >= 400 && n > 0 {
		b.WriteString("<!--" + strings.Repeat(" ", n) + "-->\n")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(b.Len()))
	w.WriteHeader(status)
	w.Write(b.Bytes()) // net/http drops the body for HEAD
}

// fail shows an error page.
func (s *Server) fail(w http.ResponseWriter, status int, title, text string) {
	s.render(w, status, "message", pageData{Title: title, Text: text, Home: true})
}

// askCode is what a browser that isn't signed in gets, whatever it asked for.
func (s *Server) askCode(w http.ResponseWriter, problem string) {
	s.render(w, http.StatusForbidden, "code", pageData{Title: "Open Featherlight", Text: problem})
}
