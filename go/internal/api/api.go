// Package api は HTTP ルーティングを担当する。
//
// P0 では /health と /api/v1 と静的配信のみ。応答は Python 版と1バイトも変えない
// （差分検証 P5 の前提）。
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"sync"

	"tanokami/internal/alerts"
	"tanokami/internal/config"
	"tanokami/internal/llm"
	"tanokami/internal/personal"
	"tanokami/internal/quality"
	"tanokami/internal/rag"
	"tanokami/internal/settings"
	"tanokami/internal/store"
	"tanokami/internal/timeutil"
	"tanokami/internal/weather"
)

// Server は依存をまとめて持つ。テストから差し替えられるようにフィールドで持つ。
type Server struct {
	weather    *weather.Service
	backups    backupManager
	management *desktopControls
	remote     *remoteAccess
	dataGate   sync.RWMutex
	usb        usbManager
	ota        otaManager
	probes     probeManager
	Store      *store.Store
	Settings   *settings.Service
	Alerts     *alerts.Service
	LLM        *llm.Client
	Embedder   *rag.Embedder
	Log        *slog.Logger
	Now        func() int64
}

// New は Server を作る。Now は省略時に timeutil.NowMS。
func New(st *store.Store, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	settingsService := settings.New(st)
	return &Server{
		management: newDesktopControls(),
		weather:    newWeatherService(),
		Store:      st,
		Settings:   settingsService,
		Alerts:     alerts.New(st, settingsService),
		LLM:        llm.New(LLMKeyFor),
		Embedder:   rag.NewEmbedder(),
		Log:        logger,
		Now:        timeutil.NowMS,
	}
}

// now は現在時刻（ミリ秒）。テストで固定できるようメソッド経由にする。
func (s *Server) now() int64 {
	if s.Now != nil {
		return s.Now()
	}
	return timeutil.NowMS()
}

// thresholds はアラート判定のしきい値（DB 優先、リクエスト内でキャッシュ）。
//
// **必ずリクエストの context を渡すこと**。context.Background() を渡すと
// キャッシュが効かず、書き込み直後の invalidate も届かない。
func (s *Server) thresholds(ctx context.Context) quality.Thresholds {
	return s.Settings.Thresholds(ctx)
}

// Routes はルーティングを組み立てる（テスト互換）。
//
// 順序は **認証 → リクエストスコープ**。認証で弾いた要求にはキャッシュを作らない。
func (s *Server) Routes() http.Handler {
	return s.authMiddleware(s.RequestScope(s.Mux()))
}

