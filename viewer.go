package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/openneno/neno_desktop/internal/neno"
)

// 查看图片: 全窗口的暗色背景上只有图片本身, 与网页版 ViewPicture 一致:
// 点击图片以外的地方或按 Esc 关闭; 多张图片时左右箭头、← → 键或底部的缩略图切换。

// viewerItem 是一张图片: 笔记中已保存的(img), 或编辑器中还没有保存的(bmp)。
type viewerItem struct {
	img neno.Image
	bmp *ui.Bitmap
}

type viewerState struct {
	open  bool
	items []viewerItem
	index int
}

func (a *App) openViewer(items []viewerItem, index int) {
	if len(items) == 0 {
		return
	}
	a.viewer = viewerState{open: true, items: items, index: min(max(index, 0), len(items)-1)}
}

// viewerBitmap 返回查看用的图片; 大图还在加载时先显示缩略图。
func (a *App) viewerBitmap(it viewerItem) *ui.Bitmap {
	if it.bmp != nil {
		return it.bmp
	}
	if bmp := a.viewBitmap(it.img); bmp != nil {
		return bmp
	}
	return a.noteBitmap(it.img)
}

// thumbOf 返回底部缩略图条用的小图。
func (a *App) thumbOf(it viewerItem) *ui.Bitmap {
	if it.bmp != nil {
		return it.bmp
	}
	return a.noteBitmap(it.img)
}

func (a *App) viewerGo(delta int) {
	v := &a.viewer
	if i := v.index + delta; i >= 0 && i < len(v.items) {
		v.index = i
	}
}

func (a *App) pictureDialog(c *ui.Context) {
	v := &a.viewer
	if v.open && len(v.items) == 0 {
		v.open = false
	}
	white := ui.RGB(255, 255, 255)
	if !v.open {
		if len(a.views) > 0 && !a.share.open {
			a.releaseViews() // 关闭后释放大图
		}
		return
	}
	// 提前准备相邻的两张, 切换时不用等
	for _, i := range []int{v.index - 1, v.index + 1} {
		if i >= 0 && i < len(v.items) && v.items[i].bmp == nil {
			a.viewBitmap(v.items[i].img)
		}
	}
	ui.DialogBase(c, &v.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(10, 10, 12, 0.95)).Transition(backdropFade)
		panel.Fill().Label("查看图片")
		w, h := c.Size()
		multi := len(v.items) > 1
		if c.Shortcut(0, ui.KeyLeft) {
			a.viewerGo(-1)
		}
		if c.Shortcut(0, ui.KeyRight) {
			a.viewerGo(1)
		}
		if c.Shortcut(0, ui.KeyHome) {
			v.index = 0
		}
		if c.Shortcut(0, ui.KeyEnd) {
			v.index = len(v.items) - 1
		}

		// 圆形的半透明按钮
		round := func(ic *ui.SVG, label string, size float32, disabled bool) ui.Element {
			b := ui.Box(c.Key(label)).Size(size, size).Radius(size / 2).Center().Cursor(ui.CursorPointer).
				Role(ui.RoleButton).Label(label).Tooltip(label).Disabled(disabled).DimDisabled(false)
			bg := ui.RGBA(255, 255, 255, 0.1)
			if b.Hovered() && !disabled {
				bg = ui.RGBA(255, 255, 255, 0.22)
			}
			b.Background(bg).Children(func() {
				ui.Icon(c, ic).FontSize(size * 0.5).TextColor(white)
			})
			if disabled {
				b.Opacity(0.3)
			}
			return b
		}

		stage := ui.Column(c).Fill().Children(func() {
			// 图片区域: 图片以外的地方点击关闭
			area := ui.Box(c.Key("area")).Grow(1).MinHeight(0).Center().Padding(24, 72)
			onImage := false
			area.Children(func() {
				it := v.items[v.index]
				bmp := a.viewerBitmap(it)
				if bmp == nil {
					ui.Spinner(c).TextColor(white).FontSize(24).Label("正在加载图片")
					return
				}
				reserve := float32(48)
				if multi {
					reserve = 130
				}
				// 按图片比例算出显示的大小: 大图还在加载时, 缩略图先放大到同样的位置
				bw, bh := bmp.Size()
				boxW, boxH := w-144, h-reserve-48
				dw, dh := float32(bw), float32(bh)
				if it.img.Key != "" {
					if full := a.views[it.img.Key]; (full == nil || full.bmp == nil) && max(bw, bh) >= thumbEdge {
						// 缩略图: 用原图的比例, 尺寸按可用空间
						dw, dh = dw*8, dh*8
					}
				}
				if scale := min(boxW/dw, boxH/dh, 1); scale < 1 {
					dw, dh = dw*scale, dh*scale
				}
				img := ui.Image(c.Key(v.index), bmp).Fit(ui.Contain).Radius(8).Size(dw, dh).
					Shadow(0, 16, 40, -8, ui.RGBA(0, 0, 0, 0.6)).
					Label(fmt.Sprintf("第 %d 张, 共 %d 张", v.index+1, len(v.items)))
				// 切换时淡入
				img.Transition(ui.ElementTransition{Duration: motionBase, Enter: &ui.Motion{Opacity: 0, Scale: 0.97}})
				onImage = img.Hovered()
			})
			if area.Clicked() && !onImage {
				v.open = false
			}
			// 底部: 序号和缩略图
			if multi {
				ui.Column(c).AlignItems(ui.Center).Gap(10).Padding(0, 0, 20, 0).Shrink(0).Children(func() {
					ui.Row(c).Gap(8).Children(func() {
						for i, it := range v.items {
							bmp := a.thumbOf(it)
							th := ui.Box(c.Key(i)).Size(44, 44).Radius(8).Clip().Cursor(ui.CursorPointer).
								Role(ui.RoleButton).Label(fmt.Sprintf("第 %d 张", i+1)).Background(ui.RGBA(255, 255, 255, 0.08))
							switch {
							case i == v.index:
								th.Border(2, white)
							case th.Hovered():
								th.Opacity(0.9)
							default:
								th.Opacity(0.5)
							}
							th.Children(func() {
								if bmp != nil {
									ui.Image(c, bmp).Size(44, 44).Fit(ui.Cover)
								}
							})
							if th.Clicked() {
								v.index = i
							}
						}
					})
					ui.Text(c, fmt.Sprintf("%d / %d", v.index+1, len(v.items))).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.7)).FontFeatures("tnum")
				})
			}
		})
		_ = stage

		// 关闭按钮和左右箭头浮在上面
		round(icClose, "关闭 (Esc)", 36, false).Attach(ui.AnchorTopRight, ui.AnchorTopRight).Top(16).Right(16).OnClick(func() { v.open = false })
		if multi {
			// 到了第一张或最后一张时不显示那一侧的箭头
			if v.index > 0 {
				prev := round(icArrowLeft, "上一张 (←)", 44, false).Attach(ui.AnchorLeft, ui.AnchorLeft).Left(16)
				if prev.Clicked() {
					a.viewerGo(-1)
				}
			}
			if v.index < len(v.items)-1 {
				next := round(icArrowRight, "下一张 (→)", 44, false).Attach(ui.AnchorRight, ui.AnchorRight).Right(16)
				if next.Clicked() {
					a.viewerGo(1)
				}
			}
		}
	})
}
