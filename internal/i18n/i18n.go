package i18n

import "strings"

// Lang represents a supported UI language code.
type Lang string

const (
	LangRU Lang = "ru"
	LangEN Lang = "en"
)

// AllLanguages lists selectable UI languages in Settings.
var AllLanguages = []Lang{LangRU, LangEN}

// Normalize returns a valid language code ("ru" or "en"), defaulting to "ru".
func Normalize(code string) Lang {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "en", "en-us", "en-gb":
		return LangEN
	default:
		return LangRU
	}
}

// DisplayName returns the human-readable name of the language.
func DisplayName(l Lang) string {
	switch l {
	case LangEN:
		return "English (EN)"
	default:
		return "Русский (RU)"
	}
}

// Strings holds all localized UI strings for a single language.
type Strings struct {
	// Topbar
	PortfolioLabel string
	SettingsBtn    string

	// Chart panel
	ChartTitleSingle   string
	ChartTitleOverlay  string
	VolWord            string
	Vol24hWord         string
	ZoomLabel          string
	ModeSmooth         string
	ModeBraille        string
	ModeCandles        string
	BtnZoom            string
	BtnBack            string
	LoadingChart       string
	NotEnoughData      string
	LoadingOlder       string
	OriginPrefix       string

	// Table panel
	TableTitle         string
	CoinsCountFmt      string
	FilterPlaceholder  string
	FilterClearHint    string
	TableHints         string
	ColTicker          string
	ColName            string
	ColPrice           string
	ColChg24h          string
	ColVol24h          string
	ColHoldings        string
	ColValue           string
	ColPnL             string
	ColGas             string
	SecPinnedFmt       string
	SecMarket          string
	NoCoinsMatching    string
	LoadingMarkets     string

	// Inspector
	InspOpen   string
	InspHigh   string
	InspLow    string
	InspClose  string
	InspPrice  string
	InspRange  string
	InspNA     string
	InspOvlTag string

	// Footer
	FooterMain       string
	FooterFullscreen string
	UpdatedFmt       string
	Refreshing       string
	FetchingMarkets  string
	SwitchingFmt     string
	FallbackFmt      string
	ConfigErrFmt     string
	SaveErrFmt       string

	// Portfolio modal
	PortTitlePrefix string
	PortHintRight   string
	PortAmountFmt   string
	PortBuyPrice    string
	PortFooterHint  string
	PortAutoPinNote string
	ErrInvalidAmt   string
	ErrInvalidPrice string

	// Settings modal
	SettingsTitle     string
	SettingsHintRight string
	SettingsLang      string
	SettingsProvider  string
	SettingsKeysSec   string
	SettingsCustomSec string
	SettingsNoCustom  string
	SettingsAddHint   string
	SettingsSavedMsg  string
	SettingsEditHint  string
	SettingsAddTitle  string
	SettingsFieldName string
	SettingsFieldKind string
	SettingsFieldURL  string
	SettingsFieldKey  string
	SettingsAddFooter string
	SettingsErrEmpty  string

	// Help
	HelpTitle string
	HelpClose string
	HelpLines []string
}