// Mux は ServeMux を組み立てて返す（認証なし）。
//
// 「マッチしたか」を ServeMux.Handler(r) で判定するため、
// 呼び出し側（cmd/tanokami）から *http.ServeMux として受け取れるようにしている。
func (s *Server) Mux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/management/{action}", s.handleManagement)
	mux.HandleFunc("POST /api/v1/auth/{action}", s.handlePassword)
	mux.HandleFunc("POST /api/v1/weather/{action}", s.handleWeather)
	mux.HandleFunc("POST /api/v1/backups/{action}", s.handleBackups)
	mux.HandleFunc("POST /api/v1/usb/{action}", s.handleUSB)
	mux.HandleFunc("POST /api/v1/ota/{action}", s.handleOTA)
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /health", s.handleHealth) // Python 版の別名ルートと同じ
	mux.HandleFunc("GET /api/v1", s.handleAPIRoot)
	// `{$}` は「ここで終わる」を意味する。これが無いと `/api/v1/` が
	// サブツリー全体（/api/v1/nosuch など）にマッチしてしまい、
	// 未定義パスが 404 にならない（Python 版との差分になる）。
	mux.HandleFunc("GET /api/v1/{$}", s.handleAPIRoot)

	// --- P1: 読み取り系 ---
	mux.HandleFunc("GET /api/v1/nodes", s.handleNodes)
	mux.HandleFunc("GET /api/v1/nodes/{device_id}", s.handleNode)
	mux.HandleFunc("GET /api/v1/history", s.handleHistory)
	mux.HandleFunc("GET /api/v1/history.csv", s.handleHistoryCSV)
	mux.HandleFunc("GET /api/v1/alerts", s.handleAlerts)
	mux.HandleFunc("GET /api/v1/devices", s.handleDevices)
	mux.HandleFunc("GET /api/v1/readings", s.handleReadings)
	mux.HandleFunc("GET /api/v1/readings/latest", s.handleReadingsLatest)
	mux.HandleFunc("GET /api/v1/devices/{device_id}/sensor-history", s.handleSensorHistory)
	mux.HandleFunc("GET /api/v1/devices/{device_id}/sensor-values/{sensor_type}", s.handleSensorValues)
	mux.HandleFunc("GET /api/v1/sensor-models", s.handleModels)
	mux.HandleFunc("PUT /api/v1/devices/{device_id}/models/{model}", s.handleDeviceModel)
	mux.HandleFunc("DELETE /api/v1/devices/{device_id}/models/{model}", s.handleDeviceModel)
	mux.HandleFunc("GET /api/v1/sensor-types", s.handleSensorTypes)
	mux.HandleFunc("GET /api/v1/calibrations", s.handleCalibrations)
	mux.HandleFunc("GET /api/v1/calibrations.csv", s.handleCalibrationsCSV)
	mux.HandleFunc("GET /api/v1/settings", s.handleSettings)
	mux.HandleFunc("GET /api/v1/meta", s.handleMeta)
	mux.HandleFunc("GET /api/v1/data.js", s.handleDataJS)

	// --- P2: 書き込み系（認証は authMiddleware が一括で行う）---
	mux.HandleFunc("POST /api/v1/readings", s.handlePostReadings)
	mux.HandleFunc("POST /api/v1/devices", s.handlePostDevice)
	mux.HandleFunc("PATCH /api/v1/devices/{device_id}", s.handlePatchDevice)
	mux.HandleFunc("DELETE /api/v1/devices/{device_id}", s.handleDeleteDevice)
	mux.HandleFunc("GET /api/v1/devices/{device_id}/pins", s.handlePins)
	mux.HandleFunc("PUT /api/v1/devices/{device_id}/pins", s.handlePins)
	mux.HandleFunc("POST /api/v1/devices/{device_id}/probe", s.handleProbe)
	mux.HandleFunc("POST /api/v1/devices/{device_id}/sensors", s.handlePostSensor)
	mux.HandleFunc("PATCH /api/v1/devices/{device_id}/sensors/{sensor_type}", s.handlePatchSensor)
	mux.HandleFunc("DELETE /api/v1/devices/{device_id}/sensors/{sensor_type}", s.handleDeleteSensor)
	mux.HandleFunc("POST /api/v1/devices/{device_id}/calibrations", s.handlePostCalibration)
	mux.HandleFunc("POST /api/v1/alerts/{alert_id}/ack", s.handleAlertAck)
	mux.HandleFunc("POST /api/v1/sensor-types", s.handlePostSensorType)
	mux.HandleFunc("DELETE /api/v1/sensor-types/{key}", s.handleDeleteSensorType)
	mux.HandleFunc("PATCH /api/v1/settings/farm", s.handlePatchFarm)
	mux.HandleFunc("POST /api/v1/settings/crops", s.handlePostCrop)
	mux.HandleFunc("DELETE /api/v1/settings/crops/{crop}", s.handleDeleteCrop)
	mux.HandleFunc("PATCH /api/v1/settings/thresholds", s.handlePatchThresholds)
	mux.HandleFunc("POST /api/v1/admin/run-monitor", s.handleRunMonitor)

	// --- レジスタマップ（D-20 / D-21）---
	mux.HandleFunc("GET /api/v1/devices/{device_id}/register-map", s.handleGetRegisterMap)
	mux.HandleFunc("POST /api/v1/devices/{device_id}/register-map", s.handlePostRegisterMap)
	mux.HandleFunc("DELETE /api/v1/devices/{device_id}/register-map", s.handleDeleteRegisterMap)
	mux.HandleFunc("POST /api/v1/devices/{device_id}/register-map/verify", s.handleVerifyRegisterMap)
	mux.HandleFunc("GET /api/v1/register-map/presets", s.handleRegisterMapPresets)

	// --- P4: LLM / RAG ---
	mux.HandleFunc("GET /api/v1/llm/config", s.handleGetLLMConfig)
	mux.HandleFunc("POST /api/v1/llm/config", s.handlePostLLMConfig)
	mux.HandleFunc("POST /api/v1/llm/test", s.handlePostLLMTest)
	mux.HandleFunc("POST /api/v1/llm/chat", s.handlePostLLMChat)
	mux.HandleFunc("POST /api/v1/llm/documents", s.handlePostLLMDocument)
	mux.HandleFunc("PATCH /api/v1/llm/documents/{doc_id}", s.handlePatchLLMDocument)
	mux.HandleFunc("DELETE /api/v1/llm/documents/{doc_id}", s.handleDeleteLLMDocument)
	mux.HandleFunc("POST /api/v1/llm/reindex", s.handlePostLLMReindex)
	return mux
}

