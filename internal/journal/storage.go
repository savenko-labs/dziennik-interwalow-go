package journal

import (
	"errors"
	"strings"
)

// User-facing storage messages (js/storage.js), transliterated exactly.
const (
	msgFutureData        = "Dane zapisała nowsza wersja dziennika. Zapis jest zablokowany. Możesz użyć „Pobierz JSON” w ustawieniach. Otwórz aktualną wersję aplikacji."
	msgFutureCollections = "Nie można otworzyć kolekcji. Dostępny jest eksport ratunkowy."
	msgBrokenLoad        = "Nie można odczytać zapisanych danych. Nie nadpisujemy ich. Spróbuj ponownie otworzyć stronę; \"Wyczyść wszystko\" pozwala świadomie zacząć od nowo."
	msgChangedTab        = "Dane zmieniły się w innej karcie. Odśwież widok przed zapisem."
	msgMigrationStopped  = "Migracja zatrzymana. Dotychczasowy zapis jest zachowany. Pobierz jego kopię, zwolnij miejsce i otwórz aplikację ponownie."
	msgSaveFailed        = "Nie udało się zapisać zmian w przeglądarce (np. brak miejsca lub zablokowany zapis). Bieżące dane są tylko w pamięci — skopiuj dane przed zamknięciem strony."
)

// FutureData mirrors the JS futureData.value shape.
type FutureData struct {
	Raw    string
	Legacy bool
	Parsed map[string]any
}

// LoadResult is the outcome of LoadState (js/storage.js initializeStorage
// module state, minus the effects).
type LoadResult struct {
	State              State
	Broken             bool
	NeedsMigrationSave bool
	Future             *FutureData
	LoadedRaw          *string
	Generic            map[string]any
}

// effectiveSchemaVersion mirrors JS `schemaVersion ?? version` precedence:
// a numeric schemaVersion wins, otherwise a numeric version alias, else 0.
func effectiveSchemaVersion(obj map[string]any) float64 {
	if v, ok := numVal(obj["schemaVersion"]); ok {
		return v
	}
	if v, ok := numVal(obj["version"]); ok {
		return v
	}
	return 0
}

// isFutureRecord reports whether the record was written by a newer schema
// than this build understands (effective version above SchemaVersion).
// Used by LoadState, save re-detection, and ReadStorageChange alike,
// so a record carrying only `"version":5` is blocked from every write path,
// including the conscious reset/clear path.
func isFutureRecord(obj map[string]any) bool {
	return effectiveSchemaVersion(obj) > float64(SchemaVersion)
}

func isQuotaError(err error) bool {
	if err == nil {
		return false
	}
	// JS checks DOMException.name === 'QuotaExceededError'; the Go KV
	// contract surfaces errors as strings, so match case-insensitively.
	return strings.Contains(strings.ToLower(err.Error()), "quota")
}

