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
	Refresh string // address to load after 3 seconds; "" means never
	Action  string // where the "leave" page's buttons go
	Chat    View
	Status  Status
	CSRF    string
	Version string
	Home    bool // show a link back to the first page
}

// The pages are plain HTML that Internet Explorer 8 can show, without
// scripts. static/style.css makes them look better, but they must stay usable
// without it, for text browsers and when it doesn't arrive.
//
// html/template escapes every value; the text of messages goes through
// textHTML, which escapes it itself. Hidden fields carry autocomplete="off"
// because Firefox otherwise puts old values back when the page is reloaded.
var pages = template.Must(template.New("").Funcs(template.FuncMap{"text": textHTML, "style": styleURL}).Parse(`
{{define "top"}}<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
{{if .Refresh}}<meta http-equiv="refresh" content="3; url={{.Refresh}}">
{{end}}<title>{{.Title}}</title>
<link rel="stylesheet" type="text/css" href="{{style}}">
</head>
<body>
<div id="page">
<div class="bar">
<h1>{{.Title}}</h1>
{{if and .Status.KeySet .Status.Model (not .Status.Problem)}}<p>Model: {{.Status.Model}}.</p>
{{end}}</div>
{{end}}

{{define "end"}}</div>
</body>
</html>
{{end}}

{{define "token"}}<input type="hidden" name="csrf" value="{{.CSRF}}" autocomplete="off">
<input type="hidden" name="seq" value="{{.Chat.Seq}}" autocomplete="off">{{end}}

{{define "home"}}{{template "top" .}}
{{if .Status.Problem}}<p class="problem"><strong>Your settings couldn't be read:</strong> {{.Status.Problem}}</p>
{{else if not .Status.KeySet}}<p class="problem"><strong>No API key is set yet.</strong> In a command window, run
<code>featherlight setup</code>, then reload this page.</p>
{{end}}{{$last := .Last}}{{range $i, $m := .Chat.Messages}}<div class="msg{{if .FromUser}} you{{end}}"{{if eq $i $last}} id="latest"{{end}}>
<h2>{{if .FromUser}}You{{else}}Claude{{end}}</h2>
<p>{{text .Text}}</p>
</div>
{{end}}{{if .Chat.Pending}}<div class="msg">
<h2>Claude</h2>
{{if .Chat.Partial}}<p>{{text .Chat.Partial}}</p>
<p class="wait"><em>Claude is still writing.</em>
{{- else}}<p class="wait"><em>{{or .Chat.Waiting "Waiting for Claude."}}</em>
{{- end}} This page reloads by itself; if it doesn't,
<a href="{{.Refresh}}">show the latest</a>.</p>
</div>
<form method="post" action="/stop-reply">
{{template "token" .}}
<p><input class="button" type="submit" value="Stop this reply"></p>
</form>
{{else}}{{if or .Chat.Problem .Chat.Notes}}<div id="notes">
{{if .Chat.Problem}}<p class="problem"><strong>{{text .Chat.Problem}}</strong></p>
{{end}}{{range .Chat.Notes}}<p><small>{{.}}</small></p>
{{end}}</div>
{{end}}{{if .Status.KeySet}}{{template "compose" .}}
{{end}}{{end}}<hr>
<div class="actions">
{{if .Chat.CanSave}}<form method="post" action="/save">
{{template "token" .}}
<p><input class="button" type="submit" value="Save this chat"></p>
</form>
{{end}}{{if and .Chat.Messages (not .Chat.Pending)}}<form method="post" action="/new">
{{template "token" .}}
<p><input class="button" type="submit" value="New chat"></p>
</form>
{{end}}<form method="post" action="/stop">
{{template "token" .}}
<p><input class="button" type="submit" value="Stop Featherlight"></p>
</form>
</div>
<p class="version"><small>{{.Version}}</small></p>
{{template "end"}}{{end}}

{{define "compose"}}<form method="post" action="/send" accept-charset="utf-8">
{{template "token" .}}
{{if .Chat.OverCap}}<input type="hidden" name="overcap" value="1" autocomplete="off">
{{end}}<p><label for="message">Your message</label><br>
<textarea id="message" name="message" rows="6" cols="60">
{{.Chat.Draft}}</textarea></p>
<p><input class="button main" type="submit" value="{{if .Chat.OverCap}}Send anyway{{else}}Send{{end}}"></p>
</form>{{end}}

{{define "moved"}}{{template "top" .}}
<p>The chat has changed since the page you sent it from was opened: another
message was sent, or a new chat was started. <a href="/#latest" target="_blank">Look at the chat</a>
(in a new window), then send your message if it still fits:</p>
{{template "compose" .}}
<p><a href="/#latest">Back to the chat without sending</a></p>
{{template "end"}}{{end}}

{{define "leave"}}{{template "top" .}}
<p><strong>This chat isn't saved.</strong>
{{- if .Chat.Pending}} Claude is still writing; going on stops the reply.{{end}}</p>
<form method="post" action="{{.Action}}">
{{template "token" .}}
<p><input class="button main" type="submit" name="save" value="Save it first">
<input class="button" type="submit" name="discard" value="Go on without saving"></p>
</form>
<p><a href="/#latest">Back to the chat</a></p>
{{template "end"}}{{end}}

{{define "code"}}{{template "top" .}}
{{if .Text}}<p class="problem"><strong>{{.Text}}</strong></p>
{{end}}<p>To keep your chats and API key private, this page only opens with the link
shown in the window where Featherlight is running. Open that link, or type the
access code at the end of it here:</p>
<form method="post" action="/signin">
<p><label for="code">Access code</label>
<input type="text" id="code" name="code" size="16" autocomplete="off">
<input class="button main" type="submit" value="Open"></p>
</form>
{{template "end"}}{{end}}

{{define "message"}}{{template "top" .}}
<p>{{.Text}}</p>
{{if .Home}}<p><a href="/">Back to Featherlight</a></p>
{{end}}{{template "end"}}{{end}}
`))

// Last is the index of the user's newest message, where the page opens.
func (d pageData) Last() int {
	for i := len(d.Chat.Messages) - 1; i >= 0; i-- {
		if d.Chat.Messages[i].FromUser {
			return i
		}
	}
	return -1
}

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