// NotFound は Python 版（FastAPI）と同じ 404 応答を返す。
//
// FastAPI の既定ハンドラは、未定義ルートも静的配信の 404 も
// `{"detail":"Not Found"}` を application/json で返す。
// Go の http.NotFound は text/plain なので、そのままだと差分検証（P5）で落ちる。
func NotFound(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusNotFound, map[string]any{"detail": "Not Found"})
}

// WrapNotFound は 404 を Python 版と同じ JSON に揃える。
// http.FileServer は見つからないと自前で 404 を書くため、
// ステータスを捕まえて本文を差し替える必要がある。
func WrapNotFound(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &notFoundRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.notFound {
			NotFound(w, r)
			return
		}
		if rec.wroteHeader {
			return
		}
		NotFound(w, r)
	})
}

// notFoundRecorder は「404 を書こうとした」ことを検出する。
// 本文は書かずに抑止し、呼び出し側で JSON を書き直す。
type notFoundRecorder struct {
	http.ResponseWriter
	notFound     bool
	wroteHeader  bool
	droppedWrite bool
}

func (r *notFoundRecorder) WriteHeader(code int) {
	if r.wroteHeader {
		return
	}
	r.wroteHeader = true
	if code == http.StatusNotFound {
		r.notFound = true
		return // ヘッダは書かない（あとで JSON を書く）
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *notFoundRecorder) Write(b []byte) (int, error) {
	if r.notFound {
		// FileServer が書いた "404 page not found" を捨てる
		r.droppedWrite = true
		return len(b), nil
	}
	return r.ResponseWriter.Write(b)
}

// healthPayload は /health の応答。フィールド名と順序は Python 版と同じ。
type healthPayload struct {
	OK         bool   `json:"ok"`
	DB         string `json:"db"`
	Devices    int    `json:"devices"`
	Readings   int    `json:"readings"`
	AlertsOpen int    `json:"alerts_open"`
	ServerTime string `json:"server_time"`
	Version    string `json:"version"`
}

// The installer also binds to loopback. This header is a UI hint, never authorization.
func desktopScope(w http.ResponseWriter) {
	if personal.Root() != "" {
		w.Header().Set("X-Tanokami-Setup", "unix")
		if !personal.Ready() {
			w.Header().Set("X-Tanokami-Scope", "pc")
		}
	} else if os.Getenv("TANOKAMI_PC_ONLY") == "1" {
		w.Header().Set("X-Tanokami-Scope", "pc")
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	desktopScope(w)
	ctx := r.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	stats, err := s.Store.Stats(ctx)
	if err != nil {
		s.Log.Error("health: 件数を取得できません", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"detail": "DB を読めません。"})
		return
	}
	// ローカル試験のDB照合にだけ絶対パスを使う。LANには保存場所を出さない。
	dbPath := ""
	if peer, err := netip.ParseAddrPort(r.RemoteAddr); err == nil && peer.Addr().Unmap().IsLoopback() {
		dbPath = s.Store.Path()
	}
	payload := healthPayload{
		OK:         true,
		DB:         dbPath,
		Devices:    stats.Devices,
		Readings:   stats.Readings,
		AlertsOpen: stats.AlertsOpen,
		ServerTime: timeutil.ISO(s.Now()),
		Version:    config.AppVersion,
	}
	writeJSON(w, http.StatusOK, payload)
}

// apiRootPayload は /api/v1 の応答（Python 版と同一）。
type apiRootPayload struct {
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Docs      string   `json:"docs"`
	Endpoints []string `json:"endpoints"`
}

var apiEndpoints = []string{
	"POST /api/v1/readings",
	"GET /api/v1/nodes",
	"GET /api/v1/nodes/{device_id}",
	"GET /api/v1/history",
	"GET /api/v1/history.csv",
	"GET /api/v1/alerts",
	"POST /api/v1/alerts/{id}/ack",
	"GET /api/v1/meta",
	"GET /api/v1/health",
	"GET /api/v1/data.js",
}

func (s *Server) handleAPIRoot(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, apiRootPayload{
		Name:      "TANOKAMI 農業IoT API",
		Version:   config.AppVersion,
		Docs:      "/docs",
		Endpoints: apiEndpoints,
	})
}

// writeJSON は JSON を書き出す。
//
// Python（FastAPI）と同じく、float は `40.0` のように小数点を付けて返す。
// そのため pythonize を通してから Marshal する（差分検証 P5 の前提）。
func writeJSON(w http.ResponseWriter, status int, body any) {
	buf, err := json.Marshal(pythonize(body))
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"detail":"JSONに変換できません。"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf)
}
