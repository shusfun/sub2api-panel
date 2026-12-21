package sitecall

import (
	"encoding/json"
	"errors"
	"io"
)

const (
	// maxProjectedRawSettingsBytes bounds the raw upstream JSON stream when
	// projecting settings responses that may contain large base64 site_logo blobs.
	maxProjectedRawSettingsBytes int64 = 4 << 20
	maxProjectedJSONDepth        int   = 32
)

// projectPublicMonitorSettings streams /api/v1/settings/public and retains only
// the monitor flags consumed by PoolPublicSettingsView, skipping large unused
// fields such as base64 site_logo blobs without buffering them into the payload.
func projectPublicMonitorSettings(r io.Reader) (json.RawMessage, error) {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return json.RawMessage(`{}`), nil
		}
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil, errors.New("expected json object")
	}

	var code *int64
	hasData := false
	dataNull := false
	var monitorEnabled bool
	var monitorMode string

	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, errors.New("expected json object key")
		}
		switch key {
		case "code":
			var v int64
			if err := dec.Decode(&v); err != nil {
				return nil, err
			}
			code = &v
		case "data":
			hasData = true
			dTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if dTok == nil {
				dataNull = true
				continue
			}
			dDelim, ok := dTok.(json.Delim)
			if !ok || dDelim != '{' {
				return nil, errors.New("expected data object")
			}
			for dec.More() {
				dkTok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				dk, ok := dkTok.(string)
				if !ok {
					return nil, errors.New("expected data object key")
				}
				switch dk {
				case "channel_monitor_enabled":
					var b bool
					if err := dec.Decode(&b); err != nil {
						return nil, err
					}
					monitorEnabled = b
				case "channel_monitor_mode":
					var s string
					if err := dec.Decode(&s); err != nil {
						return nil, err
					}
					monitorMode = s
				default:
					if err := skipJSONValue(dec, 1); err != nil {
						return nil, err
					}
				}
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
		case "channel_monitor_enabled":
			var b bool
			if err := dec.Decode(&b); err != nil {
				return nil, err
			}
			monitorEnabled = b
		case "channel_monitor_mode":
			var s string
			if err := dec.Decode(&s); err != nil {
				return nil, err
			}
			monitorMode = s
		default:
			if err := skipJSONValue(dec, 1); err != nil {
				return nil, err
			}
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	// Ensure no trailing garbage tokens remain.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected trailing json token")
	}

	if hasData {
		if dataNull {
			out := struct {
				Code *int64 `json:"code,omitempty"`
				Data any    `json:"data"`
			}{Code: code, Data: nil}
			return json.Marshal(out)
		}
		out := struct {
			Code *int64 `json:"code,omitempty"`
			Data struct {
				Enabled bool   `json:"channel_monitor_enabled"`
				Mode    string `json:"channel_monitor_mode"`
			} `json:"data"`
		}{Code: code}
		out.Data.Enabled = monitorEnabled
		out.Data.Mode = monitorMode
		return json.Marshal(out)
	}
	out := struct {
		Enabled bool   `json:"channel_monitor_enabled"`
		Mode    string `json:"channel_monitor_mode"`
	}{
		Enabled: monitorEnabled,
		Mode:    monitorMode,
	}
	return json.Marshal(out)
}

// projectAckEnvelope streams a mutating endpoint response and retains only the
// envelope code (plus non-null presence check for data) so echoed settings blobs
// such as base64 site_logo never inflate the Gate response payload.
func projectAckEnvelope(r io.Reader) (json.RawMessage, error) {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return json.RawMessage(`{}`), nil
		}
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil, errors.New("expected json object")
	}

	var code *int64
	hasData := false
	dataNull := false
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, errors.New("expected json object key")
		}
		switch key {
		case "code":
			var v int64
			if err := dec.Decode(&v); err != nil {
				return nil, err
			}
			code = &v
		case "data":
			hasData = true
			dTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if dTok == nil {
				dataNull = true
				continue
			}
			if dDelim, ok := dTok.(json.Delim); ok {
				if err := skipJSONContainer(dec, dDelim, 1); err != nil {
					return nil, err
				}
			}
		default:
			if err := skipJSONValue(dec, 1); err != nil {
				return nil, err
			}
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected trailing json token")
	}
	if hasData && dataNull {
		return json.Marshal(struct {
			Code *int64 `json:"code,omitempty"`
			Data any    `json:"data"`
		}{Code: code, Data: nil})
	}
	if code != nil {
		return json.Marshal(struct {
			Code int64 `json:"code"`
		}{Code: *code})
	}
	return json.RawMessage(`{}`), nil
}

// skipJSONValue consumes exactly one JSON value using bounded stack depth.
func skipJSONValue(dec *json.Decoder, depth int) error {
	if depth > maxProjectedJSONDepth {
		return errors.New("json nesting too deep")
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if delim, ok := tok.(json.Delim); ok {
		return skipJSONContainer(dec, delim, depth)
	}
	return nil
}

func skipJSONContainer(dec *json.Decoder, open json.Delim, depth int) error {
	if depth > maxProjectedJSONDepth {
		return errors.New("json nesting too deep")
	}
	var closeWant json.Delim
	switch open {
	case '{':
		closeWant = '}'
	case '[':
		closeWant = ']'
	default:
		return errors.New("unexpected json delimiter")
	}
	for dec.More() {
		if open == '{' {
			keyTok, err := dec.Token()
			if err != nil {
				return err
			}
			if _, ok := keyTok.(string); !ok {
				return errors.New("expected json object key")
			}
		}
		if err := skipJSONValue(dec, depth+1); err != nil {
			return err
		}
	}
	endTok, err := dec.Token()
	if err != nil {
		return err
	}
	if endDelim, ok := endTok.(json.Delim); !ok || endDelim != closeWant {
		return errors.New("mismatched json closing delimiter")
	}
	return nil
}
