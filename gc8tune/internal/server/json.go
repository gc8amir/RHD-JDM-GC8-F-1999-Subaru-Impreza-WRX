package server

import (
	"encoding/json"
	"math"
	"net/http"
	"reflect"
	"strconv"
	"strings"
)

// Floats is a list of numbers that may contain "no value" (NaN). JSON has no
// NaN, so missing values are written as null.
type Floats []float64

// MarshalJSON implements json.Marshaler.
func (f Floats) MarshalJSON() ([]byte, error) {
	if f == nil {
		return []byte("null"), nil
	}
	b := make([]byte, 0, len(f)*8+2)
	b = append(b, '[')
	for i, v := range f {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendNumber(b, v)
	}
	return append(b, ']'), nil
}

func appendNumber(b []byte, v float64) []byte {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return append(b, "null"...)
	}
	// Seven significant digits are more than any sensor or map carries and
	// keep large logs compact.
	return strconv.AppendFloat(b, v, 'g', 7, 64)
}

// Matrix is a table of numbers with the same null convention.
type Matrix [][]float64

// MarshalJSON implements json.Marshaler.
func (m Matrix) MarshalJSON() ([]byte, error) {
	if m == nil {
		return []byte("null"), nil
	}
	b := []byte{'['}
	for i, row := range m {
		if i > 0 {
			b = append(b, ',')
		}
		rb, _ := Floats(row).MarshalJSON()
		if row == nil {
			rb = []byte("[]")
		}
		b = append(b, rb...)
	}
	return append(b, ']'), nil
}

var marshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()

// plain converts any value into maps, slices and scalars that encoding/json
// can always encode: NaN and infinities become null. The analysis packages
// use NaN for "no data" freely, and a single one would otherwise make the
// whole response fail.
func plain(v reflect.Value) any {
	if !v.IsValid() {
		return nil
	}
	if v.Kind() != reflect.Pointer && v.Kind() != reflect.Interface && v.Type().Implements(marshalerType) {
		if v.Kind() == reflect.Slice && v.IsNil() {
			return nil
		}
		b, err := v.Interface().(json.Marshaler).MarshalJSON()
		if err != nil {
			return nil
		}
		return json.RawMessage(b)
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil
		}
		if v.Type().Implements(marshalerType) {
			b, err := v.Interface().(json.Marshaler).MarshalJSON()
			if err != nil {
				return nil
			}
			return json.RawMessage(b)
		}
		return plain(v.Elem())
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		return f
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			return []any{}
		}
		if v.Type().Elem().Kind() == reflect.Float64 {
			out := make(Floats, v.Len())
			for i := range out {
				out[i] = v.Index(i).Float()
			}
			b, _ := out.MarshalJSON()
			return json.RawMessage(b)
		}
		out := make([]any, v.Len())
		for i := range out {
			out[i] = plain(v.Index(i))
		}
		return out
	case reflect.Map:
		out := map[string]any{}
		it := v.MapRange()
		for it.Next() {
			k := it.Key()
			var ks string
			switch k.Kind() {
			case reflect.String:
				ks = k.String()
			case reflect.Int, reflect.Int64, reflect.Int32:
				ks = strconv.FormatInt(k.Int(), 10)
			default:
				continue
			}
			out[ks] = plain(it.Value())
		}
		return out
	case reflect.Struct:
		out := map[string]any{}
		embedded := map[string]any{}
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.Anonymous && strings.Split(f.Tag.Get("json"), ",")[0] == "" {
				// An embedded struct contributes its fields to this
				// object, as encoding/json does. Fields of the outer
				// struct win over embedded ones of the same name.
				fv := v.Field(i)
				for fv.Kind() == reflect.Pointer && !fv.IsNil() {
					fv = fv.Elem()
				}
				if fv.Kind() == reflect.Struct && !fv.Type().Implements(marshalerType) {
					if m, ok := plain(fv).(map[string]any); ok {
						for k, x := range m {
							if _, dup := embedded[k]; !dup {
								embedded[k] = x
							}
						}
					}
					continue
				}
			}
			if !f.IsExported() {
				continue
			}
			name := f.Name
			omit := false
			if tag, ok := f.Tag.Lookup("json"); ok {
				parts := strings.Split(tag, ",")
				if parts[0] == "-" {
					continue
				}
				if parts[0] != "" {
					name = parts[0]
				}
				for _, p := range parts[1:] {
					if p == "omitempty" {
						omit = true
					}
				}
			}
			fv := v.Field(i)
			if omit && fv.IsZero() {
				continue
			}
			out[name] = plain(fv)
		}
		for k, x := range embedded {
			if _, own := out[k]; !own {
				out[k] = x
			}
		}
		return out
	}
	return v.Interface()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(plain(reflect.ValueOf(v)))
	if err != nil {
		http.Error(w, `{"error":"could not encode the response"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	w.Write(b)
}

// fail sends an error the user interface shows as is.
func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}
