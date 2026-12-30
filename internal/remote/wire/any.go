package wire

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math/big"
	"reflect"
	"strconv"

	"github.com/chomosuke9/wazzapclients/internal/model"
)

// Values of a script (Backend.ScriptCall's arguments and answers, a
// Node's content): nil, bools, numbers, strings, []byte, model.Fields,
// maps, []any, model.Node and []model.Node. JSON alone would lose which
// are bytes, whole numbers or nodes, and the order of Fields, so those go
// as an object with one key that says what they are.
const (
	tagBytes  = "$bytes"
	tagInt    = "$int"
	tagBig    = "$big" // a whole number of any size, as text
	tagFields = "$fields"
	tagNode   = "$node"
	tagNodes  = "$nodes"
	tagMap    = "$map" // a map with a key like these
)

// MarshalAny writes a script's value.
func MarshalAny(v any) (jsontext.Value, error) {
	x, err := tagged(v)
	if err != nil {
		return nil, err
	}
	return json.Marshal(x, jsontext.AllowInvalidUTF8(true))
}

func tagged(v any) (any, error) {
	switch v := v.(type) {
	case nil, bool, string, float64:
		return v, nil
	case float32:
		return float64(v), nil
	case []byte:
		return map[string]any{tagBytes: v}, nil
	case *big.Int:
		if v == nil {
			return nil, nil
		}
		return map[string]any{tagBig: v.String()}, nil
	case model.Fields:
		l, err := taggedList(v)
		return map[string]any{tagFields: l}, err
	case []any:
		return taggedList(v)
	case model.Node:
		n, err := taggedNode(v)
		return map[string]any{tagNode: n}, err
	case *model.Node:
		if v == nil {
			return nil, nil
		}
		return tagged(*v)
	case []model.Node:
		l := make([]any, len(v))
		for i, n := range v {
			var err error
			if l[i], err = taggedNode(n); err != nil {
				return nil, err
			}
		}
		return map[string]any{tagNodes: l}, nil
	case map[string]any:
		m := make(map[string]any, len(v))
		for k, x := range v {
			t, err := tagged(x)
			if err != nil {
				return nil, err
			}
			m[k] = t
		}
		if len(m) == 1 {
			for k := range m {
				if len(k) > 0 && k[0] == '$' {
					return map[string]any{tagMap: m}, nil
				}
			}
		}
		return m, nil
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return map[string]any{tagInt: strconv.FormatInt(r.Int(), 10)}, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{tagInt: strconv.FormatUint(r.Uint(), 10)}, nil
	case reflect.String:
		return r.String(), nil
	case reflect.Bool:
		return r.Bool(), nil
	case reflect.Slice:
		l := make([]any, r.Len())
		for i := range l {
			var err error
			if l[i], err = tagged(r.Index(i).Interface()); err != nil {
				return nil, err
			}
		}
		return l, nil
	case reflect.Map:
		m := map[string]any{}
		for it := r.MapRange(); it.Next(); {
			if it.Key().Kind() != reflect.String {
				return nil, fmt.Errorf("a script's value can't be a %T", v)
			}
			m[it.Key().String()] = it.Value().Interface()
		}
		return tagged(m)
	}
	return nil, fmt.Errorf("a script's value can't be a %T", v)
}

func taggedList(v []any) ([]any, error) {
	l := make([]any, len(v))
	for i, x := range v {
		var err error
		if l[i], err = tagged(x); err != nil {
			return nil, err
		}
	}
	return l, nil
}

func taggedNode(n model.Node) (map[string]any, error) {
	c, err := tagged(n.Content)
	if err != nil {
		return nil, err
	}
	m := map[string]any{"tag": n.Tag}
	if n.Attrs != nil {
		m["attrs"] = n.Attrs
	}
	if c != nil {
		m["content"] = c
	}
	return m, nil
}

// UnmarshalAny reads what MarshalAny wrote. Whole numbers are int64s.
func UnmarshalAny(data []byte) (any, error) {
	var v any
	if err := json.Unmarshal(data, &v, jsontext.AllowInvalidUTF8(true)); err != nil {
		return nil, err
	}
	return untagged(v)
}

func untagged(v any) (any, error) {
	switch v := v.(type) {
	case []any:
		return untaggedList(v)
	case map[string]any:
		if len(v) == 1 {
			for k, x := range v {
				switch k {
				case tagBytes:
					var b []byte
					data, err := json.Marshal(x)
					if err == nil {
						err = json.Unmarshal(data, &b)
					}
					return b, err
				case tagInt:
					s, _ := x.(string)
					if n, err := strconv.ParseInt(s, 10, 64); err == nil {
						return n, nil
					}
					return strconv.ParseUint(s, 10, 64)
				case tagBig:
					s, _ := x.(string)
					n, ok := new(big.Int).SetString(s, 10)
					if !ok {
						return nil, fmt.Errorf("%q isn't a whole number", s)
					}
					return n, nil
				case tagFields:
					l, _ := x.([]any)
					l, err := untaggedList(l)
					return model.Fields(l), err
				case tagNode:
					return untaggedNode(x)
				case tagNodes:
					l, _ := x.([]any)
					ns := make([]model.Node, len(l))
					for i := range l {
						var err error
						if ns[i], err = untaggedNode(l[i]); err != nil {
							return nil, err
						}
					}
					return ns, nil
				case tagMap:
					m, _ := x.(map[string]any)
					return untaggedMap(m)
				}
			}
		}
		return untaggedMap(v)
	}
	return v, nil
}

func untaggedMap(m map[string]any) (any, error) {
	out := make(map[string]any, len(m))
	for k, x := range m {
		var err error
		if out[k], err = untagged(x); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func untaggedList(l []any) ([]any, error) {
	out := make([]any, len(l))
	for i, x := range l {
		var err error
		if out[i], err = untagged(x); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func untaggedNode(v any) (model.Node, error) {
	m, _ := v.(map[string]any)
	n := model.Node{}
	n.Tag, _ = m["tag"].(string)
	if as, ok := m["attrs"].(map[string]any); ok {
		n.Attrs = make(map[string]string, len(as))
		for k, x := range as {
			n.Attrs[k], _ = x.(string)
		}
	}
	c, err := untagged(m["content"])
	n.Content = c
	return n, err
}

// marshalNode and unmarshalNode write a Node inside another value
// (model.PayloadOptions), whose content is a script's value.
func marshalNode(enc *jsontext.Encoder, n model.Node) error {
	v, err := MarshalAny(n)
	if err != nil {
		return err
	}
	return enc.WriteValue(v)
}

func unmarshalNode(dec *jsontext.Decoder, n *model.Node) error {
	data, err := dec.ReadValue()
	if err != nil {
		return err
	}
	v, err := UnmarshalAny(data)
	if err != nil {
		return err
	}
	x, ok := v.(model.Node)
	if !ok {
		return fmt.Errorf("a node was expected, not %s", data)
	}
	*n = x
	return nil
}
