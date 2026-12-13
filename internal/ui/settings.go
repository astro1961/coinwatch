package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/astro1961/coinwatch/internal/config"
	"github.com/astro1961/coinwatch/internal/i18n"
	"github.com/astro1961/coinwatch/internal/provider"
	"github.com/astro1961/coinwatch/internal/render"
)

var customSourceKinds = []string{"binance", "okx", "bybit", "coingecko", "blockscout", "ethplorer", "etherscan"}

const settingsFixedItems = 8 // 0=lang, 1=provider, 2=cgDemo, 3=cgPro, 4=cmc, 5=etherscan, 6=blockscout, 7=ethplorer

// settingsModal manages the interactive Settings overlay (language, providers, API keys, custom sources).
type settingsModal struct {
	open      bool
	cursor    int // 0..7 fixed items, 8+ custom sources
	editing   bool
	editBuf   string
	adding    bool
	addField  int // 0=name, 1=kind, 2=url, 3=key
	addName   string
	addKind   int
	addURL    string
	addKey    string
	errMsg    string
	noticeMsg string
}

func (m *Model) openSettings() {
	m.settings = settingsModal{open: true}
}

func (m *Model) settingsItemCount() int {
	return settingsFixedItems + len(m.cfg.Providers.CustomSources)
}

func (m *Model) handleSettingsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	tr := m.tr()

	// Sub-form: Add custom data source
	if m.settings.adding {
		return m.handleAddSourceKey(msg)
	}

	// Inline key editor (for rows 2, 3, 4)
	if m.settings.editing {
		switch key {
		case "esc":
			m.settings.editing = false
			m.settings.editBuf = ""
			return m, nil
		case "enter":
			val := strings.TrimSpace(m.settings.editBuf)
			switch m.settings.cursor {
			case 2:
				m.cfg.Providers.CoinGeckoDemoKey = val
			case 3:
				m.cfg.Providers.CoinGeckoProKey = val
			case 4:
				m.cfg.Providers.CoinMarketCapKey = val
			case 5:
				m.cfg.Providers.EtherscanAPIKey = val
			case 6:
				m.cfg.Providers.BlockscoutAPIKey = val
			case 7:
				m.cfg.Providers.EthplorerAPIKey = val
			}
			m.settings.editing = false
			m.settings.editBuf = ""
			m.settings.noticeMsg = tr.SettingsSavedMsg
			return m, m.applyProviderSettings(false)
		case "backspace":
			r := []rune(m.settings.editBuf)
			if len(r) > 0 {
				m.settings.editBuf = string(r[:len(r)-1])
			}
			return m, nil
		default:
			if len(msg.Runes) > 0 {
				m.settings.editBuf += string(msg.Runes)
			}
		}
		return m, nil
	}

	// Main Settings navigation
	switch key {
	case "esc", ",", "f2", "q":
		m.settings.open = false
		return m, nil

	case "up", "k":
		if m.settings.cursor > 0 {
			m.settings.cursor--
		}
		m.settings.noticeMsg = ""
		m.settings.errMsg = ""
		return m, nil

	case "down", "j":
		if m.settings.cursor < m.settingsItemCount()-1 {
			m.settings.cursor++
		}
		m.settings.noticeMsg = ""
		m.settings.errMsg = ""
		return m, nil

	case "left", "h":
		if m.settings.cursor == 0 {
			m.toggleLanguage()
			m.settings.noticeMsg = m.tr().SettingsSavedMsg
			return m, nil
		}
		if m.settings.cursor == 1 {
			return m, m.stepProviderInSettings(-1)
		}
		return m, nil

	case "right", "l", " ":
		if m.settings.cursor == 0 {
			m.toggleLanguage()
			m.settings.noticeMsg = m.tr().SettingsSavedMsg
			return m, nil
		}
		if m.settings.cursor == 1 {
			return m, m.stepProviderInSettings(1)
		}
		return m, nil

	case "enter":
		switch m.settings.cursor {
		case 0:
			m.toggleLanguage()
			m.settings.noticeMsg = m.tr().SettingsSavedMsg
			return m, nil
		case 1:
			return m, m.stepProviderInSettings(1)
		case 2:
			m.settings.editing = true
			m.settings.editBuf = m.cfg.Providers.CoinGeckoDemoKey
			return m, nil
		case 3:
			m.settings.editing = true
			m.settings.editBuf = m.cfg.Providers.CoinGeckoProKey
			return m, nil
		case 4:
			m.settings.editing = true
			m.settings.editBuf = m.cfg.Providers.CoinMarketCapKey
			return m, nil
		case 5:
			m.settings.editing = true
			m.settings.editBuf = m.cfg.Providers.EtherscanAPIKey
			return m, nil
		case 6:
			m.settings.editing = true
			m.settings.editBuf = m.cfg.Providers.BlockscoutAPIKey
			return m, nil
		case 7:
			m.settings.editing = true
			m.settings.editBuf = m.cfg.Providers.EthplorerAPIKey
			return m, nil
		default:
			idx := m.settings.cursor - settingsFixedItems
			if idx >= 0 && idx < len(m.cfg.Providers.CustomSources) {
				src := m.cfg.Providers.CustomSources[idx]
				m.settings.noticeMsg = fmt.Sprintf(tr.SwitchingFmt, src.Name)
				return m, m.switchToProvider(src.ID)
			}
		}
		return m, nil

	case "a":
		m.settings.adding = true
		m.settings.addField = 0
		m.settings.addName = ""
		m.settings.addKind = 0
		m.settings.addURL = "https://"
		m.settings.addKey = ""
		m.settings.errMsg = ""
		return m, nil

	case "d", "delete", "backspace":
		idx := m.settings.cursor - settingsFixedItems
		if idx >= 0 && idx < len(m.cfg.Providers.CustomSources) {
			if m.cfg.RemoveCustomSource(idx) {
				if m.settings.cursor >= m.settingsItemCount() {
					m.settings.cursor = m.settingsItemCount() - 1
				}
				m.settings.noticeMsg = tr.SettingsSavedMsg
				return m, m.applyProviderSettings(false)
			}
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) handleAddSourceKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	tr := m.tr()
	switch key {
	case "esc":
		m.settings.adding = false
		m.settings.errMsg = ""
		return m, nil
	case "tab", "down":
		m.settings.addField = (m.settings.addField + 1) % 4
		return m, nil
	case "shift+tab", "up":
		m.settings.addField = (m.settings.addField + 3) % 4
		return m, nil
	case "left":
		if m.settings.addField == 1 {
			m.settings.addKind = (m.settings.addKind + len(customSourceKinds) - 1) % len(customSourceKinds)
		}
		return m, nil
	case "right":
		if m.settings.addField == 1 {
			m.settings.addKind = (m.settings.addKind + 1) % len(customSourceKinds)
		}
		return m, nil
	case "enter":
		name := strings.TrimSpace(m.settings.addName)
		u := strings.TrimSpace(m.settings.addURL)
		if name == "" || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) || len(u) < 10 {
			m.settings.errMsg = tr.SettingsErrEmpty
			return m, nil
		}
		kind := customSourceKinds[m.settings.addKind]
		newID := m.cfg.AddCustomSource(name, kind, u, m.settings.addKey)
		m.settings.adding = false
		m.settings.errMsg = ""
		m.settings.noticeMsg = tr.SettingsSavedMsg
		m.selectedProv = newID
		return m, m.applyProviderSettings(true)
	case "backspace":
		switch m.settings.addField {
		case 0:
			m.settings.addName = trimLastRune(m.settings.addName)
		case 2:
			m.settings.addURL = trimLastRune(m.settings.addURL)
		case 3:
			m.settings.addKey = trimLastRune(m.settings.addKey)
		}
		m.settings.errMsg = ""
		return m, nil
	default:
		if len(msg.Runes) > 0 {
			txt := string(msg.Runes)
			switch m.settings.addField {
			case 0:
				m.settings.addName += txt
			case 1:
				if txt == " " {
					m.settings.addKind = (m.settings.addKind + 1) % len(customSourceKinds)
				}
			case 2:
				m.settings.addURL += txt
			case 3:
				m.settings.addKey += txt
			}
			m.settings.errMsg = ""
		}
	}
	return m, nil
}

