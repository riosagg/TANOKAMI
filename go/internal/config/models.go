package config

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

//go:embed sensor_models.json
var modelJSON []byte

type ModelParameter struct {
	Label string  `json:"label"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
}
type SensorModel struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Group   string           `json:"group"`
	Driver  string           `json:"driver"`
	Port    string           `json:"port"`
	Metrics []string         `json:"metrics"`
	Wiring  string           `json:"wiring"`
	Source  string           `json:"source"`
	Params  []ModelParameter `json:"params"`
}

var ModelCatalog struct {
	MaxPerDevice     int           `json:"max_models_per_device"`
	LegacyMax        int           `json:"legacy_max_models_per_device"`
	ExpandedFirmware []string      `json:"expanded_firmware"`
	Models           []SensorModel `json:"models"`
}

// The v2 USB record and LoRa acknowledgement both reserve this many bytes.
const ModelConfigBytes = 768

// Only a confirmed firmware can consume larger configurations. Do not infer
// capacity from the trial-read limit: older firmware can preview 16 but store 8.
func ModelLimit(firmware string) int {
	if slices.Contains(ModelCatalog.ExpandedFirmware, firmware) {
		return ModelCatalog.MaxPerDevice
	}
	return ModelCatalog.LegacyMax
}

func ModelLimitError(limit int) string {
	if limit < ModelCatalog.MaxPerDevice {
		return fmt.Sprintf("現在は%d枠までです。子機のファームを更新し、次の受信を待ってください。", limit)
	}
	return fmt.Sprintf("読み取り設定は子機1台につき%d枠までです。", limit)
}

var ModelsByID = map[string]SensorModel{}

func init() {
	if err := json.Unmarshal(modelJSON, &ModelCatalog); err != nil {
		panic(err)
	}
	if ModelCatalog.LegacyMax < 1 || ModelCatalog.MaxPerDevice < ModelCatalog.LegacyMax || len(ModelCatalog.ExpandedFirmware) == 0 {
		panic("型番の登録上限が設定されていません。")
	}
	for _, m := range ModelCatalog.Models {
		ModelsByID[m.ID] = m
	}
}

type ModelSetup struct {
	ID     string
	Slot   int
	Params []float64
}

func (s ModelSetup) Validate() error {
	m, ok := ModelsByID[s.ID]
	if !ok {
		return fmt.Errorf("カタログにない型番です。")
	}
	maxSlot := 0
	switch m.Port {
	case "adc", "loop":
		maxSlot = 3
	case "sdi":
		maxSlot = 9
	}
	if s.Slot < 0 || s.Slot > maxSlot || len(s.Params) != len(m.Params) {
		return fmt.Errorf("端子・アドレスまたは設定値の数が正しくありません。")
	}
	for i, v := range s.Params {
		p := m.Params[i]
		if math.IsNaN(v) || math.IsInf(v, 0) || v < p.Min || v > p.Max {
			return fmt.Errorf("%sが範囲外です。", p.Label)
		}
	}
	if m.Driver == "loop" && s.Params[0] >= s.Params[1] {
		return fmt.Errorf("20 mAの値は4 mAの値より大きくしてください。")
	}
	if m.Driver == "level" && s.Params[1] > s.Params[0]-21 {
		return fmt.Errorf("満水時にもセンサー面から21 cm以上空けてください。")
	}
	return nil
}
func (s ModelSetup) Token() string {
	fields := []string{s.ID, strconv.Itoa(s.Slot)}
	for _, v := range s.Params {
		fields = append(fields, strconv.FormatFloat(v, 'g', -1, 64))
	}
	return strings.Join(fields, ",")
}
func ParseModelToken(token string) (ModelSetup, error) {
	base, revision, hasRevision := strings.Cut(token, "@")
	if hasRevision {
		if len(revision) != 16 || strings.Trim(revision, "0123456789abcdef") != "" {
			return ModelSetup{}, fmt.Errorf("型番の設定版が正しくありません。")
		}
	}
	values := strings.Split(base, ",")
	s := ModelSetup{}
	if len(values) < 2 || len(values) > 4 {
		return s, fmt.Errorf("型番設定の形式が正しくありません。")
	}
	s.ID = values[0]
	var err error
	s.Slot, err = strconv.Atoi(values[1])
	if err != nil {
		return s, err
	}
	for _, text := range values[2:] {
		v, e := strconv.ParseFloat(text, 64)
		if e != nil {
			return s, e
		}
		s.Params = append(s.Params, v)
	}
	return s, s.Validate()
}

func (s ModelSetup) Resources() []string {
	port := ModelsByID[s.ID].Port
	switch port {
	case "loop", "adc":
		return []string{fmt.Sprintf("adc:%d", s.Slot)}
	case "diff":
		return []string{"adc:0", "adc:1"}
	case "sdi":
		return []string{fmt.Sprintf("sdi:%d", s.Slot)}
	case "sdi-pair":
		return []string{"sdi:0", "sdi:1"}
	case "contact", "pulse":
		return []string{"aux2"}
	}
	return []string{port}
}

func SetupsConflict(a, b ModelSetup) bool {
	ma, mb := ModelsByID[a.ID], ModelsByID[b.ID]
	if (ma.Port == "onewire" && strings.HasPrefix(mb.Port, "sdi")) || (mb.Port == "onewire" && strings.HasPrefix(ma.Port, "sdi")) {
		return true
	}
	for _, x := range a.Resources() {
		for _, y := range b.Resources() {
			if x == y {
				return true
			}
		}
	}
	for _, x := range ma.Metrics {
		for _, y := range mb.Metrics {
			if x == y {
				return true
			}
		}
	}
	return false
}

// FrameModels maps each extended measurement to the setup reported by its sender.
func FrameModels(raw string) (map[string]string, error) {
	out := map[string]string{}
	if raw == "" {
		return out, nil
	}
	parts := strings.Split(raw, "|")
	if len(raw) > ModelConfigBytes || len(parts) > ModelCatalog.MaxPerDevice+2 || len(parts) < 2 || parts[0] != "v2" {
		return nil, fmt.Errorf("model_config: 型番設定の形式が正しくありません。")
	}
	mask, err := strconv.Atoi(parts[1])
	if err != nil || mask < 0 || mask > 15 {
		return nil, fmt.Errorf("model_config: 測定構成が正しくありません。")
	}
	for _, token := range parts[2:] {
		if strings.HasPrefix(token, "r~") {
			link, err := ParseReader(token)
			if err != nil {
				return nil, err
			}
			if _, dup := out[link.Metric]; dup {
				return nil, fmt.Errorf("model_config: 測定項目が重複しています。")
			}
			out[link.Metric] = token
			continue
		}
		s, e := ParseModelToken(token)
		if e != nil {
			return nil, fmt.Errorf("model_config: %w", e)
		}
		for _, k := range ModelsByID[s.ID].Metrics {
			if _, dup := out[k]; dup {
				return nil, fmt.Errorf("model_config: 同じ測定項目を複数の型番に割り当てています。")
			}
			out[k] = token
		}
	}
	return out, nil
}
