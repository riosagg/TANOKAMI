package store

// AsFloat は DB から来た値（int64 / float64 / PyFloat 相当）を float64 にする。
//
// SQLite の REAL 列は int64 で返ることがあるため、両方を受ける必要がある。
// 応答の JSON 表記（40 と 40.0 の違い）は api 側の pyjson.go が担う。
func AsFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	}
	return 0, false
}
