package api

// 入力検証の共通部品（Python 版 main.py の該当関数と同じ判定・同じ文言）。
//
// **エラーメッセージの文言まで一致させる**こと。差分検証で 422 の detail を
// 比較するため、1文字違うと落ちる。

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"tanokami/internal/config"
	"tanokami/internal/timeutil"
)

var (
	deviceIDRe   = config.DeviceIDPattern
	sensorTypeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,46}$`)
	dateRe       = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	controlRe    = regexp.MustCompile("[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]")
	tagRe        = regexp.MustCompile(`[<>]`)
)

// errorList は 422 の detail に積む文字列（Python の list[str] 相当）。
type errorList struct {
	messages []string
}

func (e *errorList) add(format string, args ...any) {
	e.messages = append(e.messages, fmt.Sprintf(format, args...))
}

func (e *errorList) has() bool { return len(e.messages) > 0 }

// toError は 422 として返すエラーにする。
func (e *errorList) toError() error {
	if len(e.messages) == 0 {
		return nil
	}
	return validationError{messages: e.messages}
}

// pyTypeName は Python の type(value).__name__ に相当する名前を返す。
func pyTypeName(value any) string {
	switch value.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case string:
		return "str"
	case int64, int:
		return "int"
	case float64:
		return "float"
	case []any:
		return "list"
	case map[string]any:
		return "dict"
	}
	return fmt.Sprintf("%T", value)
}

// number は float/null のみ許可する（文字列・bool・NaN・Inf は拒否）。
func number(value any, field string, errors *errorList) *float64 {
	if value == nil {
		return nil
	}
	switch v := value.(type) {
	case bool:
		errors.add("%s: 数値または null で指定してください（bool）", field)
		return nil
	case string:
		errors.add("%s: 数値または null で指定してください（str）", field)
		return nil
	case int64:
		f := float64(v)
		return &f
	case int:
		f := float64(v)
		return &f
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			errors.add("%s: NaN / Infinity は使用できません。", field)
			return nil
		}
		return &v
	}
	errors.add("%s: 数値または null で指定してください（%s）", field, pyTypeName(value))
	return nil
}

// intOrNone は整数のみ許可する（小数は拒否）。
func intOrNone(value any, field string, errors *errorList) *int64 {
	number := number(value, field, errors)
	if number == nil {
		return nil
	}
	if *number != math.Trunc(*number) {
		errors.add("%s: 整数で指定してください。", field)
		return nil
	}
	result := int64(*number)
	return &result
}

// cleanText は短いテキスト項目を検証する。
//
// **None を返さない**設計にしてある（LESSON 2）。不正時は空文字を返し、
// エラーは errors にだけ積む。呼び出し側が nil チェックを忘れる余地をなくす。
func cleanText(value any, field string, errors *errorList) string {
	limit := 300
	if v, ok := config.TextFieldLimits[field]; ok {
		limit = v
	}
	text := strings.TrimSpace(stringOf(value))
	if text == "" {
		return ""
	}
	if len([]rune(text)) > limit {
		errors.add("%s: %d文字以内で指定してください（現在 %d 文字）。",
			field, limit, len([]rune(text)))
		return ""
	}
	if controlRe.MatchString(text) {
		errors.add("%s: 制御文字は使えません。", field)
		return ""
	}
	if tagRe.MatchString(text) {
		errors.add("%s: '<' と '>' は使えません（画面でタグとして解釈されます）。", field)
		return ""
	}
	return text
}

// stringOf は Python の str(value or "") に近い変換。
func stringOf(value any) string {
	if value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return v
	case bool:
		if v {
			return "True"
		}
		return "False"
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		if v == math.Trunc(v) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return fmt.Sprint(value)
}

// asDict は JSON オブジェクト（Python の dict）だけを受け付ける。
func asDict(payload any) (map[string]any, error) {
	dict, ok := payload.(map[string]any)
	if !ok {
		return nil, detailStringError{message: "JSON オブジェクトを送信してください。"}
	}
	return dict, nil
}

// validateDate は `YYYY-MM-DD` を検証する。
func validateDate(value any, label string) (string, error) {
	text := strings.TrimSpace(stringOf(value))
	if !dateRe.MatchString(text) {
		return "", detailStringError{message: label + ": YYYY-MM-DD 形式で指定してください。"}
	}
	parsed, ok := timeutil.Parse(text + "T00:00:00+09:00")
	if !ok {
		return "", detailStringError{message: label + ": 存在しない日付です。"}
	}
	if parsed > timeutil.NowMS()+86_400_000 {
		return "", detailStringError{message: label + ": 未来の日付は指定できません。"}
	}
	return text, nil
}

// checkSensorType は種別キーの書式と存在を検証する。
func (s *Server) checkSensorType(ctx context.Context, key any) (string, error) {
	text := strings.TrimSpace(stringOf(key))
	if !sensorTypeRe.MatchString(text) {
		return "", detailStringError{message: "sensor_type: ^[a-z0-9][a-z0-9-]{0,46}$ に一致しません。"}
	}
	rows, err := s.Store.QueryRows(ctx, "SELECT * FROM sensor_types WHERE key = ?", text)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", detailStringError{message: "sensor_type: 未登録の種別です（" + text + "）。"}
	}
	return text, nil
}

// jsonStrings は JSON 配列（文字列）を取り出す。
func jsonStrings(raw any) []string {
	text, ok := raw.(string)
	if !ok || text == "" {
		return []string{}
	}
	var parsed []any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return []string{}
	}
	out := make([]string, 0, len(parsed))
	for _, item := range parsed {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
