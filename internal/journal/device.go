package journal

import (
	"encoding/json"
	"regexp"
)

// Device mirrors the object stored under DeviceKey (js/device.js). Unknown
// saved fields are preserved in Extra like JS spread of the saved record.
type Device struct {
	DeviceID string                     `json:"deviceId"`
	Role     string                     `json:"role"`
	Extra    map[string]json.RawMessage `json:"-"`
}

var deviceKnown = knownKeys("deviceId", "role")

func (d Device) MarshalJSON() ([]byte, error) {
	type Alias Device
	return marshalWithExtra((*Alias)(&d), d.Extra)
}

func (d *Device) UnmarshalJSON(data []byte) error {
	type Alias Device
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*d = Device(a)
	d.Extra = extractExtra(data, deviceKnown)
	return nil
}

var mobileUAPattern = regexp.MustCompile(`(?i)Android|iPhone|iPad|iPod|Mobile`)

func detectRole(uaMobile *bool, ua string) string {
	if uaMobile != nil {
		if *uaMobile {
			return "phone"
		}
		return "desktop"
	}
	if mobileUAPattern.MatchString(ua) {
		return "phone"
	}
	return "desktop"
}

// DeviceIDFromKV returns the stored device id when it matches the metrics
// UUID/hex patterns, otherwise a fresh 32-char hex id (js/metrics.js
// localDeviceId). The result is not persisted here.
func DeviceIDFromKV(kv KV, deps Deps) string {
	deps = resolveDeps(deps)
	if id := deviceIDFromKVRaw(kv); id != "" {
		return id
	}
	return deps.NewHexID(32)
}

// LoadDevice transliterates loadDevice() from js/device.js: reuse the saved
// deviceId/role, mint/detect missing pieces, and persist when writable and
// something changed. uaMobile is navigator.userAgentData?.mobile (nil when
// unavailable); ua is the user-agent string fallback.
func LoadDevice(kv KV, writable bool, uaMobile *bool, ua string, deps Deps) Device {
	deps = resolveDeps(deps)
	var base map[string]any
	savedIsObject := false
	var savedID, savedRole string
	if kv != nil {
		if raw := kv.Get(DeviceKey); raw != nil {
			if v, err := decodeJSONAny(*raw); err == nil {
				if m, ok := asMap(v); ok {
					base = m
					savedIsObject = true
					savedID, _ = strVal(m["deviceId"])
					savedRole, _ = strVal(m["role"])
				}
			}
		}
	}
	if base == nil {
		base = map[string]any{}
	}
	deviceID := savedID
	if deviceID == "" {
		deviceID = deps.NewUUID()
	}
	role := savedRole
	if role != "desktop" && role != "phone" {
		role = detectRole(uaMobile, ua)
	}

	device := Device{DeviceID: deviceID, Role: role}
	// Preserve unknown saved fields like the JS spread {...base, ...}.
	if savedIsObject {
		b, err := marshalNoEscape(base)
		if err == nil {
			var rawMap map[string]json.RawMessage
			if json.Unmarshal(b, &rawMap) == nil {
				delete(rawMap, "deviceId")
				delete(rawMap, "role")
				if len(rawMap) > 0 {
					device.Extra = rawMap
				}
			}
		}
	}

	changed := !savedIsObject || savedID != deviceID || savedRole != role
	if writable && kv != nil && changed {
		_ = kv.Set(DeviceKey, marshalStringNoEscape(device))
	}
	return device
}
