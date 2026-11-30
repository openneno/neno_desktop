// genicons 用界面中的 Logo(主题色圆角方块 + 白色羽毛笔)生成应用图标和托盘图标:
//
//	go run ./internal/tools/genicons
//
// 写入 resources/icon.png(1024×1024, 应用、安装包、窗口和任务栏的图标)
// 和 resources/tray.png(64×64, 托盘图标)。
package main

import (
	"image/png"
	"log"
	"os"

	"github.com/egoist/mygo/ui"
)

// 与侧栏 Logo 相同: 30 的方块, 圆角 8, 图标 18。
const (
	radiusRatio = 8.0 / 30
	glyphRatio  = 18.0 / 30
)

var green = ui.Hex("#00c950") // 薄荷绿 500, 默认主题色

func render(path string, dips, scale float32, margin float32) {
	svg, err := os.ReadFile("resources/icons/quill-pen-fill.svg")
	if err != nil {
		log.Fatal(err)
	}
	quill := ui.MustParseSVG(svg)
	size := dips * (1 - 2*margin)
	img := ui.Render(func(c *ui.Context) {
		c.SetTheme(ui.LightTheme())
		c.Root().Background(ui.Transparent)
		ui.Box(c).Fill().Center().Children(func() {
			ui.Box(c).Size(size, size).Radius(size * radiusRatio).Background(green).Center().Children(func() {
				ui.Icon(c, quill).FontSize(size * glyphRatio).TextColor(ui.RGB(255, 255, 255))
			})
		})
	}, int(dips), int(dips), scale)
	f, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %s (%dx%d)", path, img.Bounds().Dx(), img.Bounds().Dy())
}

func main() {
	render("resources/icon.png", 256, 4, 0.04)
	render("resources/tray.png", 32, 2, 0)
}
