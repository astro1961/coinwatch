package ui

import "github.com/astro1961/coinwatch/internal/chart"

// ZoneKind identifies an interactive clickable region on the Grid.
type ZoneKind string

const (
	ZoneChart       ZoneKind = "chart"
	ZoneTimeframe   ZoneKind = "timeframe"
	ZoneChartMode   ZoneKind = "chart_mode"
	ZoneZoomIn      ZoneKind = "zoom_in"
	ZoneZoomOut     ZoneKind = "zoom_out"
	ZoneZoomReset   ZoneKind = "zoom_reset"
	ZoneFullscreen  ZoneKind = "fullscreen"
	ZoneScrollLeft  ZoneKind = "scroll_left"
	ZoneScrollTrack ZoneKind = "scroll_track"
	ZoneScrollRight ZoneKind = "scroll_right"
	ZoneOverlayChip ZoneKind = "overlay_chip"
	ZoneProvider    ZoneKind = "provider"
	ZonePrivacy     ZoneKind = "privacy"
	ZoneSettings    ZoneKind = "settings"
	ZoneFilter      ZoneKind = "filter"
	ZoneSortCol     ZoneKind = "sort_col"
	ZoneRow         ZoneKind = "row"
	ZoneRowPin      ZoneKind = "row_pin"
	ZoneRowOverlay  ZoneKind = "row_overlay"
	ZoneTableArea   ZoneKind = "table_area"
)

// HitZone binds a Grid rectangle to a semantic UI action.
type HitZone struct {
	Rect  chart.Rect
	Kind  ZoneKind
	Value string
	Index int
}

// HitMap collects interactive zones during each View() render for exact mouse hit-testing.
type HitMap struct {
	zones []HitZone
}

func (h *HitMap) Reset() {
	h.zones = h.zones[:0]
}

func (h *HitMap) Add(r chart.Rect, kind ZoneKind, value string, index int) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	h.zones = append(h.zones, HitZone{Rect: r, Kind: kind, Value: value, Index: index})
}

// Hit returns the topmost (most recently registered) zone containing (x, y).
func (h *HitMap) Hit(x, y int) (HitZone, bool) {
	for i := len(h.zones) - 1; i >= 0; i-- {
		if h.zones[i].Rect.Contains(x, y) {
			return h.zones[i], true
		}
	}
	return HitZone{}, false
}

// FindByKind returns the first zone of the given kind.
func (h *HitMap) FindByKind(kind ZoneKind) (HitZone, bool) {
	for _, z := range h.zones {
		if z.Kind == kind {
			return z, true
		}
	}
	return HitZone{}, false
}
