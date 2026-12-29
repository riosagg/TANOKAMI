package store

// 時刻ユーティリティ（writes.go / schema.go から使う）。
//
// timeutil パッケージを import すると循環する可能性があるため、
// ここでは time パッケージだけを使う。

import "time"

// timeNowMillis は現在時刻を epoch ミリ秒で返す。
func timeNowMillis() int64 {
	return time.Now().UnixMilli()
}

// dateText は `YYYY-MM-DD`（Asia/Tokyo）を返す。
//
// store から timeutil を import すると循環するため、ここで最小限を実装する。
// タイムゾーンは timeutil と同じく Asia/Tokyo 固定。
func dateText(ms int64) string {
	loc, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		loc = time.FixedZone("Asia/Tokyo", 9*60*60)
	}
	return time.UnixMilli(ms).In(loc).Format("2006-01-02")
}
