package tray

import (
	"fmt"
	"math"
	"strings"
)

const iconSize = 32

// Status is the compact RIGHT NOW state displayed by the Windows tray icon.
type Status struct {
	Level        string
	Label        string
	P90LatencyMS float64
	LossPct      float64
}

// Config contains callbacks owned by the application lifecycle.
type Config struct {
	OpenDashboard func()
	RequestStop   func()
}

// Controller is safe for calls from measurement and shutdown goroutines.
type Controller interface {
	Update(Status)
	Close()
}

type disabledController struct{}

// Disabled returns a no-op controller for disabled or unavailable tray UI.
func Disabled() Controller { return disabledController{} }

func (disabledController) Update(Status) {}
func (disabledController) Close()        {}

type rgb struct {
	r byte
	g byte
	b byte
}

type iconBitmap struct {
	andMask []byte
	xorBits []byte
}

func normalizeStatus(status Status) Status {
	status.Level = strings.ToLower(strings.TrimSpace(status.Level))
	switch status.Level {
	case "excellent", "good", "poor", "critical", "offline", "checking":
	default:
		status.Level = "checking"
	}
	if strings.TrimSpace(status.Label) == "" {
		status.Label = strings.ToUpper(status.Level)
	}
	status.Label = strings.ToUpper(strings.TrimSpace(status.Label))
	return status
}

func statusTooltip(status Status) string {
	status = normalizeStatus(status)
	if status.Level == "checking" {
		return "Constatra — CHECKING"
	}
	if status.Level == "offline" {
		return fmt.Sprintf("Constatra — OFFLINE — %.0f%% probe loss", clamp(status.LossPct, 0, 100))
	}
	return fmt.Sprintf(
		"Constatra — %s — %.0f ms p90 — %.1f%% probe loss",
		status.Label,
		math.Max(0, status.P90LatencyMS),
		clamp(status.LossPct, 0, 100),
	)
}

func renderStatusIcon(level string) iconBitmap {
	status := normalizeStatus(Status{Level: level})
	background, bars := iconPalette(status.Level)
	andMask := make([]byte, iconSize*iconSize/8)
	for index := range andMask {
		andMask[index] = 0xff
	}
	xorBits := make([]byte, iconSize*iconSize*4)

	setPixel := func(x, y int, color rgb) {
		if x < 0 || x >= iconSize || y < 0 || y >= iconSize {
			return
		}
		storageY := iconSize - 1 - y
		pixel := (storageY*iconSize + x) * 4
		xorBits[pixel] = color.b
		xorBits[pixel+1] = color.g
		xorBits[pixel+2] = color.r
		xorBits[pixel+3] = 0xff
		maskByte := storageY*(iconSize/8) + x/8
		andMask[maskByte] &^= 1 << (7 - uint(x%8))
	}

	center := float64(iconSize-1) / 2
	for y := 0; y < iconSize; y++ {
		for x := 0; x < iconSize; x++ {
			dx := float64(x) - center
			dy := float64(y) - center
			distance := math.Sqrt(dx*dx + dy*dy)
			switch {
			case distance <= 15.2 && distance >= 13.4:
				setPixel(x, y, rgb{r: 17, g: 24, b: 39})
			case distance < 13.4:
				setPixel(x, y, background)
			}
		}
	}

	switch status.Level {
	case "offline":
		for offset := -1; offset <= 1; offset++ {
			for step := 0; step < 15; step++ {
				setPixel(9+step+offset, 9+step, bars)
				setPixel(23-step+offset, 9+step, bars)
			}
		}
	case "checking":
		for _, centerX := range []int{10, 16, 22} {
			for y := 15; y <= 18; y++ {
				for x := centerX - 1; x <= centerX+1; x++ {
					setPixel(x, y, bars)
				}
			}
		}
	default:
		activeBars := map[string]int{"critical": 1, "poor": 2, "good": 3, "excellent": 4}[status.Level]
		for bar := 0; bar < activeBars; bar++ {
			xStart := 7 + bar*5
			yStart := 22 - bar*4
			for y := yStart; y <= 23; y++ {
				for x := xStart; x <= xStart+3; x++ {
					setPixel(x, y, bars)
				}
			}
		}
	}

	return iconBitmap{andMask: andMask, xorBits: xorBits}
}

func iconPalette(level string) (rgb, rgb) {
	ink := rgb{r: 15, g: 23, b: 42}
	switch level {
	case "excellent":
		return rgb{r: 37, g: 211, b: 102}, ink
	case "good":
		return rgb{r: 245, g: 207, b: 58}, ink
	case "poor":
		return rgb{r: 255, g: 146, b: 43}, ink
	case "critical":
		return rgb{r: 240, g: 68, b: 85}, ink
	case "offline":
		return rgb{r: 60, g: 70, b: 85}, rgb{r: 245, g: 247, b: 251}
	default:
		return rgb{r: 103, g: 117, b: 138}, rgb{r: 245, g: 247, b: 251}
	}
}

func clamp(value, minimum, maximum float64) float64 {
	return math.Max(minimum, math.Min(maximum, value))
}