// LoadState reads and migrates the main record (js/storage.js
// initializeStorage + readMain + detectFutureData, without effects).
func LoadState(kv KV, deps Deps) LoadResult {
	d := resolveDeps(deps)
	if kv == nil {
		return LoadResult{State: FreshState(d), Broken: true}
	}
	rawPtr := kv.Get(MainKey)
	if rawPtr == nil {
		st := FreshState(d)
		return LoadResult{
			State:              st,
			Broken:             false,
			NeedsMigrationSave: false,
			LoadedRaw:          nil,
			Generic:            GenericFromState(st),
		}
	}
	raw := *rawPtr
	loaded := rawStringCopy(rawPtr)

	parsedAny, err := decodeJSONAny(raw)
	if err != nil {
		return LoadResult{State: FreshState(d), Broken: true, LoadedRaw: loaded}
	}
	parsed, isMap := asMap(parsedAny)
	if !isMap {
		return LoadResult{State: FreshState(d), Broken: true, LoadedRaw: loaded}
	}

	if isFutureRecord(parsed) {
		st := FreshState(d)
		st.Filter = "all"
		return LoadResult{
			State:              st,
			Broken:             true,
			NeedsMigrationSave: false,
			Future:             &FutureData{Raw: raw, Legacy: false, Parsed: parsed},
			LoadedRaw:          loaded,
		}
	}

	failV4 := func() LoadResult {
		return LoadResult{
			State:              FreshState(d),
			Broken:             true,
			NeedsMigrationSave: false,
			Future:             &FutureData{Raw: marshalStringNoEscape(parsed), Legacy: false, Parsed: nil},
			LoadedRaw:          loaded,
		}
	}

	migrated, err := MigrateObject(parsed, d)
	if err != nil {
		if schemaVersionIs(parsed, 4) {
			return failV4()
		}
		return LoadResult{State: FreshState(d), Broken: true, LoadedRaw: loaded}
	}

	needsMigration := !schemaVersionIs(parsed, 4)
	var st State
	if schemaVersionIs(parsed, 4) {
		root, err := StateFromGeneric(migrated)
		if err != nil {
			return failV4()
		}
		hydrated, err := Hydrate(kv, root)
		if err != nil {
			return failV4()
		}
		st = hydrated
	} else {
		converted, err := StateFromGeneric(migrated)
		if err != nil {
			return LoadResult{State: FreshState(d), Broken: true, LoadedRaw: loaded}
		}
		st = converted
	}
	return LoadResult{
		State:              st,
		Broken:             false,
		NeedsMigrationSave: needsMigration,
		LoadedRaw:          loaded,
		Generic:            GenericFromState(st),
	}
}

// MigrationCopy writes a verified checkpoint copy of the old main record
// with legacy-packed events merged in (js/storage.js migrationCopy).
func MigrationCopy(kv KV, raw string) (string, error) {
	return migrationCopyDeps(kv, raw, RealDeps())
}

func migrationCopyDeps(kv KV, raw string, deps Deps) (string, error) {
	d := resolveDeps(deps)
	old, err := decodeJSONObject(raw)
	if err != nil {
		return "", err
	}
	var stored []any
	if eventsRaw := kv.Get(EventsKey); eventsRaw != nil {
		parsedEvents, err := decodeJSONAny(*eventsRaw)
		if err != nil {
			return "", err
		}
		stored = ReadMetricArray(parsedEvents)
	} else {
		stored = []any{}
	}
	embedded := ReadMetricArray(old["events"])
	batch := []metricBatchItem{}
	for _, ev := range embedded {
		if m, ok := asMap(ev); ok {
			batch = append(batch, metricBatchItem{event: m, imported: true})
		}
	}
	events := packLegacyBatch(batch, stored).events

	copyObj := copyObj(old)
	copyObj["events"] = events
	copyStr := marshalStringNoEscape(copyObj)

	checked, err := MigrateObject(copyObj, d)
	if err != nil {
		return "", err
	}
	oldEntries, _ := asSlice(old["entries"])
	checkedEntries, _ := asSlice(checked["entries"])
	if len(checkedEntries) != len(oldEntries) {
		return "", errors.New("Błąd sprawdzenia kopii.")
	}
	if err := kv.Set(CheckpointKey, copyStr); err != nil {
		return "", err
	}
	if got := kv.Get(CheckpointKey); got == nil || *got != copyStr {
		return "", errors.New("Błąd odczytu kopii migracyjnej.")
	}
	return copyStr, nil
}

// Store mirrors the js/storage.js module state and save/load flow. Hooks
// replace the JS effects object.
type Store struct {
	KV             KV
	Deps           Deps
	State          State
	LoadedRaw      *string
	Broken         bool
	NeedsMigration bool
	Future         *FutureData
	Metrics        *MetricsStore
	OnFutureData   func()
	OnBlockedSave  func()
	ShowError      func(string)
	ClearError     func()

	checkpointDone bool
}

func (s *Store) showError(msg string) {
	if s.ShowError != nil {
		s.ShowError(msg)
	}
}

func (s *Store) callHook(f func()) {
	if f != nil {
		f()
	}
}

