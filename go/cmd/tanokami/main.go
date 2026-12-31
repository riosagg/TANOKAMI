package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"tanokami/internal/api"
	"tanokami/internal/config"
	"tanokami/internal/personal"
	"tanokami/internal/store"
	"tanokami/internal/web"
)

func main() {
	var (
		setup    = flag.String("personal-setup", "", "ユーザー導入用（pc / networks / lan / usb / lora / update）")
		lanIP    = flag.String("lan-ip", "", "子機受信用IPv4")
		addr     = flag.String("addr", defaultListenAddress(), "待受アドレス（LAN の例 :8000）")
		tlsCert  = flag.String("tls-cert", os.Getenv("TANOKAMI_TLS_CERT"), "HTTPS 証明書のパス")
		tlsKey   = flag.String("tls-key", os.Getenv("TANOKAMI_TLS_KEY"), "HTTPS 秘密鍵のパス")
		dbPath   = flag.String("db", "", "SQLite のパス（既定は TANOKAMI_DB か <実行ファイルと同じ場所>/data/tanokami.db）")
		mockup   = flag.String("mockup", "", "画面のディレクトリ（既定は mockup/。配布時は埋め込みを使う）")
		logLevel = flag.String("log", "info", "ログ出力（debug/info/warn/error）")
		version  = flag.Bool("version", false, "バージョンを表示して終了")
		copyTo   = flag.String("migrate-db-to", "", "受信機停止中に -db の旧DBを新しいファイルへ移行して終了")
		migrate  = flag.Bool("init-db", false, "DB のスキーマを作成して初期データを投入して終了")
		insecure = flag.Bool("insecure-no-auth", false,
			"APIキー未設定のまま非ループバックで待ち受ける（LAN の誰でも書き込める。非推奨）")
	)
	flag.Parse()

	if *copyTo != "" {
		if *dbPath == "" || *migrate || *setup != "" || store.MigrateDatabaseCopy(context.Background(), *dbPath, *copyTo) != nil {
			fmt.Fprintln(os.Stderr, "DBを移行できませんでした。受信機の停止、元のDB、未使用の出力先と空き容量を確認してください。")
			os.Exit(1)
		}
		fmt.Println("DBの移行と照合が完了しました。元のDBはそのままです。")
		return
	}
	if *setup != "" {
		if err := personal.Setup(*setup, *lanIP); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	root := personal.Root()
	if root != "" && (*addr != "127.0.0.1:8443" || *tlsCert == "" || os.Getenv("TANOKAMI_ADMIN_KEY") == "" || *insecure) {
		fmt.Fprintln(os.Stderr, "専用の起動設定を確認してください")
		os.Exit(1)
	}
	if *version {
		fmt.Printf("tanokami %s (schema %d)\n", config.AppVersion, config.SchemaVersion)
		return
	}

	logger := newLogger(*logLevel)
	slog.SetDefault(logger)
	if (*tlsCert == "") != (*tlsKey == "") {
		logger.Error("HTTPS 証明書と秘密鍵は両方指定してください")
		os.Exit(1)
	}

	// セキュリティレビュー指摘2: 非ループバックで待ち受けるなら API キーを必須にする。
	// 明示した :8000 は全インターフェースで待ち受けるため、キー未設定だと
	// LAN の誰でもしきい値・機器・LLM設定を書き換えられてしまう。
	if err := checkAuthForListen(*addr, *insecure, logger); err != nil {
		logger.Error("起動を中止します", "err", err)
		os.Exit(1)
	}

	path := *dbPath
	if path == "" {
		path = config.DBPath()
	}
	prepare := os.Getenv("TANOKAMI_UPDATE_COPY") == "1"
	probe := os.Getenv("TANOKAMI_UPDATE_PROBE")
	approval := ""
	if root != "" {
		pending, marker, e := pendingUpdate(root)
		if e != nil {
			logger.Error("更新の確認ファイルを読み取れません")
			os.Exit(1)
		}
		if pending != "" {
			probe, approval = pending, marker
		}
	}
	if prepare || probe != "" {
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() || info.Size() == 0 || (approval == "" && os.Getenv("TANOKAMI_DESKTOP") != "1") {
			logger.Error("更新対象のDBがありません")
			os.Exit(1)
		}
	}
	// 初回起動時にデータディレクトリを作る（配布物は空の状態から始まる）
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		logger.Error("データディレクトリを作れません", "dir", filepath.Dir(path), "err", err)
		os.Exit(1)
	}

	if info, e := os.Lstat(path); e == nil && (!info.Mode().IsRegular() || info.Size() == 0 && !*migrate) {
		logger.Error("空のファイルや通常以外のDBは使用できません。保存先を確認してください。")
		os.Exit(1)
	}
	st, err := store.Open(path)
	if err != nil {
		logger.Error("DB を開けません", "path", path, "err", err)
		os.Exit(1)
	}
	defer st.Close()

	ctx := context.Background()
	if prepare {
		if err := st.PrepareDesktopCopy(ctx); err != nil || st.Close() != nil {
			logger.Error("移行の検証に失敗しました")
			os.Exit(1)
		}
		return
	}
	hadSchema, err := st.HasSchema(ctx)
	if err != nil {
		logger.Error("DB の状態を確認できません", "err", err)
		os.Exit(1)
	}
	if !hadSchema {
		logger.Info("初回起動: DB を初期化します", "path", path)
	}
	if probe != "" && !hadSchema {
		os.Exit(1)
	}
	// A probe opens the exact copy already initialized by PrepareDesktopCopy.
	// Do not start another write transaction while rollback is still possible.
	if probe == "" {
		err = st.InitSchema(ctx)
	} else {
		err = st.RequireCurrentDB(ctx)
	}
	if err != nil {
		logger.Error("スキーマを初期化できません", "err", err)
		os.Exit(1)
	}
	if *migrate {
		logger.Info("DB を初期化しました", "path", path)
		return
	}

	server := api.New(st, logger)
	startRadio, err := server.PrepareRadio(root)
	if err != nil {
		logger.Error("LoRa の登録情報を復号できません。導入時の Windows ユーザーを確認してください。")
		os.Exit(1)
	}

	mux := http.NewServeMux()
	mux.Handle("/", staticOrAPI(*mockup, server))
	activated := make(chan struct{})
	// Gate Wi-Fi and serial ingress as well as the dashboard. No samples can
	// enter the new database while the installer can still roll it back.
	ready := (<-chan struct{})(nil)
	if probe != "" {
		ready = activated
	}
	if ready == nil {
		startRadio()
		if root != "" {
			defer personal.Watch(root, mux)()
		}
	} else {
		watchCtx, stopWatch := context.WithCancel(ctx)
		defer stopWatch()
		go func() {
			select {
			case <-ready:
			case <-watchCtx.Done():
				return
			}
			startRadio()
			if root != "" {
				stopLAN := personal.Watch(root, mux)
				<-watchCtx.Done()
				stopLAN()
			}
		}()
	}

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           logRequests(logger, desktopGate(mux, probe, os.Getenv("TANOKAMI_UPDATE_LOCK"), activated)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second, // LLM の回答に時間がかかるため長め
		IdleTimeout:       120 * time.Second,
	}

	if *tlsCert != "" && !*insecure {
		stopRemote := server.StartRemote(httpServer.Handler, ready)
		defer stopRemote()
	}
	go func() {
		logger.Info("TANOKAMI サーバ開始", "addr", *addr, "db", st.Path())
		var err error
		if *tlsCert != "" {
			err = httpServer.ListenAndServeTLS(*tlsCert, *tlsKey)
		} else {
			err = httpServer.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("待受に失敗しました", "err", err)
			os.Exit(1)
		}
	}()

	// Ctrl+C / SIGTERM で安全に止める（DB を閉じる前に進行中のリクエストを完了させる）
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	listenForDesktopStop(stop)
	if approval != "" {
		go awaitApproval(approval, probe, activated)
	} else if probe != "" {
		go func() {
			if !activateDesktop(os.Stdin, activated) {
				// The installer exited without committing. Release SQLite for recovery.
				stop <- os.Interrupt
			}
		}()
	}
	<-stop
	logger.Info("停止します")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		logger.Warn("停止時にエラー", "err", err)
	}
}

