package journal

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// BackupPacket is the decoded form of a backup file (decodeBackup result).
type BackupPacket struct {
	Incoming      State
	IncomingObj   map[string]any
	Events        []any
	Digest        string
	DecisionsOnly bool
	Legacy        bool
}

func schemaVersionIs(obj map[string]any, version float64) bool {
	v, ok := numVal(obj["schemaVersion"])
	return ok && v == version
}

func isNullKey(obj map[string]any, key string) bool {
	v, present := obj[key]
	return present && v == nil
}

func truncatedJSONError(text string, err error) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var synErr *json.SyntaxError
	if errors.As(err, &synErr) {
		// Genuine end-of-input failures only: an invalid character at the
		// final position (e.g. "\u0Z") is a syntax error, matching the JS
		// position === text.length check semantics test-for-test.
		return strings.Contains(synErr.Error(), "unexpected end of JSON input")
	}
	return false
}

// DecodeBackup mirrors decodeBackup() from js/exchange.js, including the
// recovery archive form, partial/decisions validation, canonical digest.
func DecodeBackup(text string) (BackupPacket, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		if truncatedJSONError(text, err) {
			return BackupPacket{}, errors.New("Kopia jest prawdopodobnie ucięta. Zaimportuj pełny plik z kopią.")
		}
		return BackupPacket{}, errors.New("Nieprawidłowa składnia JSON. Sprawdź treść kopii lub wybierz plik.")
	}
	// Trailing data is a syntax error in JSON.parse.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return BackupPacket{}, errors.New("Nieprawidłowa składnia JSON. Sprawdź treść kopii lub wybierz plik.")
		}
		if truncatedJSONError(text, err) {
			return BackupPacket{}, errors.New("Kopia jest prawdopodobnie ucięta. Zaimportuj pełny plik z kopią.")
		}
		return BackupPacket{}, errors.New("Nieprawidłowa składnia JSON. Sprawdź treść kopii lub wybierz plik.")
	}
	backup, isMap := asMap(parsed)
	if !isMap {
		return BackupPacket{}, errors.New("Nieobsługiwana wersja danych. Nie zmieniono lokalnych danych.")
	}

	// Technical logs are not an interval backup; reject before any migration.
	if format, _ := strVal(backup["format"]); format == "technical-logs/v1" {
		return BackupPacket{}, errors.New("To jest plik logów technicznych. To nie jest kopią interwałów.")
	}

	// Recovery archive form.
	if format, _ := strVal(backup["format"]); format == "journal-recovery/v1" {
		transformed, err := decodeRecoveryBackup(backup)
		if err != nil {
			return BackupPacket{}, err
		}
		backup = transformed
	}

	// Partial validation.
	if _, present := backup["partial"]; present {
		exportRange, _ := strVal(backup["exportRange"])
		exportedAt, atOk := numVal(backup["exportedAt"])
		format, _ := strVal(backup["format"])
		partialVal, _ := boolVal(backup["partial"])
		valid := partialVal &&
			(exportRange == "day" || exportRange == "since") &&
			atOk && exportedAt > 0 && ValidTime(exportedAt) &&
			schemaVersionIs(backup, 4) && format != "cluster-decisions/v1"
		if !valid {
			return BackupPacket{}, errors.New("Nieprawidłowy plik częściowej kopii.")
		}
	}
	// Decisions format validation.
	if format, _ := strVal(backup["format"]); format == "cluster-decisions/v1" {
		entriesRaw, entriesOk := asSlice(backup["entries"])
		valid := schemaVersionIs(backup, 4) &&
			isNullKey(backup, "current") && isNullKey(backup, "session") &&
			entriesOk && len(entriesRaw) == 0 && isNullKey(backup, "editor")
		if !valid {
			return BackupPacket{}, errors.New("Błędna paczka decyzji.")
		}
	}
	// v4 structural validation.
	if schemaVersionIs(backup, 4) {
		if delRaw, present := backup["deletedEntries"]; present {
			list, ok := asSlice(delRaw)
			valid := ok
			if ok {
				for _, item := range list {
					s, isStr := strVal(item)
					if !isStr || s == "" {
						valid = false
						break
					}
				}
			}
			if !valid {
				return BackupPacket{}, errors.New("Błędna lista usuniętych wpisów.")
			}
		}
		collVal, collPresent := backup["collections"]
		if !collPresent {
			collVal = nil
		}
		if err := validateCollectionsObj(collVal); err != nil {
			return BackupPacket{}, err
		}
		collObj, _ := asMap(collVal)
		dictionary := map[string]bool{}
		if clustersRaw, ok := asSlice(collObj["clusters"]); ok {
			for _, rowRaw := range clustersRaw {
				row, _ := asMap(rowRaw)
				if id, ok := strVal(row["id"]); ok {
					dictionary[id] = true
				}
			}
		}
		if classRaw, ok := asSlice(collObj["classifications"]); ok {
			for _, rowRaw := range classRaw {
				row, _ := asMap(rowRaw)
				if idsRaw, ok := asSlice(row["clusterIds"]); ok {
					for _, idRaw := range idsRaw {
						id, _ := strVal(idRaw)
						if !dictionary[id] {
							return BackupPacket{}, errors.New("Przypisanie wskazuje nieznany klaster.")
						}
					}
				}
			}
		}
		manifestItems, manifestOk := asSlice(backup["manifest"])
		if !manifestOk {
			return BackupPacket{}, errors.New("Niekompletna kopia v4.")
		}
		manifestNames := map[string]bool{}
		for _, itemRaw := range manifestItems {
			item, _ := asMap(itemRaw)
			name, _ := strVal(item["name"])
			manifestNames[name] = true
			if _, has := collObj[name]; !has {
				return BackupPacket{}, errors.New("Niekompletna kopia v4.")
			}
		}
		for name := range collObj {
			if !manifestNames[name] {
				return BackupPacket{}, errors.New("Niekompletna kopia v4.")
			}
		}
	}

	deps := RealDeps()
	migrated, err := MigrateObject(backup, deps)
	if err != nil {
		return BackupPacket{}, err
	}
	incomingObj := copyObj(migrated)
	delete(incomingObj, "localTransfer")

	incoming, err := StateFromGeneric(incomingObj)
	if err != nil {
		return BackupPacket{}, err
	}

	// Events: readMetricArray((schemaVersion ?? version) >= 3 ? events : [])
	versionForEvents := float64(0)
	if v, ok := numVal(backup["schemaVersion"]); ok {
		versionForEvents = v
	} else if v, ok := numVal(backup["version"]); ok {
		versionForEvents = v
	}
	var eventsRaw any
	if versionForEvents >= 3 {
		eventsRaw = backup["events"]
	}
	events := ReadMetricArray(eventsRaw)

	var digestIncoming map[string]any
	if schemaVersionIs(backup, 4) {
		digestIncoming = incomingObj
	} else {
		digestIncoming = LegacyStateObj(incomingObj)
	}
	digest := sha256Hex(canonicalStringify(map[string]any{
		"incoming": digestIncoming,
		"events":   events,
	}))

	format, _ := strVal(backup["format"])
	return BackupPacket{
		Incoming:      incoming,
		IncomingObj:   incomingObj,
		Events:        events,
		Digest:        digest,
		DecisionsOnly: format == "cluster-decisions/v1",
		Legacy:        !schemaVersionIs(backup, 4),
	}, nil
}

