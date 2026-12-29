// Package store は SQLite へのアクセスを担う。
//
// P0 では「既存の Python 版 DB を読めること」だけを要件にしている。
// ドライバは CGO 不要の pure Go（modernc.org/sqlite）を使う。
// これにより Windows から macOS / Linux へのクロスコンパイルが、
// 追加のツールチェーン無しで成立する（MIGRATION_GO.md §2）。
package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"sync"

	_ "modernc.org/sqlite"
)

// Store は DB ハンドルを保持する。プロセス内で1つを使い回す。
type Store struct {
	db   *sql.DB
	path string
	once sync.Once
	err  error
}

// Open は DB を開く。WAL モードなど Python 版と同じ PRAGMA を適用する。
//
// 既存 DB を読むだけの場面でも PRAGMA journal_mode=WAL は書かない設定なので
// 読み取り専用でも問題ない。書き込み系を実装する P2 以降も同じ接続設定を使う。
func Open(path string) (*Store, error) {
	filename := url.URL{Path: path}
	dsn := "file:" + filename.EscapedPath() + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("sqlite を開けません: %w", err)
	}
	// 同時書き込みは SQLite 側で直列化される。接続数は控えめにしておく。
	db.SetMaxOpenConns(4)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("sqlite に接続できません: %w", err)
	}
	return &Store{db: db, path: path}, nil
}

// New は既存の *sql.DB を包む（テスト用）。
func New(db *sql.DB, path string) *Store {
	return &Store{db: db, path: path}
}

// Path は開いている DB のパスを返す（/health の db フィールド用）。
func (s *Store) Path() string { return s.path }

// Close は DB を閉じる。
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Stats は /health に出す件数をまとめて返す（Python 版 db.stats と同じ）。
type Stats struct {
	Devices    int
	Readings   int
	AlertsOpen int
}

// Stats は件数を数える。Python 版と同じく3クエリ。
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var out Stats
	row := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM devices")
	if err := row.Scan(&out.Devices); err != nil {
		return out, fmt.Errorf("devices の件数を取得できません: %w", err)
	}
	row = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM readings")
	if err := row.Scan(&out.Readings); err != nil {
		return out, fmt.Errorf("readings の件数を取得できません: %w", err)
	}
	row = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM alerts WHERE state != 'resolved'")
	if err := row.Scan(&out.AlertsOpen); err != nil {
		return out, fmt.Errorf("alerts の件数を取得できません: %w", err)
	}
	return out, nil
}

// TableNames はスキーマ検証用。既存 DB が Python 版と同じ構成かを確かめる。
func (s *Store) TableNames(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// InitSchema は新規 DB のときスキーマを作る（P2 で本実装）。
//
// P0 では「既存 DB を読む」だけなので、テーブルが無ければエラーにする。
// 配布時の初回起動でスキーマを作る処理は P6 で実装する。
func (s *Store) RequireSchema(ctx context.Context) error {
	names, err := s.TableNames(ctx)
	if err != nil {
		return err
	}
	required := map[string]bool{
		"devices": false, "readings": false, "alerts": false,
	}
	for _, name := range names {
		if _, ok := required[name]; ok {
			required[name] = true
		}
	}
	for name, found := range required {
		if !found {
			return fmt.Errorf("必須テーブルがありません: %s（新規DBの初期化は P6 で実装）", name)
		}
	}
	return nil
}
