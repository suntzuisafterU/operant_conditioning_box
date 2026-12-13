package eventlog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// jsonFloat is a float64 that marshals to JSON with Python-compatible Infinity/NaN literals.
type jsonFloat float64

// kv is a single key-value pair for an ordered map.
type kv struct {
	key string
	val interface{}
}

// orderedMap serializes to a JSON object preserving insertion order.
type orderedMap []kv

func (om orderedMap) toMap() map[string]interface{} {
	return map[string]interface{}{"\x00ordered": om}
}

// MarshalStats marshals the top-level stats map with 2-space indentation,
// matching Python's json.dumps(..., indent=2).
func MarshalStats(stats map[string]interface{}) ([]byte, error) {
	if errVal, ok := stats["error"]; ok {
		b, err := json.Marshal(map[string]interface{}{"error": errVal})
		return b, err
	}
	topLevel := orderedMap{
		{"session_metadata", stats["session_metadata"]},
		{"overall_aggregate", stats["overall_aggregate"]},
		{"per_trial_data", stats["per_trial_data"]},
		{"spatial_by_pad", stats["spatial_by_pad"]},
		{"temporal_over_time", stats["temporal_over_time"]},
		{"distribution", stats["distribution"]},
	}
	var buf bytes.Buffer
	if err := writeValue(&buf, topLevel, 0, "  "); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// MarshalMultiStats marshals a filename→stats map preserving argument order.
func MarshalMultiStats(results map[string]map[string]interface{}, order []string) ([]byte, error) {
	pairs := make(orderedMap, len(order))
	for i, filename := range order {
		inner, err := MarshalStats(results[filename])
		if err != nil {
			return nil, err
		}
		pairs[i] = kv{filename, json.RawMessage(inner)}
	}
	var buf bytes.Buffer
	if err := writeValue(&buf, pairs, 0, "  "); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeValue(buf *bytes.Buffer, v interface{}, depth int, indent string) error {
	switch val := v.(type) {
	case orderedMap:
		return writeOrderedMap(buf, val, depth, indent)

	case map[string]interface{}:
		if om, ok := val["\x00ordered"]; ok {
			return writeValue(buf, om, depth, indent)
		}
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		om := make(orderedMap, len(keys))
		for i, k := range keys {
			om[i] = kv{k, val[k]}
		}
		return writeOrderedMap(buf, om, depth, indent)

	case []map[string]interface{}:
		return writeSliceMaps(buf, val, depth, indent)

	case json.RawMessage:
		buf.Write(val)
		return nil

	case jsonFloat:
		f := float64(val)
		switch {
		case math.IsInf(f, 1):
			buf.WriteString("Infinity")
		case math.IsInf(f, -1):
			buf.WriteString("-Infinity")
		case math.IsNaN(f):
			buf.WriteString("NaN")
		default:
			b, err := json.Marshal(f)
			if err != nil {
				return err
			}
			buf.Write(b)
		}
		return nil

	case nil:
		buf.WriteString("null")
		return nil

	default:
		b, err := json.Marshal(val)
		if err != nil {
			return fmt.Errorf("marshal %T: %w", val, err)
		}
		buf.Write(b)
		return nil
	}
}

func writeOrderedMap(buf *bytes.Buffer, om orderedMap, depth int, indent string) error {
	if len(om) == 0 {
		buf.WriteString("{}")
		return nil
	}
	buf.WriteString("{\n")
	childIndent := strings.Repeat(indent, depth+1)
	closeIndent := strings.Repeat(indent, depth)
	for i, pair := range om {
		buf.WriteString(childIndent)
		keyBytes, err := json.Marshal(pair.key)
		if err != nil {
			return err
		}
		buf.Write(keyBytes)
		buf.WriteString(": ")
		if err := writeValue(buf, pair.val, depth+1, indent); err != nil {
			return err
		}
		if i < len(om)-1 {
			buf.WriteByte(',')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString(closeIndent)
	buf.WriteByte('}')
	return nil
}

func writeSliceMaps(buf *bytes.Buffer, items []map[string]interface{}, depth int, indent string) error {
	if len(items) == 0 {
		buf.WriteString("[]")
		return nil
	}
	buf.WriteString("[\n")
	childIndent := strings.Repeat(indent, depth+1)
	closeIndent := strings.Repeat(indent, depth)
	for i, item := range items {
		buf.WriteString(childIndent)
		if err := writeValue(buf, item, depth+1, indent); err != nil {
			return err
		}
		if i < len(items)-1 {
			buf.WriteByte(',')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString(closeIndent)
	buf.WriteByte(']')
	return nil
}

func intToStr(n int) string {
	return strconv.Itoa(n)
}