var ruStrings = Strings{
	PortfolioLabel: "Портфель",
	SettingsBtn:    " ⚙ ",

	ChartTitleSingle:  "%s · график и %s",
	ChartTitleOverlay: "наложение (%d) · сравнение %% и %s",
	VolWord:           "объём",
	Vol24hWord:        "объём 24ч",
	ZoomLabel:         "зум %d%% · %s",
	ModeSmooth:        "Линия",
	ModeBraille:       "Точки",
	ModeCandles:       "Свечи",
	BtnZoom:           " ⛶ Зум ",
	BtnBack:           " ✕ Назад ",
	LoadingChart:      "Загрузка графика...",
	NotEnoughData:     "Недостаточно данных для графика",
	LoadingOlder:      "◌ загрузка истории...",
	OriginPrefix:      "TGE/листинг",

	TableTitle:        "рынок и портфель",
	CoinsCountFmt:     "%d монет · %d закреп.",
	FilterPlaceholder: "Фильтр тикера (BTC, SOL...)",
	FilterClearHint:   "  (Esc сброс)",
	TableHints:        "[p] Пин  [o] Налож.  [K/J] ↑↓  [e] Портф.  [,] Настр.",
	ColTicker:         "ТИКЕР",
	ColName:           "НАЗВАНИЕ",
	ColPrice:          "ЦЕНА",
	ColChg24h:         "24Ч%",
	ColVol24h:         "ОБЪЁМ 24Ч",
	ColHoldings:       "КОЛ-ВО",
	ColValue:          "СУММА",
	ColPnL:            "PNL%",
	ColGas:            "ГАЗ",
	SecPinnedFmt:      "★ ЗАКРЕПЛЁННЫЕ / ПОРТФЕЛЬ (%d)",
	SecMarket:         "── РЫНОК ──",
	NoCoinsMatching:   "Нет монет по фильтру",
	LoadingMarkets:    "Загрузка рынка...",

	InspOpen:   "Откр",
	InspHigh:   "Макс",
	InspLow:    "Мин",
	InspClose:  "Закр",
	InspPrice:  "Цена",
	InspRange:  "Диапаз",
	InspNA:     "н/д",
	InspOvlTag: "СРАВН.",

	FooterMain:       " [Enter] Полный экран  [Shift+←→/Drag] Прокрутка X  [Колесо/+-] Зум  [Клик] Цена  [o] Налож.  [p] Пин  [,] Настройки  [?] Помощь",
	FooterFullscreen: " [Esc/Enter] Назад  [Shift+←→/Drag/◄━►] Прокрутка до TGE  [Колесо/+-] Зум  [0] 100%  [Клик] Инспектор  [c] Режим  [,] Настр.",
	UpdatedFmt:       "Обновл. %s",
	Refreshing:       "Обновление...",
	FetchingMarkets:  "Загрузка рынка...",
	SwitchingFmt:     "Переключение на %s...",
	FallbackFmt:      "Резерв: %s → %s",
	ConfigErrFmt:     "Ошибка конфига (автосохр. выкл): %v",
	SaveErrFmt:       "Ошибка сохранения: %v",

	PortTitlePrefix: "портфель · ",
	PortHintRight:   "Enter сохр. · Esc отмена",
	PortAmountFmt:   "Количество (%s):",
	PortBuyPrice:    "Цена покупки (USD):",
	PortFooterHint:  "Tab: поле • 0 удаляет позицию",
	PortAutoPinNote: "Монеты с балансом закрепляются сверху.",
	ErrInvalidAmt:   "Некорректное количество",
	ErrInvalidPrice: "Некорректная цена покупки",

	SettingsTitle:     "настройки · язык и источники данных",
	SettingsHintRight: "↑↓ выбор · Enter изм. · Esc закрыть",
	SettingsLang:      "Язык интерфейса",
	SettingsProvider:  "Активный источник",
	SettingsKeysSec:   "API-ключи (платные / расширенные тарифы)",
	SettingsCustomSec: "Пользовательские источники данных",
	SettingsNoCustom:  "  (нет добавленных — нажмите [a] чтобы добавить)",
	SettingsAddHint:   "[a] Добавить источник  [d] Удалить  [Enter/←→] Изменить",
	SettingsSavedMsg:  "Настройки сохранены",
	SettingsEditHint:  "Введите значение · Enter сохранить · Esc отмена",
	SettingsAddTitle:  "новый источник данных",
	SettingsFieldName: "Название (напр. MyProxy):",
	SettingsFieldKind: "Протокол (←→ сменить):",
	SettingsFieldURL:  "Base URL (https://...):",
	SettingsFieldKey:  "API-ключ (опционально):",
	SettingsAddFooter: "Tab: следующее поле · Enter: добавить · Esc: отмена",
	SettingsErrEmpty:  "Заполните название и URL (http/https)",

	HelpTitle: "coinwatch · справка",
	HelpClose: "Esc / ? закрыть",
	HelpLines: []string{
		"Навигация, фильтр и портфель",
		"  ↑/↓, j/k, Клик      Выбрать монету / обновить график",
		"  /                   Живой фильтр по тикеру или названию",
		"  p / Клик ★          Закрепить / открепить монету наверху",
		"  K/J, Shift+↑/↓      Переместить закреплённую монету ↑ / ↓",
		"  e                   Редактировать портфель (кол-во и цену)",
		"  H / Клик [H]        Скрыть / показать суммы портфеля",
		"  , / F2 / Клик ⚙     Настройки: язык (RU/EN), API-ключи, источники",
		"",
		"График, наложение, зум и история до TGE",
		"  o / Клик ●          Наложить / убрать монету (авто-шкала %)",
		"  c                   Режим: Линия (╭─╯) / Точки / Свечи",
		"  Enter / z           Полноэкранный график с зумом",
		"  Клик по графику / i Инспектор цены, OHLC, % и объёма",
		"  Колесо / + / - / 0  Зум (>100% / <100%) / сброс 100%",
		"  Shift+←→ / Drag     Прокрутка по оси X (дозагрузка до TGE)",
		"  [ / ] / Клик TF     Интервал (15m..1W, 1M, 6M, 1Y)",
		"  S / Клик провайдера Быстро переключить источник данных",
	},
}

