package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 自动更新: 新版本发布在 GitHub 仓库 openneno/neno_desktop 的 Releases 中(mygo.json 的 updates),
// 由 mygo 校验签名后下载安装。启动后在后台检查一次, 之后每 12 小时检查一次。

const updateInterval = 12 * time.Hour

type updateState struct {
	checking   bool
	installing bool
	progress   float64
	found      *mygo.Update
	message    string
	notified   string // 已经提示过的版本
}

// startUpdateChecks 在后台定期检查更新。
func (a *App) startUpdateChecks() {
	if !mygo.Updater.Enabled() {
		return // 开发版本, 或没有写入安装目录的权限
	}
	go func() {
		timer := time.NewTimer(20 * time.Second)
		for {
			select {
			case <-a.ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			a.post(func() { a.checkForUpdates(false) })
			timer.Reset(updateInterval)
		}
	}()
}

// checkForUpdates 检查更新; manual 表示用户点击了"检查更新", 没有新版本时也要告诉用户。
func (a *App) checkForUpdates(manual bool) {
	u := &a.update
	if u.checking || u.installing {
		return
	}
	if !mygo.Updater.Enabled() {
		if manual {
			u.message = "这个版本不能自动更新(开发版本, 或没有写入安装目录的权限)"
		}
		return
	}
	u.checking, u.message = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		defer cancel()
		up, err := mygo.Updater.Check(ctx)
		a.post(func() {
			u.checking = false
			switch {
			case err != nil:
				if manual {
					u.message = "检查更新失败, 请稍后重试"
				}
			case up == nil:
				u.found = nil
				if manual {
					u.message = "已经是最新版本"
				}
			default:
				u.found = up
				if !manual && u.notified != up.Version {
					u.notified = up.Version
					a.pendingUpdateToast = up.Version
				}
			}
		})
	}()
}

// installUpdate 下载并安装新版本, 完成后重新启动。
func (a *App) installUpdate() {
	u := &a.update
	up := u.found
	if up == nil || u.installing {
		return
	}
	u.installing, u.progress, u.message = true, 0, ""
	go func() {
		err := up.Install(a.ctx, func(done, total int64) {
			if total > 0 {
				a.post(func() { u.progress = float64(done) / float64(total) })
			}
		})
		a.post(func() {
			u.installing = false
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					u.message = "更新失败: " + err.Error()
				}
				return
			}
			a.engine.SyncNow()
			a.quitForUpdate()
		})
	}()
}

// aboutSection 是设置页的"关于": 版本和检查更新。
func (a *App) aboutSection(c *ui.Context) {
	p := a.pal
	u := &a.update
	ui.Column(c).Gap(10).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			version := a.appVersion
			if version == "" {
				version = "开发版本"
			}
			ui.Text(c, "当前版本 "+version).FontSize(13).Grow(1)
			switch {
			case u.installing:
				ui.Progress(c, u.progress).Width(160).Label("下载进度")
				ui.Text(c, fmt.Sprintf("%.0f%%", u.progress*100)).FontSize(12).TextColor(p.ink3).FontFeatures("tnum")
			case u.found != nil:
				if ui.PrimaryButton(c, "安装 "+u.found.Version+" 并重启").Clicked() {
					a.installUpdate()
				}
			default:
				b := ui.Button(c, "").Disabled(u.checking).Children(func() {
					ui.Icon(c, icRefresh)
					ui.Text(c, "检查更新").SingleLine()
				})
				if b.Clicked() {
					a.checkForUpdates(true)
				}
				if u.checking {
					ui.Spinner(c)
				}
			}
		})
		if u.message != "" {
			ui.Text(c, u.message).FontSize(12).TextColor(p.ink3)
		}
		if u.found != nil && u.found.Notes != "" && !u.installing {
			ui.Text(c, u.found.Notes).FontSize(12).TextColor(p.ink2).Selectable().
				Padding(8, 10).Radius(8).Background(p.surface2)
		}
		ui.Row(c).Gap(14).Children(func() {
			for _, l := range []struct{ label, url string }{
				{"桌面版源码", "https://github.com/openneno/neno_desktop"},
				{"所有版本", "https://github.com/openneno/neno_desktop/releases"},
				{"网页版", "https://neno.pages.dev/"},
			} {
				t := ui.Text(c.Key(l.label), l.label).FontSize(12).TextColor(p.primaryText).Cursor(ui.CursorPointer)
				if t.Clicked() {
					url := l.url
					go mygo.Shell.OpenExternal(url)
				}
			}
		})
	})
}
