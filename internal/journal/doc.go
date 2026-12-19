// Package journal is the pure Go domain port of the vanilla JS modules in
// js/. It must not import go-app or syscall/js so it builds and tests
// natively; the WASM/UI shell (cmd/app) adapts it to the browser.
//
// JS -> Go mapping:
//
//	js/time.js            -> time.go, pl.go (Polish collation/format)
//	js/migration.js       -> migration.go
//	js/collections.js     -> collections.go (validation, generations, revise)
//	js/storage.js         -> storage.go (KV store, migration checkpoint)
//	js/recovery.js        -> recovery.go
//	js/exchange.js        -> exchange.go (backup encode/decode/import)
//	js/metrics.js         -> metrics.go
//	js/device.js          -> device.go
//	js/day-axis.js        -> dayaxis.go
//	js/cluster-ai.js      -> clusterai.go
//	js/analysis-export.js -> analysis.go
//
// Polish user-facing strings are transliterated exactly from the JS sources.
package journal