func (m *Model) toggleLanguage() {
	if i18n.Normalize(m.cfg.Language) == i18n.LangRU {
		m.cfg.Language = string(i18n.LangEN)
	} else {
		m.cfg.Language = string(i18n.LangRU)
	}
	m.rebuildRows(m.selectedSymbol())
	m.saveConfig()
}

func (m *Model) stepProviderInSettings(delta int) tea.Cmd {
	list := m.reg.List()
	if len(list) == 0 {
		return nil
	}
	idx := 0
	for i, p := range list {
		if p.ID() == m.selectedProv {
			idx = i
			break
		}
	}
	next := list[(idx+delta+len(list))%len(list)]
	return m.switchToProvider(next.ID())
}

// applyProviderSettings rebuilds the provider Registry dynamically after editing keys or custom sources.
func (m *Model) applyProviderSettings(switchNow bool) tea.Cmd {
	m.reg = provider.BuildRegistry(m.cfg.Providers)
	if _, ok := m.reg.Get(m.selectedProv); !ok {
		m.selectedProv = "binance"
	}
	m.saveConfig()
	if switchNow {
		return m.switchToProvider(m.selectedProv)
	}
	// Refresh active provider so new keys (e.g. CoinGecko Demo/Pro) take effect immediately.
	m.providerGen++
	m.stopWS()
	m.marketsInFlight = false
	m.globalInFlight = false
	return tea.Batch(m.startMarketsFetch(), m.maybeStartGlobalStatsFetch(true))
}