// Load initializes the store from KV (JS initializeStorage).
func (s *Store) Load() {
	deps := resolveDeps(s.Deps)
	result := LoadState(s.KV, deps)
	s.State = result.State
	s.Broken = result.Broken
	s.NeedsMigration = result.NeedsMigrationSave
	s.Future = result.Future
	s.LoadedRaw = result.LoadedRaw
	s.checkpointDone = false

	if s.Future != nil {
		if s.Metrics != nil {
			s.Metrics.Suspend(true)
		}
		s.callHook(s.OnFutureData)
		if s.Future.Parsed != nil {
			// Detected a newer schema version.
			s.showError(msgFutureData)
		} else {
			s.showError(msgFutureCollections)
		}
		return
	}
	if s.Broken {
		s.showError(msgBrokenLoad)
	}
}

// Save persists next as the new state (JS save()). It refuses to write
// when the store is broken (loaded data could not be understood).
func (s *Store) Save(next State) bool { return s.save(next, false) }

// ResetAndSave persists next as a fresh journal (the clear-all path). It
// runs even when the store is broken and skips the migration checkpoint,
// but the newer-schema block applies to both Save and ResetAndSave:
// neither may overwrite data written by a newer version.
func (s *Store) ResetAndSave(next State) bool { return s.save(next, true) }

// save transliterates save(nextState, reset) from js/storage.js,
// including the migration checkpoint phase and the quota retry that
// clears stored metrics once.
func (s *Store) save(next State, reset bool) bool {
	if s.Broken && !reset {
		return false
	}
	if s.KV == nil {
		s.showError(msgSaveFailed)
		return false
	}
	deps := resolveDeps(s.Deps)

	var previousMetrics *string
	var migratedMetrics *string
	migratedMetricsWritten := false

	fail := func() bool {
		if s.NeedsMigration {
			// Keep the verified checkpoint and restore the old metrics
			// if the root was never published.
			if migratedMetricsWritten {
				curMain := s.KV.Get(MainKey)
				curEvents := s.KV.Get(EventsKey)
				if rawEqual(curMain, s.LoadedRaw) && curEvents != nil && migratedMetrics != nil && *curEvents == *migratedMetrics {
					if previousMetrics == nil {
						s.KV.Remove(EventsKey)
					} else {
						_ = s.KV.Set(EventsKey, *previousMetrics)
					}
				}
			}
			s.Broken = true
			futureRaw := ""
			if s.LoadedRaw != nil {
				futureRaw = *s.LoadedRaw
			}
			s.Future = &FutureData{Raw: futureRaw, Legacy: true}
			if s.Metrics != nil {
				s.Metrics.Suspend(true)
			}
			s.callHook(s.OnFutureData)
			s.callHook(s.OnBlockedSave)
			s.showError(msgMigrationStopped)
			return false
		}
		if s.Metrics != nil {
			s.Metrics.RecordError("state_write")
		}
		s.showError(msgSaveFailed)
		return false
	}

	raw := s.KV.Get(MainKey)

	// detectFutureData on the current main record.
	newer := false
	if raw != nil {
		if parsedAny, err := decodeJSONAny(*raw); err != nil {
			if !reset {
				return fail()
			}
		} else if parsed, isMap := asMap(parsedAny); isMap {
			if isFutureRecord(parsed) {
				firstDetection := s.Future == nil
				s.Future = &FutureData{Raw: *raw, Legacy: false, Parsed: parsed}
				s.Broken = true
				if s.Metrics != nil {
					s.Metrics.Suspend(true)
				}
				s.callHook(s.OnFutureData)
				if firstDetection {
					s.State = FreshState(deps)
					s.State.Filter = "all"
				}
				s.showError(msgFutureData)
				newer = true
			}
		}
	}
	if newer || s.Future != nil {
		s.callHook(s.OnBlockedSave)
		return false
	}
	if !rawEqual(raw, s.LoadedRaw) {
		s.showError(msgChangedTab)
		return false
	}

	// Migration checkpoint phase.
	if s.NeedsMigration && !reset && !s.checkpointDone {
		previousMetrics = rawStringCopy(s.KV.Get(EventsKey))
		rawStr := ""
		if raw != nil {
			rawStr = *raw
		}
		copyStr, err := migrationCopyDeps(s.KV, rawStr, deps)
		if err != nil {
			return fail()
		}
		copyObjParsed, err := decodeJSONObject(copyStr)
		if err != nil {
			return fail()
		}
		eventsList, _ := asSlice(copyObjParsed["events"])
		serialized := marshalStringNoEscape(eventsList)
		if eventsList == nil {
			serialized = "[]"
		}
		if len(eventsList) > 0 && (previousMetrics == nil || serialized != *previousMetrics) {
			if err := s.KV.Set(EventsKey, serialized); err != nil {
				return fail()
			}
			migratedMetrics = &serialized
			migratedMetricsWritten = true
		}
		s.checkpointDone = true
	}

	previous := s.State
	oldManifest := previous.Manifest
	rawOut, updatedNext, err := commitGenerationsDeps(s.KV, &previous, next, raw, deps)
	if err != nil {
		canRetry := isQuotaError(err) && s.KV.Get(EventsKey) != nil && !s.NeedsMigration
		if !canRetry {
			return fail()
		}
		// JS clearMetrics() then one retry of the commit.
		if s.Metrics != nil {
			s.Metrics.Clear()
		} else {
			s.KV.Remove(EventsKey)
		}
		rawOut, updatedNext, err = commitGenerationsDeps(s.KV, &previous, next, raw, deps)
		if err != nil {
			return fail()
		}
	}

	s.NeedsMigration = false
	s.State = updatedNext
	outCopy := rawOut
	s.LoadedRaw = &outCopy

	// Post-commit cleanup (JS guards this behind navigator.locks; the Go
	// domain has no locks concept and always cleans here). Errors are
	// ignored because the root has already been committed.
	if reset {
		s.KV.Remove(CheckpointKey)
	}
	shrank := false
	for _, oldItem := range oldManifest {
		found := false
		for _, item := range updatedNext.Manifest {
			if item.Key == oldItem.Key {
				found = true
				break
			}
		}
		if !found {
			shrank = true
			break
		}
	}
	if reset || shrank {
		CleanGenerations(s.KV, updatedNext.Manifest)
	}
	s.callHook(s.ClearError)
	return true
}

