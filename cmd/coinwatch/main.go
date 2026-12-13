package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/astro1961/coinwatch/internal/render"
	"github.com/astro1961/coinwatch/internal/ui"
)

func main() {
	var (
		providerID = flag.String("provider", "", "Market data provider (binance, okx, bybit, coingecko, blockscout, ethplorer, etherscan, coinmarketcap, demo, or custom ID)")
		lang       = flag.String("lang", "", "Interface language (ru, en)")
		themePath  = flag.String("theme", "", "Path to a btop .theme file (auto-loads ~/.config/btop/themes/current.theme)")
		mono       = flag.Bool("mono", false, "Disable ANSI colors (monochrome mode)")
		demo       = flag.Bool("demo", false, "Run with offline synthetic market data")
		once       = flag.Bool("once", false, "Render one frame to stdout and exit")
		width      = flag.Int("width", 120, "Frame width for --once mode")
		height     = flag.Int("height", 36, "Frame height for --once mode")
		interval   = flag.Duration("interval", 15*time.Second, "Market refresh interval")
		cfgPath    = flag.String("config", "", "Custom config file path")
		version    = flag.Bool("version", false, "Print version and exit")
	)
	flag.Parse()

	if *version {
		fmt.Printf("coinwatch %s\n", ui.AppVersion)
		return
	}

	th := render.LoadTheme(*themePath, *mono)

	model := ui.NewModel(ui.Options{
		ProviderID:    *providerID,
		Lang:          *lang,
		ConfigPath:    *cfgPath,
		Theme:         th,
		Interval:      *interval,
		Demo:          *demo,
		DisableStream: *once,
		Width:         *width,
		Height:        *height,
	})
	defer model.Close()

	if *once {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if err := model.LoadSync(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "coinwatch: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(model.View())
		return
	}

	prog := tea.NewProgram(
		model,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
	)
	if _, err := prog.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "coinwatch: %v\n", err)
		os.Exit(1)
	}
}
