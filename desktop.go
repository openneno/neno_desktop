package main

import (
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 常驻后台相关: 关闭窗口时的行为, 开机时启动, 每日回顾提醒。

var reminderTimes = []string{"08:00", "09:00", "10:00", "12:00", "18:00", "20:00", "21:00", "22:00"}

// closeToTray 返回关闭窗口时是否留在托盘(默认), 否则退出。
func (a *App) closeToTray() bool { return a.cfg.s.CloseAction != "quit" }

// trayNotice 第一次关闭窗口到托盘时提示一次, 免得以为程序已经退出。
func (a *App) trayNotice() {
	if a.cfg.s.TrayNoticeShown {
		return
	}
	a.cfg.s.TrayNoticeShown = true
	a.cfg.save()
	a.notify("", "NENO 仍在后台运行", "按 Ctrl+Shift+N 随时快速记录, 点击托盘图标打开窗口。可以在 设置 → 桌面 中改为关闭时退出。", a.showMain)
}

// systemNotify 显示系统通知。
func systemNotify(id, title, body string, onClick func()) {
	n := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body})
	n.OnClick(onClick)
	go func() {
		if err := n.Show(); err != nil {
			log.Printf("显示通知失败: %v", err)
		}
	}()
}

// startReminder 在每天设定的时间提醒回顾笔记。
func (a *App) startReminder() {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-t.C:
				a.post(a.checkReminder)
			}
		}
	}()
}

func (a *App) checkReminder() {
	s := &a.cfg.s
	if !s.ReminderEnabled || len(a.notes) == 0 {
		return
	}
	now := time.Now()
	today := now.Format("2006-01-02")
	if s.LastReminder == today || now.Format("15:04") < a.reminderTime() {
		return
	}
	s.LastReminder = today
	a.cfg.save()
	a.notify("daily-review", "每日回顾",
		fmt.Sprintf("从 %d 条笔记中为你挑选了 %d 条, 点击开始回顾。", len(a.notes), min(reviewCount, len(a.notes))),
		func() {
			a.post(func() {
				a.page = pageDaily
				a.daily.loaded = false
			})
			a.showMain()
		})
}

func (a *App) reminderTime() string {
	if a.cfg.s.ReminderTime == "" {
		return "21:00"
	}
	return a.cfg.s.ReminderTime
}

// desktopSection 是设置页的"桌面"。
func (a *App) desktopSection(c *ui.Context) {
	p := a.pal
	s := &a.cfg.s
	row := func(label string, fn func()) {
		ui.Row(c.Key(label)).Gap(12).AlignItems(ui.Center).MinHeight(34).Children(func() {
			ui.Text(c, label).FontSize(13).Grow(1)
			fn()
		})
	}
	ui.Column(c).Gap(6).Children(func() {
		row("关闭窗口时", func() {
			choice := 0
			if !a.closeToTray() {
				choice = 1
			}
			if ui.Segmented(c, &choice, "留在托盘", "退出 NENO").Changed() {
				s.CloseAction = map[int]string{0: "", 1: "quit"}[choice]
				a.cfg.save()
			}
		})
		row("开机时启动(在托盘中运行)", func() {
			on := a.openAtLogin
			if ui.Switch(c, &on).Label("开机时启动").Changed() {
				if err := a.setOpenAtLogin(on); err != nil {
					a.sets.desktopMsg = "设置失败: " + err.Error()
				} else {
					a.openAtLogin, a.sets.desktopMsg = on, ""
				}
			}
		})
		row("每日回顾提醒", func() {
			if s.ReminderEnabled {
				t := a.reminderTime()
				if ui.Select(c, &t, reminderTimes).Width(100).Label("提醒时间").Changed() {
					s.ReminderTime = t
					s.LastReminder = "" // 改了时间, 今天还可以提醒
					a.cfg.save()
				}
			}
			on := s.ReminderEnabled
			if ui.Switch(c, &on).Label("每日回顾提醒").Changed() {
				s.ReminderEnabled = on
				if on && time.Now().Format("15:04") >= a.reminderTime() {
					s.LastReminder = time.Now().Format("2006-01-02") // 今天的时间已过, 从明天开始
				}
				a.cfg.save()
			}
		})
		if a.sets.desktopMsg != "" {
			ui.Text(c, a.sets.desktopMsg).FontSize(12).TextColor(p.danger)
		}
		ui.Divider(c).Margin(6, 0)
		ui.Text(c, "快捷键").FontSize(13).Bold()
		ui.Grid(c).ColumnTracks(ui.FitContent(), ui.Fr(1)).GapX(18).GapY(6).Children(func() {
			for _, k := range [][2]string{
				{"Ctrl+Shift+N", "在任何地方打开快速记录小窗"},
				{"Ctrl+K", "命令面板: 执行操作、跳到标签、查找笔记"},
				{"N", "新建笔记"},
				{"↑ ↓ / J K", "在笔记间移动"},
				{"Enter / E", "编辑选中的笔记"},
				{"R", "批注选中的笔记"},
				{"Delete", "删除选中的笔记"},
				{"/ 或 Ctrl+F", "搜索"},
				{`Ctrl+\`, "显示或隐藏侧栏"},
				{"Ctrl+Enter", "发送 / 保存"},
			} {
				ui.Text(c.Key(k[0]), k[0]).FontSize(12).FontFeatures("tnum").Padding(1, 6).Radius(4).Background(p.surface2)
				ui.Text(c.Key(k[0]+"d"), k[1]).FontSize(12).TextColor(p.ink2)
			}
		})
	})
}
