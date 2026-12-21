// Command app is the Go/WASM implementation of "Dziennik interwałów 2":
// a single-page PWA served as a static website by go-app.
//
// The same binary plays two roles, selected by app.IsServer:
//
//   - native (generator): writes the static site (index.html, app.js,
//     app-worker.js, manifest, app.css, wasm_exec.js) into the working
//     directory. Run it from the dist directory, see tools/build.sh.
//   - js/wasm (browser): routes "/" to the journal UI and runs it.
package main

import (
	"fmt"
	"os"

	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

// BuildVersion is stamped at link time with -X main.BuildVersion=<version>
// by tools/build.sh. It is both the go-app Handler version (service worker
// cache name, update detection) and the "Wersja aplikacji" label in the UI.
var BuildVersion string

func main() {
	// Routes are registered unconditionally: the static generator renders
	// them through the Handler, so they must exist on the server too.
	app.Route("/", func() app.Composer { return &Root{} })
	if app.IsServer {
		if err := app.GenerateStaticWebsite(".", handler()); err != nil {
			fmt.Fprintln(os.Stderr, "generating static website failed:", err)
			os.Exit(1)
		}
		return
	}
	app.RunWhenOnBrowser()
}

// handler builds the go-app configuration for the static site. The version
// comes from the APP_VERSION environment variable (set by tools/build.sh
// when running the generator), falls back to the link-time BuildVersion,
// and finally to a development placeholder.
func handler() *app.Handler {
	version := os.Getenv("APP_VERSION")
	if version == "" {
		version = BuildVersion
	}
	if version == "" {
		version = "dev0000000000001"
	}
	// Neutralny loader bez procentów: go-app liczy "{progress}%" jako
	// loaded*100/total z nagłówka Content-Length odpowiedzi na wasm,
	// a wdrożenie (Cloudflare) może go nie wysyłać (kompresja/chunked),
	// co daje NaN%. Bez "{progress}" w etykiecie wynik nie jest pokazywany.
	return &app.Handler{
		Version:      version,
		LoadingLabel: "Ładowanie aplikacji…",
		Lang:         "pl",
		Title:        "Dziennik interwałów 2",
		Name:         "Dziennik interwałów 2",
		ShortName:    "Dziennik interwałów 2",
		Styles:       []string{"/styles.css"},
		// Light-background placeholders before styles load; the exact
		// light/dark theme-color metas ride along in RawHeaders below.
		BackgroundColor: "#f4f4f4",
		ThemeColor:      "#f4f4f4",
		Icon: app.Icon{
			Default:  "/icons/icon-192.png",
			Large:    "/icons/icon-512.png",
			Maskable: "/icons/maskable-512.png",
			// The site ships PNG icons only. Pointing SVG at a local PNG
			// keeps go-app from substituting its documentation-site icon
			// URL as the favicon (an external reference would break the
			// offline-first guarantee); build.sh overwrites the generated
			// manifest with the root one anyway.
			SVG: "/icons/icon-192.png",
		},
		ServiceWorkerTemplate: swTemplate,
		RawHeaders: []string{
			`<meta name="color-scheme" content="light dark">`,
			`<meta name="theme-color" content="#f4f4f4" media="(prefers-color-scheme: light)">`,
			`<meta name="theme-color" content="#121212" media="(prefers-color-scheme: dark)">`,
		},
	}
}

// releaseVersion returns the version label shown in the UI ("Wersja
// aplikacji …"). In the browser it comes from the link-time BuildVersion;
// the generator environment is consulted as a fallback.
func releaseVersion() string {
	if BuildVersion != "" {
		return BuildVersion
	}
	if v := app.Getenv("APP_VERSION"); v != "" {
		return v
	}
	return "dev"
}