func (m *Model) drawSettingsModal(g *render.Grid, w, h int) {
	tr := m.tr()
	if m.settings.adding {
		m.drawAddSourceModal(g, w, h)
		return
	}

	bw := minInt(74, w-4)
	bh := minInt(20+maxInt(1, len(m.cfg.Providers.CustomSources)), h-4)
	if bh < 17 {
		bh = minInt(17, h-2)
	}
	bx := (w - bw) / 2
	by := (h - bh) / 2
	g.BoxFilled(bx, by, bw, bh, tr.SettingsTitle, tr.SettingsHintRight, m.th.Focus, m.th.Hi, m.th.Dim, m.th.Surface)

	rowY := by + 2
	drawSettingRow := func(idx int, label, val string, valCol render.RGB) {
		if rowY >= by+bh-2 {
			return
		}
		sel := m.settings.cursor == idx
		bg := m.th.Surface
		if sel {
			bg = m.th.SelBg
			g.FillRect(bx+1, rowY, bw-2, 1, m.th.Text, bg)
			g.PutRuneBg(bx+1, rowY, '▎', m.th.Hi, bg, true)
		}
		g.PutTruncBg(bx+3, rowY, 30, label, m.th.Subtext, bg, sel)
		g.PutTruncBg(bx+34, rowY, bw-36, val, valCol, bg, sel)
		rowY++
	}

	// 0: Interface Language
	langDisp := "◀ " + i18n.DisplayName(i18n.Normalize(m.cfg.Language)) + " ▶"
	drawSettingRow(0, tr.SettingsLang, langDisp, m.th.Hi)

	// 1: Active Data Source
	provDisp := strings.ToUpper(m.selectedProv)
	if p, ok := m.reg.Get(m.selectedProv); ok {
		caps := p.Capabilities()
		tags := []string{}
		if p.RequiresKey() {
			tags = append(tags, "KEY")
		} else {
			tags = append(tags, "FREE")
		}
		if caps.SupportsStream {
			tags = append(tags, "WS")
		}
		if caps.SupportsHistory {
			tags = append(tags, "TGE")
		}
		provDisp = fmt.Sprintf("◀ %s (%s) ▶", p.DisplayName(), strings.Join(tags, "·"))
	}
	drawSettingRow(1, tr.SettingsProvider, provDisp, m.th.Up)

	// Section: API Keys
	rowY++
	if rowY < by+bh-2 {
		g.PutTruncBg(bx+3, rowY, bw-6, "── "+tr.SettingsKeysSec+" ──", m.th.PinStar, m.th.Surface, true)
		rowY++
	}

	keyDisplay := func(idx int, raw string) (string, render.RGB) {
		if m.settings.editing && m.settings.cursor == idx {
			return m.settings.editBuf + "█", m.th.Text
		}
		if strings.TrimSpace(raw) == "" {
			return "(not set)", m.th.Dim
		}
		return config.MaskKey(raw), m.th.Up
	}

	v2, c2 := keyDisplay(2, m.cfg.Providers.CoinGeckoDemoKey)
	drawSettingRow(2, "CoinGecko Demo Key", v2, c2)
	v3, c3 := keyDisplay(3, m.cfg.Providers.CoinGeckoProKey)
	drawSettingRow(3, "CoinGecko Pro Key", v3, c3)
	v4, c4 := keyDisplay(4, m.cfg.Providers.CoinMarketCapKey)
	drawSettingRow(4, "CoinMarketCap Pro Key", v4, c4)
	v5, c5 := keyDisplay(5, m.cfg.Providers.EtherscanAPIKey)
	drawSettingRow(5, "Etherscan API Key", v5, c5)
	v6, c6 := keyDisplay(6, m.cfg.Providers.BlockscoutAPIKey)
	drawSettingRow(6, "Blockscout API Key (opt)", v6, c6)
	v7, c7 := keyDisplay(7, m.cfg.Providers.EthplorerAPIKey)
	drawSettingRow(7, "Ethplorer API Key (opt)", v7, c7)

	// Section: Custom Data Sources
	rowY++
	if rowY < by+bh-2 {
		g.PutTruncBg(bx+3, rowY, bw-6, "── "+tr.SettingsCustomSec+" ──", m.th.Hi, m.th.Surface, true)
		rowY++
	}
	if len(m.cfg.Providers.CustomSources) == 0 {
		if rowY < by+bh-2 {
			g.PutTruncBg(bx+3, rowY, bw-6, tr.SettingsNoCustom, m.th.Dim, m.th.Surface, false)
		}
	} else {
		for i, src := range m.cfg.Providers.CustomSources {
			lbl := fmt.Sprintf("%s [%s]", src.Name, src.Kind)
			drawSettingRow(settingsFixedItems+i, lbl, src.BaseURL, m.th.Subtext)
		}
	}

	// Bottom status / hint inside Settings modal
	footY := by + bh - 2
	if m.settings.editing {
		g.PutTruncBg(bx+3, footY, bw-6, tr.SettingsEditHint, m.th.PinStar, m.th.Surface, false)
	} else if m.settings.errMsg != "" {
		g.PutTruncBg(bx+3, footY, bw-6, m.settings.errMsg, m.th.Down, m.th.Surface, true)
	} else if m.settings.noticeMsg != "" {
		g.PutTruncBg(bx+3, footY, bw-6, "✓ "+m.settings.noticeMsg+"  ·  "+tr.SettingsAddHint, m.th.Up, m.th.Surface, false)
	} else {
		g.PutTruncBg(bx+3, footY, bw-6, tr.SettingsAddHint, m.th.Dim, m.th.Surface, false)
	}
}