// staticOrAPI は API と静的配信を1つのハンドラにまとめる。
//
// Python 版は app.mount("/", StaticFiles) で最後に画面を割り当てている。
// ここでも同じ順序（API → 画面）で解決する。
//
// **404 の判定に注意**: Go の ServeMux は未マッチ時に自前で 404 を書くため、
// 「ハンドラが 404 を返した」と「ルートが無い」を応答から区別できない。
// そこで ServeMux.Handler(r) の pattern を見て「マッチしたか」を先に判定する。
// （ハンドラが返す 404（子機が存在しない等）はそのまま通す）
func staticOrAPI(mockupDir string, server *api.Server) http.Handler {
	mux := server.Mux()
	// 書き込み系の認証とリクエスト内キャッシュを一括適用する
	// （ルートごとの付け忘れを防ぐ）
	authed := server.AuthHandler(server.RequestScope(mux))
	static := api.WrapNotFound(web.Handler(mockupDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if web.LooksLikeStatic(r) {
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'")
			w.Header().Set("X-Frame-Options", "DENY")
			static.ServeHTTP(w, r)
			return
		}
		if _, pattern := mux.Handler(r); pattern == "" {
			api.NotFound(w, r)
			return
		}
		authed.ServeHTTP(w, r)
	})
}

// logRequests はアクセスログを出す（uvicorn の既定に近い形）。
func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		logger.Info("access",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"ms", time.Since(start).Milliseconds(),
		)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

