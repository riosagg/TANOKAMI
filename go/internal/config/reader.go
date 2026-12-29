package config

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A Reader links one measurement to a physical endpoint and a conversion.
// There is deliberately no product ID. Source identifies a shared bus endpoint.
type Reader struct {
	Metric   string  `json:"metric"`
	Method   string  `json:"method"`
	Address  int     `json:"address"`
	Register int     `json:"register"`
	Gain     float64 `json:"gain"`
	Offset   float64 `json:"offset"`
}

var metricID = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,46}$")

func (p Reader) Source() string {
	switch p.Method {
	case "sht", "lux":
		return fmt.Sprintf("i2c:%02x", p.Address)
	case "ds":
		return "onewire"
	case "adc":
		return fmt.Sprintf("adc:%d", p.Address)
	default:
		return fmt.Sprintf("rs485:%d", p.Address)
	}
}

// Only expand known outputs from the same physical measurement. Soil probes
// without salinity may still return a zero in the fourth register.
func (p Reader) Outputs(includeSalt bool) []Reader {
	var keys []string
	switch p.Method {
	case "soil8":
		keys = []string{"moist", "temp", "ec", "ph", "n", "p", "k"}
		if includeSalt || p.Metric == "salt" {
			keys = append(keys, "salt")
		}
	case "sht":
		keys = []string{"air-temp", "air-rh"}
	default:
		return []Reader{p}
	}
	out := make([]Reader, 0, len(keys))
	for _, key := range keys {
		p.Metric = key
		out = append(out, p)
	}
	return out
}

// Explicitly bounded candidates. Never sweep arbitrary slave IDs or registers.
func AutoReaders(key string) []Reader {
	var readers []Reader
	add := func(method string, addresses ...int) {
		for _, a := range addresses {
			readers = append(readers, Reader{Metric: key, Method: method, Address: a, Gain: 1})
		}
	}
	switch key {
	case "moist", "temp", "ec", "ph", "salt", "n", "p", "k":
		add("soil8", 2, 1)
	case "illuminance":
		add("lux", 0x23, 0x5c)
	case "air-temp", "air-rh":
		add("sht", 0x44, 0x45)
	case "water-temp":
		add("ds", 0)
	}
	return readers
}

func (p Reader) Valid() bool {
	if !metricID.MatchString(p.Metric) {
		return false
	}
	auto := AutoReaders(p.Metric)
	if slices.Contains(auto, p) {
		return true
	}
	if len(auto) > 0 && auto[0].Method == "soil8" {
		return p.Method == "soil8" && p.Address >= 1 && p.Address <= 247 && p.Register == 0 && p.Gain == 1 && p.Offset == 0
	}
	if p.Method == "ds" {
		return p.Metric == "air-temp" && p.Address == 0 && p.Register == 0 && p.Gain == 1 && p.Offset == 0
	}
	if !(math.Abs(p.Gain) > 0 && math.Abs(p.Gain) <= 1e6 && math.Abs(p.Offset) <= 1e6) {
		return false
	}
	switch p.Method {
	case "adc":
		return p.Register == 0 && p.Address >= 0 && p.Address <= 3
	case "s16", "u16":
		return p.Address >= 1 && p.Address <= 247 && p.Register >= 0 && p.Register <= 65535
	}
	return false
}

func (p Reader) Token() string {
	return strings.Join([]string{"r", p.Metric, p.Method, strconv.Itoa(p.Address), strconv.Itoa(p.Register),
		strconv.FormatFloat(p.Gain, 'g', -1, 64), strconv.FormatFloat(p.Offset, 'g', -1, 64)}, "~")
}

func ParseReader(token string) (Reader, error) {
	bad := fmt.Errorf("読み取り設定の形式が正しくありません。")
	raw, revision, _ := strings.Cut(token, "@")
	fields := strings.Split(raw, "~")
	if len(fields) != 7 || fields[0] != "r" || len(revision) != 16 || strings.Trim(revision, "0123456789abcdef") != "" {
		return Reader{}, bad
	}
	p := Reader{Metric: fields[1], Method: fields[2]}
	var err error
	if p.Address, err = strconv.Atoi(fields[3]); err != nil {
		return Reader{}, bad
	}
	if p.Register, err = strconv.Atoi(fields[4]); err != nil {
		return Reader{}, bad
	}
	if p.Gain, err = strconv.ParseFloat(fields[5], 64); err != nil {
		return Reader{}, bad
	}
	if p.Offset, err = strconv.ParseFloat(fields[6], 64); err != nil || !p.Valid() || p.Token() != raw {
		return Reader{}, bad
	}
	return p, nil
}

func (p Reader) ConflictsModel(m ModelSetup) bool {
	def := ModelsByID[m.ID]
	if slices.Contains(def.Metrics, p.Metric) {
		return true
	}
	if p.Method == "ds" && strings.HasPrefix(def.Port, "sdi") {
		return true
	}
	if def.Port == "rs485" && p.Source() == "rs485:2" {
		return true
	}
	return slices.Contains(m.Resources(), p.Source())
}
func (p Reader) ConflictsReader(q Reader) bool {
	if p.Metric == q.Metric {
		return true
	}
	if p.Method == "soil8" && q.Method == "soil8" && p.Address != q.Address {
		return true
	}
	if p.Source() != q.Source() {
		return false
	}
	// Independent outputs of one temperature/humidity or soil sensor.
	if p.Method == q.Method && (p.Method == "soil8" || p.Method == "sht") {
		return false
	}
	if (p.Method == "s16" || p.Method == "u16") && (q.Method == "s16" || q.Method == "u16") {
		return p.Register == q.Register
	}
	return true
}