var enStrings = Strings{
	PortfolioLabel: "Portfolio",
	SettingsBtn:    " ⚙ ",

	ChartTitleSingle:  "%s · chart & %s",
	ChartTitleOverlay: "overlay (%d) · %% compare & %s",
	VolWord:           "volume",
	Vol24hWord:        "24h vol",
	ZoomLabel:         "zoom %d%% · %s",
	ModeSmooth:        "Smooth",
	ModeBraille:       "Braille",
	ModeCandles:       "Candles",
	BtnZoom:           " ⛶ Zoom ",
	BtnBack:           " ✕ Back ",
	LoadingChart:      "Loading chart data...",
	NotEnoughData:     "Not enough data for chart",
	LoadingOlder:      "◌ loading history...",
	OriginPrefix:      "TGE/listing",

	TableTitle:        "markets & portfolio",
	CoinsCountFmt:     "%d coins · %d pinned",
	FilterPlaceholder: "Filter ticker (BTC, SOL...)",
	FilterClearHint:   "  (Esc clear)",
	TableHints:        "[p] Pin  [o] Overlay  [K/J] ↑↓  [e] Hold  [,] Settings",
	ColTicker:         "TICKER",
	ColName:           "NAME",
	ColPrice:          "PRICE",
	ColChg24h:         "24H%",
	ColVol24h:         "24H VOL",
	ColHoldings:       "HOLDINGS",
	ColValue:          "VALUE",
	ColPnL:            "PNL%",
	ColGas:            "GAS",
	SecPinnedFmt:      "★ PINNED / PORTFOLIO (%d)",
	SecMarket:         "── MARKET ──",
	NoCoinsMatching:   "No coins matching filter",
	LoadingMarkets:    "Loading market data...",

	InspOpen:   "Open",
	InspHigh:   "High",
	InspLow:    "Low",
	InspClose:  "Close",
	InspPrice:  "Price",
	InspRange:  "Range",
	InspNA:     "n/a",
	InspOvlTag: "OVERLAY",

	FooterMain:       " [Enter] Fullscreen  [Shift+←→/Drag] Scroll X  [Wheel/+-] Zoom  [Click] Inspect  [o] Overlay  [p] Pin  [,] Settings  [?] Help",
	FooterFullscreen: " [Esc/Enter] Back  [Shift+←→/Drag/◄━►] Scroll to TGE  [Wheel/+-] Zoom  [0] 100%  [Click] Inspect  [c] Mode  [,] Settings",
	UpdatedFmt:       "Updated %s",
	Refreshing:       "Refreshing...",
	FetchingMarkets:  "Fetching markets...",
	SwitchingFmt:     "Switching to %s...",
	FallbackFmt:      "Fallback: %s → %s",
	ConfigErrFmt:     "Config err (autosave off): %v",
	SaveErrFmt:       "Save err: %v",

	PortTitlePrefix: "portfolio · ",
	PortHintRight:   "Enter save · Esc cancel",
	PortAmountFmt:   "Amount (%s):",
	PortBuyPrice:    "Buy Price (USD, opt):",
	PortFooterHint:  "Tab: switch field • Set 0 to remove holding",
	PortAutoPinNote: "Coins with holdings auto-pin to the top.",
	ErrInvalidAmt:   "Invalid amount",
	ErrInvalidPrice: "Invalid buy price",

	SettingsTitle:     "settings · language & data sources",
	SettingsHintRight: "↑↓ select · Enter edit · Esc close",
	SettingsLang:      "Interface Language",
	SettingsProvider:  "Active Data Source",
	SettingsKeysSec:   "Provider API Keys (free / paid tiers)",
	SettingsCustomSec: "Custom Data Sources",
	SettingsNoCustom:  "  (none yet — press [a] to add a custom source)",
	SettingsAddHint:   "[a] Add source  [d] Delete  [Enter/←→] Edit/Cycle",
	SettingsSavedMsg:  "Settings saved",
	SettingsEditHint:  "Type value · Enter save · Esc cancel",
	SettingsAddTitle:  "add custom data source",
	SettingsFieldName: "Display Name (e.g. MyProxy):",
	SettingsFieldKind: "Protocol (←→ cycle):",
	SettingsFieldURL:  "Base URL (https://...):",
	SettingsFieldKey:  "API Key (optional):",
	SettingsAddFooter: "Tab: next field · Enter: add · Esc: cancel",
	SettingsErrEmpty:  "Name and http(s) URL are required",

	HelpTitle: "coinwatch · help",
	HelpClose: "Esc / ? to close",
	HelpLines: []string{
		"Navigation, Filter & Portfolio",
		"  ↑/↓, j/k, Click     Select coin / update chart",
		"  /                   Live filter by ticker or name",
		"  p / Click ★         Pin / unpin coin to top section",
		"  K/J, Shift+↑/↓      Move pinned coin up / down",
		"  e                   Edit portfolio holdings & buy price",
		"  H / Click [H]       Hide / show portfolio balances",
		"  , / F2 / Click ⚙    Settings: language (RU/EN), API keys, sources",
		"",
		"Chart, Overlay, Zoom & History Backfill to TGE",
		"  o / Click ●         Add / remove coin in overlay (auto %)",
		"  c                   Cycle Smooth (╭─╯) / Braille / Candles",
		"  Enter / z           Fullscreen chart with zoom & pan",
		"  Click Chart / i     Inspect price, OHLC, % & volume",
		"  Wheel / + / - / 0   Zoom in (>100%) / out (<100%) / reset 100%",
		"  Shift+←→ / Drag     Scroll X-axis (auto-backfills back to TGE)",
		"  [ / ] / Click TF    Switch range (15m..1W, 1M, 6M, 1Y)",
		"  S / Click Provider  Quick cycle active data source",
	},
}

// For returns the localized Strings struct for lang.
func For(lang Lang) Strings {
	if Normalize(string(lang)) == LangEN {
		return enStrings
	}
	return ruStrings
}
