package api

// JSON の読み書き補助。

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// marshalNoEscape は HTML エスケープなしの JSON 文字列を返す（Python と同じ表記）。
func marshalNoEscape(value any) (string, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	out := buf.String()
	// Encoder は末尾に改行を足すので落とす
	if len(out) > 0 && out[len(out)-1] == '\n' {
		out = out[:len(out)-1]
	}
	return out, nil
}

// sprintf は fmt.Sprintf の短縮（呼び出しを読みやすくするため）。
func sprintf(format string, args ...any) string {
	return fmt.Sprintf(format, args...)
}

// readJSONBody はリクエスト本文を JSON として読む。
//
// Python 版は `Body(...)` で受けて `isinstance(payload, dict)` を検査する。
// 本文が空・壊れている場合も 422 にする（FastAPI と同じ扱い）。
// maxJSONBodyBytes は JSON 本文の上限（セキュリティレビュー指摘7）。
//
// デコード前に制限しないと、巨大な配列や Base64 を丸ごとメモリに載せてから
// 件数検証に入るため、計測受付・画面閲覧と同じプロセスが停止し得る。
const maxJSONBodyBytes = 16 << 20 // 16 MiB

func readJSONBody(r *http.Request) (any, error) {
	return decodeJSONBody(r, false)
}

// Only endpoints that explicitly accept an omitted body may default it to {}.
func decodeJSONBody(r *http.Request, allowEmpty bool) (any, error) {
	// 本文のサイズをデコード前に制限する。
	// 超えた場合は MaxBytesError になり、呼び出し側で 413 として扱う。
	tooLarge := detailStringError{status: http.StatusRequestEntityTooLarge, message: "リクエストが大きすぎます（上限 16 MiB）。"}
	if r.ContentLength > maxJSONBodyBytes {
		return nil, tooLarge
	}
	if r.Body == nil {
		r.Body = http.NoBody
	}
	r.Body = http.MaxBytesReader(nil, r.Body, maxJSONBodyBytes)
	var payload any
	var input io.Reader = r.Body
	if allowEmpty {
		reader := bufio.NewReader(r.Body)
		if _, err := reader.Peek(1); err == io.EOF {
			return map[string]any{}, nil
		}
		input = reader
	}
	decoder := json.NewDecoder(input)
	decoder.UseNumber()
	err := decoder.Decode(&payload)
	if err == nil {
		// A single JSON document may only be followed by whitespace.
		_, err = decoder.Token()
		if err == io.EOF {
			return convertJSONNumbers(payload), nil
		}
	}
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		return nil, tooLarge
	}
	return nil, detailStringError{message: "JSON オブジェクトを送信してください。"}
}

// convertJSONNumbers は json.Number を int64 / float64 に変換する。
//
// Python は整数と小数を区別するので、`1` は int、`1.5` は float として扱う。
// この区別が検証メッセージ（「整数で指定してください」）に影響する。
func convertJSONNumbers(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = convertJSONNumbers(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = convertJSONNumbers(item)
		}
		return out
	case json.Number:
		text := v.String()
		// 小数点・指数を含まなければ整数
		isInt := true
		for _, ch := range text {
			if ch == '.' || ch == 'e' || ch == 'E' {
				isInt = false
				break
			}
		}
		if isInt {
			if parsed, err := v.Int64(); err == nil {
				return parsed
			}
		}
		if parsed, err := v.Float64(); err == nil {
			return parsed
		}
		return text
	}
	return value
}
