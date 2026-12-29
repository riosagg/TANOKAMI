package store

// Python 互換の JSON シリアライズ。
//
// Python の `json.dumps(value, ensure_ascii=False)` は既定で区切りに
// `", "` と `": "` を使う（スペース入り）。DB に保存する文字列まで
// 差分が出ると P5 で落ちるため、同じ表記で保存する。

import (
	"encoding/json"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// pyJSON は Python の json.dumps(value, ensure_ascii=False) 相当の文字列を返す。
func pyJSON(value any) string {
	var b strings.Builder
	writePyJSON(&b, value)
	return b.String()
}

func writePyJSON(b *strings.Builder, value any) {
	switch v := value.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if v {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		b.WriteString(pyJSONString(v))
	case int64:
		b.WriteString(strconv.FormatInt(v, 10))
	case int:
		b.WriteString(strconv.Itoa(v))
	case float64:
		b.WriteString(pyJSONFloat(v))
	case []string:
		b.WriteString("[")
		for i, item := range v {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(pyJSONString(item))
		}
		b.WriteString("]")
	case []float64:
		b.WriteString("[")
		for i, item := range v {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(pyJSONFloat(item))
		}
		b.WriteString("]")
	case []any:
		b.WriteString("[")
		for i, item := range v {
			if i > 0 {
				b.WriteString(", ")
			}
			writePyJSON(b, item)
		}
		b.WriteString("]")
	default:
		// 想定外の型はリフレクションで汎用に扱う。
		// **ここで encoding/json に落とすと区切りが詰まる**（`{"a":[1,2]}`）ので、
		// map / slice は自前で展開する。
		if writePyJSONReflect(b, reflect.ValueOf(value)) {
			return
		}
		if buf, err := json.Marshal(value); err == nil {
			b.Write(buf)
		} else {
			b.WriteString("null")
		}
	}
}

// writePyJSONReflect は map / slice / 配列を Python 互換の区切りで書く。
// 扱えなければ false を返す。
func writePyJSONReflect(b *strings.Builder, rv reflect.Value) bool {
	if !rv.IsValid() {
		b.WriteString("null")
		return true
	}
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return false
		}
		// Go の map は挿入順を持たないため、文字列キーの保存順を固定する。
		keys := rv.MapKeys()
		sort.Slice(keys, func(i, j int) bool {
			return keys[i].String() < keys[j].String()
		})
		b.WriteString("{")
		for i, key := range keys {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(pyJSONString(key.String()))
			b.WriteString(": ")
			writePyJSON(b, rv.MapIndex(key).Interface())
		}
		b.WriteString("}")
		return true
	case reflect.Slice, reflect.Array:
		b.WriteString("[")
		for i := 0; i < rv.Len(); i++ {
			if i > 0 {
				b.WriteString(", ")
			}
			if !writePyJSONReflect(b, rv.Index(i)) {
				return false
			}
		}
		b.WriteString("]")
		return true
	case reflect.Float32, reflect.Float64:
		b.WriteString(pyJSONFloat(rv.Float()))
		return true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		b.WriteString(strconv.FormatInt(rv.Int(), 10))
		return true
	case reflect.String:
		b.WriteString(pyJSONString(rv.String()))
		return true
	case reflect.Bool:
		if rv.Bool() {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
		return true
	case reflect.Interface, reflect.Ptr:
		if rv.IsNil() {
			b.WriteString("null")
			return true
		}
		return writePyJSONReflect(b, rv.Elem())
	}
	return false
}

// pyJSONString は JSON 文字列リテラル（エスケープは最小限）。
func pyJSONString(text string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range text {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				b.WriteString(`\u`)
				b.WriteString(strings.ToLower(pad4(strconv.FormatInt(int64(r), 16))))
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// pyJSONFloat は Python の repr(float) に寄せた表記。
func pyJSONFloat(v float64) string {
	text := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(text, ".eE") {
		text += ".0"
	}
	return text
}

func pad4(text string) string {
	for len(text) < 4 {
		text = "0" + text
	}
	return text
}