// ReadStorageChange reloads state when the main record changed in another
// tab (JS readStorageChange). On a load failure it returns false and the
// previous state is preserved.
func (s *Store) ReadStorageChange() bool {
	if s.KV == nil {
		return false
	}
	deps := resolveDeps(s.Deps)
	raw := s.KV.Get(MainKey)

	// Future-schema detection short-circuits like JS detectFutureData.
	if raw != nil {
		if parsedAny, err := decodeJSONAny(*raw); err == nil {
			if parsed, isMap := asMap(parsedAny); isMap {
				if isFutureRecord(parsed) {
					firstDetection := s.Future == nil
					s.Future = &FutureData{Raw: *raw, Legacy: false, Parsed: parsed}
					s.Broken = true
					if s.Metrics != nil {
						s.Metrics.Suspend(true)
					}
					s.callHook(s.OnFutureData)
					if firstDetection {
						s.State = FreshState(deps)
						s.State.Filter = "all"
					}
					s.showError(msgFutureData)
					return false
				}
			}
		} else {
			// JS propagates the parse error; the app marks the store
			// broken. Mirror the end state here.
			s.Broken = true
			return false
		}
	}

	result := LoadState(s.KV, deps)
	if result.Broken {
		if result.Future != nil {
			s.Future = result.Future
			s.Broken = true
			if s.Metrics != nil {
				s.Metrics.Suspend(true)
			}
			s.callHook(s.OnFutureData)
		} else {
			s.Broken = true
		}
		return false
	}
	s.State = result.State
	s.Broken = false
	s.NeedsMigration = result.NeedsMigrationSave
	s.Future = nil
	s.LoadedRaw = result.LoadedRaw
	s.checkpointDone = false
	if s.Metrics != nil {
		s.Metrics.Suspend(false)
	}
	return true
}

// CleanAfterLoad removes stale generations unless migration is pending or
// the store is broken (JS cleanAfterLoad).
func (s *Store) CleanAfterLoad() {
	if s.Broken || s.LoadedRaw == nil || s.NeedsMigration {
		return
	}
	CleanGenerations(s.KV, s.State.Manifest)
}
