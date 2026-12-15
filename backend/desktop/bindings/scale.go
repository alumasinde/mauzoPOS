package bindings

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.bug.st/serial"
)

// ScaleReading is one weight read off the serial scale.
type ScaleReading struct {
	Kg     float64 `json:"kg"`
	Stable bool    `json:"stable"` // the frame reported a stable (non-motion) weight
}

// weightRe matches the trailing numeric token of a scale frame. Common
// protocols: "ST,GS,+  1.234 kg", "  1.234kg", "US,NT,-0.002 kg".
var weightRe = regexp.MustCompile(`([+-]?\d+(?:\.\d+)?)\s*(?:kg|KG|Kg|g)?\s*$`)

// parseWeight extracts the weight from one continuous-read frame. A frame
// starting "US" (unstable) reports a live but unsettled weight; anything else
// counts as stable. Returns ok=false for empty/garbled frames.
func parseWeight(frame string) (kg float64, stable bool, ok bool) {
	frame = strings.TrimSpace(frame)
	if len(frame) < 2 {
		return 0, false, false
	}
	stable = !strings.HasPrefix(frame, "US") && !strings.HasPrefix(frame, "UL")
	m := weightRe.FindStringSubmatch(frame)
	if m == nil {
		return 0, stable, false
	}
	kg, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, stable, false
	}
	// Grams-only frames (no kg marker, magnitude too large for kg) read as g.
	if kg > 1000 && !strings.Contains(strings.ToUpper(frame), "KG") {
		kg /= 1000
	}
	return kg, stable, true
}

// scaleConfig reads the till's serial-scale settings synced from the tenant:
// pos.scale_serial_port (e.g. "COM3") and pos.scale_serial_baud.
func (a *App) scaleConfig() (port string, baud int, err error) {
	if a.db == nil {
		return "", 0, errors.New("terminal database not open")
	}
	port, err = a.db.Setting(a.ctx, "pos.scale_serial_port")
	if err != nil || strings.TrimSpace(port) == "" {
		return "", 0, errors.New("no scale port configured (pos.scale_serial_port)")
	}
	port = strings.Trim(strings.TrimSpace(port), `"`)
	baud = 9600
	if raw, serr := a.db.Setting(a.ctx, "pos.scale_serial_baud"); serr == nil {
		if b, perr := strconv.Atoi(strings.Trim(strings.TrimSpace(raw), `"`)); perr == nil && b > 0 {
			baud = b
		}
	}
	return port, baud, nil
}

// ReadScale opens the configured serial scale and returns the most recent
// weight frame within 3 seconds. Scales in continuous-read mode stream a
// frame every poll; the last one wins.
func (a *App) ReadScale() (ScaleReading, error) {
	port, baud, err := a.scaleConfig()
	if err != nil {
		return ScaleReading{}, err
	}
	p, err := serial.Open(port, &serial.Mode{BaudRate: baud, DataBits: 8, Parity: serial.NoParity, StopBits: serial.OneStopBit})
	if err != nil {
		return ScaleReading{}, err
	}
	defer func() { _ = p.Close() }()
	if err := p.SetReadTimeout(200 * time.Millisecond); err != nil {
		return ScaleReading{}, err
	}
	buf := make([]byte, 256)
	line := ""
	deadline := time.Now().Add(3 * time.Second)
	var last ScaleReading
	got := false
	for time.Now().Before(deadline) {
		n, rerr := p.Read(buf)
		if rerr != nil {
			return ScaleReading{}, rerr
		}
		if n == 0 {
			continue // read timeout tick
		}
		for _, b := range buf[:n] {
			switch b {
			case '\r', '\n':
				if kg, stable, ok := parseWeight(line); ok {
					last, got = ScaleReading{Kg: kg, Stable: stable}, true
				}
				line = ""
			default:
				if len(line) < 64 {
					line += string(b)
				}
			}
		}
	}
	if !got {
		return ScaleReading{}, errors.New("no weight frames read - check the scale and port")
	}
	return last, nil
}