func decodeRecoveryBackup(backup map[string]any) (map[string]any, error) {
	complete, _ := boolVal(backup["complete"])
	mainObj, mainIsMap := asMap(backup["main"])
	mainKey, _ := strVal(mainObj["key"])
	if !complete || !mainIsMap || mainKey != MainKey {
		return nil, errors.New("Niepełna kopia ratunkowa.")
	}
	rawStr, rawOk := strVal(mainObj["raw"])
	if !rawOk {
		return nil, errors.New("Niepełna kopia ratunkowa.")
	}
	mainParsed, err := decodeJSONAny(rawStr)
	if err != nil {
		return nil, err
	}
	mainMap, mainParsedIsMap := asMap(mainParsed)
	if !mainParsedIsMap {
		return nil, errors.New("Niepełna kopia ratunkowa.")
	}
	manifestItems, manifestOk := asSlice(mainMap["manifest"])
	if !manifestOk {
		return nil, errors.New("Niepełna kopia ratunkowa.")
	}
	archiveCollections, _ := asSlice(backup["collections"])
	collections := map[string]any{}
	for _, itemRaw := range manifestItems {
		item, _ := asMap(itemRaw)
		name, _ := strVal(item["name"])
		key, _ := strVal(item["key"])
		versionVal := item["version"]
		var rowRawValue any
		found := false
		for _, candidateRaw := range archiveCollections {
			candidate, _ := asMap(candidateRaw)
			cKey, _ := strVal(candidate["key"])
			cName, _ := strVal(candidate["name"])
			if cKey == key && cName == name && genericScalarEqual(candidate["version"], versionVal) {
				rowRawValue = candidate["raw"]
				found = true
				break
			}
		}
		rawValue, isStr := strVal(rowRawValue)
		if !found || !isStr {
			return nil, errors.New("Brak kolekcji " + name)
		}
		parsedRows, err := decodeJSONAny(rawValue)
		if err != nil {
			return nil, err
		}
		collections[name] = parsedRows
	}
	out := copyObj(mainMap)
	out["collections"] = collections
	if lt, ok := asMap(mainMap["localTransfer"]); ok {
		if deletedVal, present := lt["deleted"]; present {
			out["deletedEntries"] = deletedVal
		}
	}
	return out, nil
}

func genericScalarEqual(a, b any) bool {
	if af, ok := numVal(a); ok {
		bf, ok2 := numVal(b)
		return ok2 && af == bf
	}
	return a == b
}
