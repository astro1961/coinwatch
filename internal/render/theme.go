package render

import (
	"bufio"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RGB represents a 24-bit truecolor value.
type RGB struct {
	R, G, B uint8
}

// Lerp linearly interpolates between two RGB colors.
func Lerp(a, b RGB, t float64) RGB {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return RGB{
		R: uint8(math.Round(float64(a.R) + (float64(b.R)-float64(a.R))*t)),
		G: uint8(math.Round(float64(a.G) + (float64(b.G)-float64(a.G))*t)),
		B: uint8(math.Round(float64(a.B) + (float64(b.B)-float64(a.B))*t)),
	}
}

// ParseHex parses "#rrggbb" or "rrggbb".
func ParseHex(s string) (RGB, bool) {
	s = strings.TrimSpace(strings.Trim(s, `"`))
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return RGB{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return RGB{}, false
	}
	return RGB{
		R: uint8((v >> 16) & 0xff),
		G: uint8((v >> 8) & 0xff),
		B: uint8(v & 0xff),
	}, true
}

// Theme defines the calm btop/syswatch-aligned color palette for coinwatch.
type Theme struct {
	Name    string
	Mono    bool
	Bg      RGB
	Surface RGB
	SelBg   RGB
	PinBg   RGB
	Border  RGB
	Focus   RGB
	Div     RGB
	Text    RGB
	Subtext RGB
	Dim     RGB
	Hi      RGB
	PinStar RGB

	Up      RGB
	Warn    RGB
	Down    RGB
	VolUp   RGB
	VolDown RGB

	// Up to 5 distinct calm pastel-contrast colors for multi-coin overlay lines.
	Series []RGB
}

// DefaultTheme returns the calm Catppuccin Mocha palette (matching syswatch).
func DefaultTheme() Theme {
	bg := RGB{30, 30, 46} // #1e1e2e
	up := RGB{166, 227, 161} // #a6e3a1 sage green
	down := RGB{243, 139, 168} // #f38ba8 soft rose
	return Theme{
		Name:    "catppuccin-mocha",
		Bg:      bg,
		Surface: RGB{40, 42, 60},    // #282a3c
		SelBg:   RGB{53, 56, 78},    // #35384e
		PinBg:   RGB{37, 36, 52},    // subtle warm tint
		Border:  RGB{88, 91, 112},   // #585b70
		Focus:   RGB{137, 180, 250}, // #89b4fa
		Div:     RGB{69, 71, 90},    // #45475a
		Text:    RGB{205, 214, 244}, // #cdd6f4
		Subtext: RGB{166, 173, 200}, // #a6adc8
		Dim:     RGB{127, 132, 156}, // #7f849c
		Hi:      RGB{137, 180, 250}, // #89b4fa
		PinStar: RGB{249, 226, 175}, // #f9e2af soft gold

		Up:      up,
		Warn:    RGB{249, 226, 175}, // #f9e2af soft yellow
		Down:    down,
		VolUp:   Lerp(bg, up, 0.58),
		VolDown: Lerp(bg, down, 0.58),

		Series: []RGB{
			{250, 179, 135}, // #fab387 soft peach/amber
			{137, 220, 235}, // #89dceb soft sky cyan
			{203, 166, 247}, // #cba6f7 soft mauve
			{166, 227, 161}, // #a6e3a1 soft sage
			{245, 194, 231}, // #f5c2e7 soft pink
		},
	}
}

// SeriesColor returns the color for overlay index i.
func (t Theme) SeriesColor(i int) RGB {
	if len(t.Series) == 0 {
		return t.Hi
	}
	return t.Series[i%len(t.Series)]
}

// LoadTheme builds a Theme, optionally applying a btop .theme file or auto-detecting
// ~/.config/btop/themes/current.theme when themePath == "".
func LoadTheme(themePath string, mono bool) Theme {
	th := DefaultTheme()
	if mono {
		th.Mono = true
		th.Name = "mono"
		return th
	}
	if themePath == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			candidate := filepath.Join(home, ".config", "btop", "themes", "current.theme")
			if _, err := os.Stat(candidate); err == nil {
				themePath = candidate
			}
		}
	}
	if themePath != "" {
		if data, err := os.ReadFile(themePath); err == nil {
			ApplyBtopTheme(&th, string(data))
			th.Name = filepath.Base(themePath)
		}
	}
	return th
}

// ApplyBtopTheme parses btop `theme[key]="#rrggbb"` pairs into an existing Theme.
func ApplyBtopTheme(th *Theme, content string) {
	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || !strings.HasPrefix(line, "theme[") {
			continue
		}
		closeIdx := strings.Index(line, "]")
		eqIdx := strings.Index(line, "=")
		if closeIdx < 0 || eqIdx < closeIdx {
			continue
		}
		key := line[len("theme["):closeIdx]
		val := strings.TrimSpace(line[eqIdx+1:])
		col, ok := ParseHex(val)
		if !ok {
			continue
		}
		switch key {
		case "main_bg":
			th.Bg = col
			th.Surface = Lerp(col, RGB{128, 132, 160}, 0.12)
			th.PinBg = Lerp(col, th.PinStar, 0.05)
		case "main_fg":
			th.Text = col
			th.Subtext = Lerp(col, th.Bg, 0.24)
			th.Dim = Lerp(col, th.Bg, 0.45)
		case "selected_bg":
			th.SelBg = col
		case "hi_fg":
			th.Hi = col
			th.Focus = col
		case "div_line":
			th.Div = col
			th.Border = Lerp(col, th.Text, 0.18)
		case "temp_start":
			th.Up = Lerp(col, th.Subtext, 0.10)
			th.VolUp = Lerp(th.Bg, th.Up, 0.58)
		case "temp_mid":
			th.Warn = Lerp(col, th.Subtext, 0.10)
		case "temp_end":
			th.Down = Lerp(col, th.Subtext, 0.10)
			th.VolDown = Lerp(th.Bg, th.Down, 0.58)
		}
	}
}
