# Coinwatch — План улучшений (Roadmap)

## Реализовано в v0.2.0

- [x] **Расширяемый исторический буфер до TGE / даты листинга** (`HistoryProvider.GetOHLCVBefore` для Binance, OKX `history-candles`, Bybit, CoinGecko `range`, Demo; бесшовный `prepend` через `Viewport.ShiftBy`; локальный файловый кэш `~/.cache/coinwatch/history/`).
- [x] **Окно настроек (`,` / `F2` / `[⚙]`)**: переключение языка интерфейса (`Русский` / `English`), выбор активного провайдера, ввод API-ключей (`CoinGecko Demo`, `CoinGecko Pro`, `CoinMarketCap Pro`) и добавление/удаление пользовательских источников данных без перезапуска.
- [x] **Новые провайдеры**: `Bybit` (бесплатный), `CoinMarketCap Pro` (гибрид с биржевыми OHLCV), обновлённый `CoinGecko` (Free / Demo / Pro) и пользовательские источники (`binance`/`okx`/`bybit`/`coingecko`-совместимые).
- [x] **Реалтайм WebSocket-поток (`StreamProvider`)**: живые тики цен и обновление крайней свечи для `Binance` и `OKX` (`● BINANCE WS`) с мягким фолбэком на REST.

## Следующие идеи (v0.3+)

- [ ] Настройка видимых колонок таблицы (`7D %`, `Market Cap`, `ATH %`) и выбор базовой валюты (`USD`, `EUR`, `BTC`).
- [ ] Ценовые алерты (`>`, `<`) с системными уведомлениями.
- [ ] Экспорт/импорт портфеля (CSV/JSON) и график суммарной стоимости портфеля.
- [ ] Поддержка WebSocket-потока для Bybit и клика мышью внутри модалки настроек.
