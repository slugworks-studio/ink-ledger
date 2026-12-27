// Ink Ledger watches the ink, toner, parts, paper and faults of the printers in
// a home or a small office and says when something will run out.
package main

import (
	"context"
	"embed"
	"io/fs"
	"net/http"

	"ink-ledger/tos"
)

//go:embed webui
var files embed.FS

func main() {
	pages, _ := fs.Sub(files, "webui")
	tos.Main(tos.App{ID: "ink-ledger", Name: "Ink Ledger", Pages: pages, Start: func(ctx context.Context, dir string) (http.Handler, func(), error) {
		w, err := open(dir)
		if err != nil {
			return nil, nil, err
		}
		go w.run(ctx)
		return w.handler(ctx), w.close, nil
	}})
}
