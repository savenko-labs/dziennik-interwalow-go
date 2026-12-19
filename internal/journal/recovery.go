package journal

import (
	"strings"
)

// RecoveryArchive mirrors captureRecovery() output (js/recovery.js).
type RecoveryArchive struct {
	Format      string               `json:"format"`
	Main        RecoveryMain         `json:"main"`
	Collections []RecoveryCollection `json:"collections"`
	Complete    bool                 `json:"complete"`
	Issues      []string             `json:"issues"`
}

// RecoveryMain is the archive's copy of the main state record.
type RecoveryMain struct {
	Key string  `json:"key"`
	Raw *string `json:"raw"`
}

// RecoveryCollection is one manifest generation copy in the archive.
type RecoveryCollection struct {
	Name    string  `json:"name"`
	Version int     `json:"version"`
	Key     string  `json:"key"`
	Raw     *string `json:"raw"`
}

// CaptureRecovery copies the main record and every manifest generation raw
// value (js/recovery.js captureRecovery).
//
// Deviation from JS: captureRecovery throws when the main record changes
// during the read; this Go signature cannot return an error, so that
// condition is reported as an issue (Complete=false) instead of throwing.
func CaptureRecovery(kv KV) RecoveryArchive {
	archive := RecoveryArchive{
		Format:      "journal-recovery/v1",
		Collections: []RecoveryCollection{},
		Issues:      []string{},
	}
	var rawPtr *string
	if kv != nil {
		rawPtr = kv.Get(MainKey)
	}
	archive.Main = RecoveryMain{Key: MainKey, Raw: rawStringCopy(rawPtr)}

	var manifestAny any
	manifestOK := false
	if rawPtr != nil {
		if parsed, err := decodeJSONAny(*rawPtr); err == nil {
			if m, ok := asMap(parsed); ok {
				if mv, present := m["manifest"]; present {
					if _, isSlice := asSlice(mv); isSlice {
						manifestAny = mv
						manifestOK = true
					}
				}
			}
		}
	}
	if !manifestOK {
		archive.Issues = append(archive.Issues, "Brak poprawnej listy kolekcji.")
	} else {
		items, _ := asSlice(manifestAny)
		names := map[string]bool{}
		keys := map[string]bool{}
		for _, itemRaw := range items {
			item, isMap := asMap(itemRaw)
			name, nameOk := strVal(item["name"])
			versionF, versionOk := numVal(item["version"])
			key, keyOk := strVal(item["key"])
			_, versionIsSafe := safeIntVal(item["version"])
			if !isMap || !nameOk || name == "" || !versionOk || !versionIsSafe || versionF < 1 ||
				!keyOk || !strings.HasPrefix(key, DataPrefix) || keys[key] || names[name] {
				archive.Issues = append(archive.Issues, "Nieprawidłowa lub powtórzona pozycja manifestu.")
				continue
			}
			names[name] = true
			keys[key] = true
			value := kv.Get(key)
			archive.Collections = append(archive.Collections, RecoveryCollection{
				Name:    name,
				Version: int(versionF),
				Key:     key,
				Raw:     rawStringCopy(value),
			})
			if value == nil {
				archive.Issues = append(archive.Issues, "Brakuje kolekcji "+name+" ("+key+").")
			}
		}
	}

	if kv != nil {
		again := kv.Get(MainKey)
		if !rawEqual(again, rawPtr) {
			archive.Issues = append(archive.Issues, "Zapis zmienił się podczas odczytu. Powtórz eksport.")
		}
	}
	archive.Complete = len(archive.Issues) == 0
	return archive
}
