package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 主题色, 与网页版 lib/theme.js 一致(Tailwind 色板)。
type themeColor struct {
	key, name string
	shades    map[int]string
}

var themeColors = []themeColor{
	{"green", "薄荷绿", map[int]string{50: "#f0fdf4", 100: "#dcfce7", 200: "#b9f8cf", 300: "#7bf1a8", 400: "#05df72", 500: "#00c950", 600: "#00a63e", 700: "#008236", 800: "#016630", 900: "#0d542b", 950: "#032e15"}},
	{"teal", "青碧", map[int]string{50: "#f0fdfa", 100: "#cbfbf1", 200: "#96f7e4", 300: "#46ecd5", 400: "#00d5be", 500: "#00bba7", 600: "#009689", 700: "#00786f", 800: "#005f5a", 900: "#0b4f4a", 950: "#022f2e"}},
	{"blue", "海湾蓝", map[int]string{50: "#eff6ff", 100: "#dbeafe", 200: "#bedbff", 300: "#8ec5ff", 400: "#51a2ff", 500: "#2b7fff", 600: "#155dfc", 700: "#1447e6", 800: "#193cb8", 900: "#1c398e", 950: "#162456"}},
	{"violet", "薰衣草紫", map[int]string{50: "#f5f3ff", 100: "#ede9fe", 200: "#ddd6ff", 300: "#c4b4ff", 400: "#a684ff", 500: "#8e51ff", 600: "#7f22fe", 700: "#7008e7", 800: "#5d0ec0", 900: "#4d179a", 950: "#2f0d68"}},
	{"rose", "樱花粉", map[int]string{50: "#fff1f2", 100: "#ffe4e6", 200: "#ffccd3", 300: "#ffa1ad", 400: "#ff637e", 500: "#ff2056", 600: "#ec003f", 700: "#c70036", 800: "#a50036", 900: "#8b0836", 950: "#4d0218"}},
	{"orange", "暖阳橙", map[int]string{50: "#fff7ed", 100: "#ffedd4", 200: "#ffd6a7", 300: "#ffb86a", 400: "#ff8904", 500: "#ff6900", 600: "#f54900", 700: "#ca3500", 800: "#9f2d00", 900: "#7e2a0c", 950: "#441306"}},
}

var themeModes = []struct{ key, name string }{
	{"light", "浅色"},
	{"dark", "深色"},
	{"system", "跟随系统"},
}

func findThemeColor(key string) themeColor {
	for _, c := range themeColors {
		if c.key == key {
			return c
		}
	}
	return themeColors[0]
}

// palette 是界面使用的颜色, 对应网页版 main.css 的 canvas / surface / ink / primary。
type palette struct {
	dark                       bool
	canvas, surface, surface2  ui.Color
	surface3, line, lineStrong ui.Color
	ink, ink2, ink3            ui.Color
	primary                    ui.Color // 按钮、选中项
	primaryText                ui.Color // 主题色的文字(链接、标签)
	primarySoft                ui.Color // 选中项的背景
	heat                       [4]ui.Color
	danger                     ui.Color
	shadow                     ui.Color
}

func makePalette(colorKey string, dark bool) palette {
	tc := findThemeColor(colorKey)
	s := func(n int) ui.Color { return ui.Hex(tc.shades[n]) }
	if dark {
		return palette{
			dark: true, canvas: ui.Hex("#0f1013"), surface: ui.Hex("#17191d"), surface2: ui.Hex("#202328"),
			surface3: ui.Hex("#2a2e34"), line: ui.RGBA(255, 255, 255, 0.07), lineStrong: ui.RGBA(255, 255, 255, 0.13),
			ink: ui.Hex("#e7e8ea"), ink2: ui.Hex("#a8adb5"), ink3: ui.Hex("#868c95"),
			primary: s(500), primaryText: s(300), primarySoft: s(500).Alpha(0.16),
			heat:   [4]ui.Color{ui.Hex("#2a2e34"), s(900), s(700), s(500)},
			danger: ui.Hex("#f87171"), shadow: ui.RGBA(0, 0, 0, 0.3),
		}
	}
	return palette{
		canvas: ui.Hex("#f6f6f3"), surface: ui.Hex("#ffffff"), surface2: ui.Hex("#f0f0ec"),
		surface3: ui.Hex("#e7e7e2"), line: ui.RGBA(28, 25, 23, 0.08), lineStrong: ui.RGBA(28, 25, 23, 0.14),
		ink: ui.Hex("#1d1f23"), ink2: ui.Hex("#565b63"), ink3: ui.Hex("#686d75"),
		primary: s(500), primaryText: s(700), primarySoft: s(100),
		heat:   [4]ui.Color{ui.Hex("#e7e7e2"), s(200), s(400), s(600)},
		danger: ui.Hex("#dc2626"), shadow: ui.RGBA(28, 25, 23, 0.06),
	}
}

// uiTheme 生成窗口的主题: 控件跟随 neno 的配色。
func (p palette) uiTheme() *ui.Theme {
	var t *ui.Theme
	if p.dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	t = t.WithAccent(p.primary)
	t.Background = p.canvas
	t.Surface = p.surface2
	t.SurfaceHover = p.surface3
	t.Border = p.lineStrong
	t.Text = p.ink
	t.TextMuted = p.ink3
	t.Danger = p.danger
	t.Radius = 8
	t.InactiveAccent = p.primary
	return t
}

// applyThemeSource 让系统标题栏等跟随设置的深浅模式。
func applyThemeSource(mode string) {
	switch mode {
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}
