// Package web はモックアップ（画面）の配信を担う。
//
// 2つの経路を両立させる:
//
//  1. 開発時: リポジトリ直下の mockup/ をディスクから配信（編集が即反映される）
//  2. 配布時: go/internal/web/static にコピーした内容を //go:embed で埋め込む
//     （ビルドスクリプトが mockup/ をコピーする。MIGRATION_GO.md P6）
//
// Go の //go:embed は親ディレクトリを参照できないため、コピーが必要になる。
// static/ はビルド時のみ使うので、Git では中身を追跡しない（.gitkeep だけ残す）。
package web

import (
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
)

//go:embed all:static
var embedded embed.FS

// Handler は画面を配信する http.Handler を返す。
//
// dir が実在すればディスクから、無ければ埋め込みから配信する。
// Python 版は `StaticFiles(directory=..., html=True)` 相当（ディレクトリ要求時に index.html）。
func Handler(dir string) http.Handler {
	if dir != "" {
		if _, err := os.Stat(path.Join(dir, "index.html")); err == nil {
			return http.FileServer(http.Dir(dir))
		}
	}
	return http.FileServer(embeddedFS())
}

// embeddedFS は埋め込みから static/ を root として返す。
// 中身が空（.gitkeep のみ）の場合は 404 を返す通常の FileServer になる。
func embeddedFS() http.FileSystem {
	sub, err := fs.Sub(embedded, "static")
	if err != nil {
		return http.FS(emptyFS{})
	}
	return http.FS(sub)
}

type emptyFS struct{}

func (emptyFS) Open(string) (fs.File, error) {
	return nil, errors.New("静的ファイルが埋め込まれていません")
}

// LooksLikeStatic は「画面のリクエストか API のリクエストか」を判定する。
// API は /api/v1 配下と /health のみなので、それ以外は静的配信に回す。
func LooksLikeStatic(r *http.Request) bool {
	p := r.URL.Path
	if strings.HasPrefix(p, "/api/") {
		return false
	}
	if p == "/health" {
		return false
	}
	// 拡張子を持つもの、または index.html 系
	return true
}