// チャットだけの応答期限を実際の接続に適用できるようにする。
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func newLogger(level string) *slog.Logger {
	var lv slog.Level
	switch level {
	case "debug":
		lv = slog.LevelDebug
	case "warn":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: lv}))
}

// checkAuthForListen は待受アドレスと API キーの組み合わせを検査する。
//
// ループバックだけならキー無しでもよい（開発・単独利用）。
// 非ループバックで待ち受ける場合は、キー未設定だと LAN の誰でも
// 設定を書き換えられるため、明示的な --insecure-no-auth が無い限り拒否する。
func checkAuthForListen(addr string, insecure bool, logger *slog.Logger) error {
	keys, err := config.LoadAccessKeys()
	if err != nil {
		return err
	}
	if keys.Enabled() {
		return nil
	}
	if insecure {
		logger.Warn("APIキー未設定のまま非ループバックで待ち受けます（LAN の誰でも書き込めます）",
			"addr", addr)
		return nil
	}
	if isLoopbackAddr(addr) {
		return nil
	}
	return fmt.Errorf(
		"待受アドレス %q は LAN から到達できます。"+
			"この状態では誰でも設定を書き換えられるため、次のいずれかを行ってください: "+
			"(1) 環境変数 TANOKAMI_ADMIN_KEY を設定する（旧 TANOKAMI_API_KEY は計測専用）"+
			"(2) 待受をループバックに限定する（-addr 127.0.0.1:8000）"+
			"(3) それでも開放するなら -insecure-no-auth を明示する", addr)
}

func defaultListenAddress() string {
	if addr := os.Getenv("TANOKAMI_ADDR"); addr != "" {
		return addr
	}
	return "127.0.0.1:8000"
}

// isLoopbackAddr は待受アドレスがループバックだけかを判定する。
//
// ":8000"（ホスト無し）は全インターフェースなので false。
func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		// ポートだけ（":8000"）は全インターフェース
		return false
	}
	if host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback()
}
