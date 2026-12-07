//go:build !embedui

package webui

import (
	"io/fs"
	"testing/fstest"
)

// Embedded reports whether the real UI is compiled into the binary.
const Embedded = false

const placeholder = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>deplens</title></head>
<body style="font-family: system-ui, sans-serif; max-width: 40rem; margin: 4rem auto; line-height: 1.5">
<h1>deplens</h1>
<p>This binary was built without the web UI. Build it with:</p>
<pre>make build-ui   # pnpm -C web install &amp;&amp; pnpm -C web build, then go build -tags embedui</pre>
<p>The API is running; the CLI commands (<code>why</code>, <code>drift</code>, <code>dupes</code>, <code>peers</code>) work without the UI.</p>
</body></html>`

// FS returns a one-page placeholder UI.
func FS() fs.FS {
	return fstest.MapFS{"index.html": {Data: []byte(placeholder)}}
}
