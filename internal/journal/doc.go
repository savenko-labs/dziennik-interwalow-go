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
//	js/exchange.js        -> backup_encode.go, backup_decode.go,
//	                         import_plan.go, import_resolve.go
//	js/metrics.js         -> metrics_validate.go, metrics_pack.go,
//	                         metrics_store.go
//	js/device.js          -> device.go
//	js/day-axis.js        -> dayaxis.go
//	js/cluster-ai.js      -> clusterai_request.go, clusterai_review.go,
//	                         clusterai_apply.go
//	js/analysis-export.js -> selection.go
//
// Domain types (with Extra-preserving JSON and generic conversions) live
// in types.go (schema consts, KV/Deps seam, Extra helpers), entries.go,
// clusters.go and state.go.
//
// Polish user-facing strings are transliterated exactly from the JS sources.
package journal
