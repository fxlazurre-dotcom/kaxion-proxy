package modules

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// FindSetting looks up a setting by key or label, ignoring case, spaces,
// underscores and dashes. It is used by the in-game config forms and commands.
func FindSetting(settings []Setting, key string) (Setting, bool) {
	return findSetting(settings, key)
}

func findSetting(settings []Setting, key string) (Setting, bool) {
	want := normalizeName(key)
	for _, s := range settings {
		if normalizeName(s.Key) == want || normalizeName(s.Label) == want {
			return s, true
		}
	}
	return Setting{}, false
}

// coerce validates raw against the setting definition and converts it to the
// canonical Go type (bool, int, float64, string). Numeric values are clamped to
// [Min, Max] when the range is set (Max > Min).
func coerce(s Setting, raw any) (any, error) {
	switch s.Type {
	case TypeBool:
		switch v := raw.(type) {
		case bool:
			return v, nil
		case string:
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "true", "on", "1", "yes":
				return true, nil
			case "false", "off", "0", "no":
				return false, nil
			}
		case float64:
			return v != 0, nil
		case int:
			return v != 0, nil
		}
		return nil, fmt.Errorf("%s must be true/false (on/off)", s.Key)

	case TypeInt, TypeFloat:
		var f float64
		switch v := raw.(type) {
		case float64:
			f = v
		case float32:
			f = float64(v)
		case int:
			f = float64(v)
		case int64:
			f = float64(v)
		case json.Number:
			parsed, err := v.Float64()
			if err != nil {
				return nil, fmt.Errorf("%s must be a number", s.Key)
			}
			f = parsed
		case string:
			parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			if err != nil {
				return nil, fmt.Errorf("%s must be a number", s.Key)
			}
			f = parsed
		default:
			return nil, fmt.Errorf("%s must be a number", s.Key)
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("%s must be a finite number", s.Key)
		}
		if s.Type == TypeInt {
			f = math.Round(f)
		}
		if s.Max > s.Min {
			if f < s.Min {
				f = s.Min
			}
			if f > s.Max {
				f = s.Max
			}
		}
		if s.Type == TypeInt {
			return int(f), nil
		}
		return f, nil

	case TypeEnum:
		switch v := raw.(type) {
		case string:
			for _, opt := range s.Options {
				if strings.EqualFold(strings.TrimSpace(v), opt) {
					return opt, nil
				}
			}
			if idx, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && idx >= 0 && idx < len(s.Options) {
				return s.Options[idx], nil
			}
		case float64:
			if idx := int(v); idx >= 0 && idx < len(s.Options) {
				return s.Options[idx], nil
			}
		case int:
			if v >= 0 && v < len(s.Options) {
				return s.Options[v], nil
			}
		}
		return nil, fmt.Errorf("%s must be one of: %s", s.Key, strings.Join(s.Options, ", "))

	case TypeString:
		if v, ok := raw.(string); ok {
			return v, nil
		}
		return fmt.Sprintf("%v", raw), nil
	}
	return nil, fmt.Errorf("unsupported setting type for %s", s.Key)
}

// FormatValue renders a setting value for chat replies and the TUI.
func FormatValue(v any) string {
	switch n := v.(type) {
	case float64:
		return strconv.FormatFloat(n, 'g', 6, 64)
	case float32:
		return strconv.FormatFloat(float64(n), 'g', 6, 32)
	case bool:
		if n {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprintf("%v", v)
	}
}

// SummarizeValues renders "key=value key=value" for all settings in order.
func SummarizeValues(settings []Setting, vals map[string]any) string {
	if len(settings) == 0 {
		return ""
	}
	parts := make([]string, 0, len(settings))
	for _, s := range settings {
		parts = append(parts, s.Key+"="+FormatValue(vals[s.Key]))
	}
	return strings.Join(parts, " ")
}
