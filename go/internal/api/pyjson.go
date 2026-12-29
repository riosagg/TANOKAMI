package api

import (
	"math"
	"reflect"
	"strconv"
	"strings"
)

// pyFloat は「Python が float として JSON に出す値」を表す。
//
// Go の encoding/json は 40.0 を "40" と書くが、Python は "40.0" と書く。
// DB の REAL 列や計算結果は Python 側でも float なので、そのまま出すと
// 応答が1バイト違い、差分検証（MIGRATION_GO.md P5）で落ちる。
type pyFloat float64

// MarshalJSON は Python の repr(float) に近い表記で出す。
func (f pyFloat) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		// Python の json.dumps も inf/nan は例外。応答は null にする。
		return []byte("null"), nil
	}
	text := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(text, ".eE") {
		text += ".0"
	}
	return []byte(text), nil
}

// pythonize は応答を Python の JSON 表記に合わせるため、
// float64 を pyFloat に置き換えながら複製する。
//
// これが無いと `40` と `40.0` の差で全ルートが差分になる。
func pythonize(v any) any {
	if v == nil {
		return nil
	}
	switch value := v.(type) {
	case float64:
		return pyFloat(value)
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			out[key] = pythonize(item)
		}
		return out
	case map[string]string:
		return value
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = pythonize(item)
		}
		return out
	case []map[string]any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = pythonize(item)
		}
		return out
	case []float64:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = pyFloat(item)
		}
		return out
	case []string, []int, string, int, int64, bool:
		return value
	}

	// 構造体（pydanticError など）はそのまま返す。
	// map に変換すると **キーの並び順がランダムになり**、Python の
	// `{"type","loc","msg","input","ctx"}` という順序と食い違う。
	// 構造体のフィールド順は宣言順なので、json.Marshal に任せるのが正しい。
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Struct {
		return v
	}
	return v
}

// pythonizeStruct は構造体を map にして float を変換する
// （json タグを尊重する）。
func pythonizeStruct(rv reflect.Value) any {
	typ := rv.Type()
	out := make(map[string]any, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		name := field.Name
		if tag := field.Tag.Get("json"); tag != "" {
			parts := strings.Split(tag, ",")
			if parts[0] == "-" {
				continue
			}
			if parts[0] != "" {
				name = parts[0]
			}
		}
		out[name] = pythonize(rv.Field(i).Interface())
	}
	return out
}