func (m *Model) drawAddSourceModal(g *render.Grid, w, h int) {
	tr := m.tr()
	bw := minInt(66, w-4)
	bh := 13
	bx := (w - bw) / 2
	by := (h - bh) / 2
	g.BoxFilled(bx, by, bw, bh, tr.SettingsAddTitle, "Enter · Esc", m.th.Focus, m.th.Hi, m.th.Dim, m.th.Surface)

	fields := []struct {
		lbl string
		val string
	}{
		{tr.SettingsFieldName, m.settings.addName},
		{tr.SettingsFieldKind, "◀ " + customSourceKinds[m.settings.addKind] + " ▶"},
		{tr.SettingsFieldURL, m.settings.addURL},
		{tr.SettingsFieldKey, m.settings.addKey},
	}

	for i, f := range fields {
		ry := by + 2 + i*2
		active := m.settings.addField == i
		g.PutTruncBg(bx+2, ry, 28, f.lbl, m.th.Subtext, m.th.Surface, active)
		val := f.val
		if active && i != 1 {
			val += "█"
		}
		vbg := m.th.Bg
		vfg := m.th.Subtext
		if active {
			vbg = m.th.SelBg
			vfg = m.th.Text
		}
		g.PutTruncBg(bx+31, ry, bw-33, fmt.Sprintf("%-*s", bw-33, val), vfg, vbg, active)
	}

	if m.settings.errMsg != "" {
		g.PutTruncBg(bx+2, by+bh-2, bw-4, m.settings.errMsg, m.th.Down, m.th.Surface, true)
	} else {
		g.PutTruncBg(bx+2, by+bh-2, bw-4, tr.SettingsAddFooter, m.th.Dim, m.th.Surface, false)
	}
}

func trimLastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	return string(r[:len(r)-1])
}
