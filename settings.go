package main

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"

	"github.com/openneno/neno_desktop/internal/neno"
	"github.com/openneno/neno_desktop/internal/voice"
)

//go:embed resources/notion/syncAllNenoToNotion.yml
var notionSyncAll string

//go:embed resources/notion/syncNenoSingleItem.yml
var notionSyncOne string

type settingsState struct {
	desktopMsg  string
	asrInput    string
	asrInit     bool
	asrShow     bool
	asrBusy     bool
	asrResult   string
	busy        string
	notionToken string
	notionDB    string
	notionInit  bool
	notionMsg   string
	showShare   bool
	confirmOut  bool
}

func (a *App) settingsPage(c *ui.Context) {
	a.pageHeader(c, "设置", "", nil)
	a.pageBody(c, func() {
		a.settingSection(c, "同步", "笔记保存在你自己的 GitHub 私有仓库中, 无需服务器, 也可以完全离线使用。", func() {
			a.syncSection(c)
		})
		a.settingSection(c, "外观", "选择浅色, 深色或跟随系统, 以及喜欢的主题色。", func() {
			a.appearanceSection(c)
		})
		a.settingSection(c, "语音输入", "点击编辑器中的 麦克风 录音(每段最长 2 分钟), 由 DeepSeek 识别为文字, 自动识别语言。原始录音和识别出的原文会随笔记一起保存和同步。API Key 只保存在这台设备上。", func() {
			a.voiceSection(c)
		})
		a.settingSection(c, "桌面", "关闭窗口后可以留在托盘中运行, 随时用 Ctrl+Shift+N 快速记录。", func() {
			a.desktopSection(c)
		})
		a.settingSection(c, "数据", "把所有笔记和图片导出为一个备份文件, 或者从备份文件恢复。备份与网页版通用。", func() {
			a.dataSection(c)
		})
		a.settingSection(c, "同步到 Notion", "由仓库中的 GitHub Action 完成: 每次保存时增量同步, 也可以在仓库的 Actions 中手动执行全量同步。受 Notion API 限制, 只单向同步新增的笔记(不含图片), 修改和删除不会同步。", func() {
			a.notionSection(c)
		})
		a.settingSection(c, "关于", "NENO 桌面版, 基于 mygo 原生界面。新版本发布后会自动提示更新。", func() {
			a.aboutSection(c)
		})
		ui.Text(c, "NENO 桌面版 · 基于 mygo 原生界面").FontSize(12).TextColor(a.pal.ink3).AlignSelf(ui.Center).Margin(8, 0, 0, 0)
	})
}

func (a *App) settingSection(c *ui.Context, title, desc string, body func()) {
	p := a.pal
	a.card(c).Padding(18, 20).Gap(12).Children(func() {
		ui.Column(c).Gap(4).Children(func() {
			ui.Text(c, title).FontSize(15).Bold()
			if desc != "" {
				ui.Text(c, desc).FontSize(13).TextColor(p.ink3)
			}
		})
		body()
	})
}

// ---------- 外观 ----------

func (a *App) setThemeMode(mode string) {
	a.cfg.s.ThemeMode = mode
	a.cfg.save()
	applyThemeSource(mode)
	a.paletteKey = ""
}

func (a *App) appearanceSection(c *ui.Context) {
	p := a.pal
	ui.Row(c).Gap(8).Children(func() {
		for _, m := range themeModes {
			ic := map[string]*ui.SVG{"light": icSun, "dark": icMoon, "system": icComputer}[m.key]
			b := ui.Button(c.Key(m.key), "").Children(func() {
				ui.Icon(c, ic)
				ui.Text(c, m.name).SingleLine()
			})
			if a.cfg.s.ThemeMode == m.key {
				b.Background(p.primarySoft).TextColor(p.primaryText)
			}
			if b.Clicked() {
				a.setThemeMode(m.key)
			}
		}
	})
	ui.Row(c).Gap(10).Wrap().Children(func() {
		for _, tc := range themeColors {
			sel := a.cfg.s.ThemeColor == tc.key
			b := ui.Column(c.Key(tc.key)).AlignItems(ui.Center).Gap(6).Padding(8).Radius(10).Width(76).
				Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(tc.name).Transition(hoverFade)
			pressScale(b)
			if sel {
				b.Background(p.surface2)
			} else if b.Hovered() {
				b.Background(p.surface2)
			}
			b.Children(func() {
				dot := ui.Box(c).Size(28, 28).Radius(14).Background(ui.Hex(tc.shades[500])).Center()
				dot.Children(func() {
					if sel {
						ui.Icon(c, icCheck).FontSize(16).TextColor(ui.RGB(255, 255, 255))
					}
				})
				ui.Text(c, tc.name).FontSize(12).TextColor(p.ink2)
			})
			if b.Clicked() {
				a.cfg.s.ThemeColor = tc.key
				a.cfg.save()
				a.paletteKey = ""
			}
		}
	})
}

// ---------- 语音输入 ----------

func (a *App) voiceSection(c *ui.Context) {
	p := a.pal
	s := &a.sets
	if !s.asrInit {
		s.asrInit, s.asrInput = true, a.asrKey()
	}
	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "DeepSeek API Key").FontSize(13).Width(140)
			in := ui.TextInput(c, &s.asrInput).Placeholder("sk-...").Grow(1).Label("DeepSeek API Key")
			if !s.asrShow {
				in.Password()
			}
			if in.Changed() {
				s.asrResult = ""
			}
			if in.FocusLeft() || in.Submitted() {
				a.setAsrKey(s.asrInput)
			}
			eye, label := icEye, "显示"
			if s.asrShow {
				eye, label = icEyeOff, "隐藏"
			}
			if a.iconButton(c, eye, label).Clicked() {
				s.asrShow = !s.asrShow
			}
			check := ui.Button(c, "检测").Disabled(s.asrBusy || strings.TrimSpace(s.asrInput) == "")
			if check.Clicked() {
				a.setAsrKey(s.asrInput)
				s.asrBusy, s.asrResult = true, ""
				key := a.asrKey()
				go func() {
					ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
					defer cancel()
					_, err := voice.Transcribe(ctx, voice.Silence(500*time.Millisecond), key, "")
					a.post(func() {
						s.asrBusy = false
						if err != nil {
							s.asrResult = err.Error()
						} else {
							s.asrResult = "ok"
						}
					})
				}()
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			l := ui.Text(c, "获取 API Key").FontSize(13).TextColor(p.primaryText).Cursor(ui.CursorPointer)
			if l.Clicked() {
				go mygo.Shell.OpenExternal("https://platform.deepseek.com/api_keys")
			}
			switch {
			case s.asrBusy:
				ui.Spinner(c)
			case s.asrResult == "ok":
				ui.Icon(c, icCheck).FontSize(14).TextColor(p.primaryText)
				ui.Text(c, "API Key 可用").FontSize(12).TextColor(p.primaryText)
			case s.asrResult != "":
				ui.Text(c, "检测失败 | "+s.asrResult).FontSize(12).TextColor(p.danger)
			}
			if !voice.Supported() {
				ui.Text(c, "这个系统暂不支持录音, 可以播放其他设备录的语音").FontSize(12).TextColor(p.ink3)
			}
		})
	})
}

// ---------- 数据 ----------

func (a *App) dataSection(c *ui.Context) {
	busy := a.sets.busy != ""
	ui.Row(c).Gap(8).Children(func() {
		exp := ui.Button(c, "").Disabled(busy).Children(func() {
			ui.Icon(c, icDownload)
			ui.Text(c, "导出备份").SingleLine()
		})
		if exp.Clicked() {
			a.exportBackup()
		}
		imp := ui.Button(c, "").Disabled(busy).Children(func() {
			ui.Icon(c, icUpload)
			ui.Text(c, "从备份导入").SingleLine()
		})
		if imp.Clicked() {
			a.importBackup()
		}
		if busy {
			ui.Spinner(c)
			ui.Text(c, a.sets.busy).FontSize(13).TextColor(a.pal.ink3)
		}
	})
}

func (a *App) exportBackup() {
	win := a.win
	a.sets.busy = "正在导出..."
	go func() {
		defer win.Update(func() { a.sets.busy = "" })
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       "导出备份",
			DefaultPath: "nenodata.txt",
		})
		if err != nil || path == "" {
			return
		}
		data, err := a.store.Export()
		if err == nil {
			err = os.WriteFile(path, data, 0o644)
		}
		win.Update(func() {
			if err != nil {
				a.toast("导出失败: " + err.Error())
			} else {
				a.toast("已导出到 " + path)
				mygo.Shell.ShowItemInFolder(path)
			}
		})
	}()
}

func (a *App) importBackup() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   "从备份导入",
			Filters: []mygo.FileFilter{{Name: "NENO 备份", Extensions: []string{"txt", "json"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		win.Update(func() { a.sets.busy = "正在导入..." })
		data, err := os.ReadFile(paths[0])
		var res neno.ImportResult
		if err == nil {
			res, err = a.store.Import(data)
		}
		win.Update(func() {
			a.sets.busy = ""
			if err != nil {
				a.toast("导入失败: " + err.Error())
			} else {
				a.toast(fmt.Sprintf("已导入 %d 条笔记, %d 张图片", res.Notes, res.Images))
			}
		})
	}()
}

// ---------- Notion ----------

func (a *App) notionSection(c *ui.Context) {
	s := &a.sets
	if !s.notionInit {
		s.notionInit = true
		s.notionToken = a.cfg.s.Notion.IntegrationToken
		s.notionDB = a.cfg.s.Notion.DatabaseID
	}
	p := a.pal
	configured := a.engine.Config().Configured()
	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Internal Integration Token").FontSize(13).Width(200)
			ui.TextInput(c, &s.notionToken).Password().Placeholder("secret_...").Grow(1).Label("Notion Token")
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Database ID").FontSize(13).Width(200)
			ui.TextInput(c, &s.notionDB).Placeholder("数据库 id").Grow(1).Label("Notion Database ID")
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			l := ui.Text(c, "如何获取").FontSize(13).TextColor(p.primaryText).Cursor(ui.CursorPointer)
			if l.Clicked() {
				go mygo.Shell.OpenExternal("https://developers.notion.com/docs/getting-started")
			}
			ui.Spacer(c)
			if s.notionMsg != "" {
				ui.Text(c, s.notionMsg).FontSize(12).TextColor(p.ink3)
			}
			ready := configured && s.notionToken != "" && s.notionDB != "" && s.busy == ""
			b := ui.PrimaryButton(c, "写入 GitHub Action").Disabled(!ready)
			if !configured {
				b.Tooltip("请先配置同步")
			}
			if b.Clicked() {
				a.writeNotionActions()
			}
		})
	})
}

func (a *App) writeNotionActions() {
	s := &a.sets
	a.cfg.s.Notion = notionSettings{IntegrationToken: strings.TrimSpace(s.notionToken), DatabaseID: strings.TrimSpace(s.notionDB)}
	a.cfg.save()
	cfg := a.engine.Config()
	fill := func(tpl string) string {
		r := strings.NewReplacer("[GITHUB_TOKEN]", cfg.AccessToken, "[NOTION_TOKEN]", a.cfg.s.Notion.IntegrationToken,
			"[NOTION_DATABASEID]", a.cfg.s.Notion.DatabaseID)
		return r.Replace(tpl)
	}
	files := map[string]string{
		".github/workflows/syncAllNenoToNotion.yml": fill(notionSyncAll),
		".github/workflows/syncNenoSingleItem.yml":  fill(notionSyncOne),
	}
	s.busy, s.notionMsg = "正在写入...", ""
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		defer cancel()
		err := a.engine.CommitTextFiles(ctx, files, "add notion sync actions")
		a.post(func() {
			s.busy = ""
			if err != nil {
				s.notionMsg = "写入失败: " + neno.DescribeError(err)
			} else {
				s.notionMsg = "已写入, 之后新增的笔记会自动同步到 Notion。"
			}
		})
	}()
}

// ---------- 同步 ----------

type syncSetup struct {
	token       string
	showToken   bool
	checking    bool
	tokenErr    string
	account     *neno.Account
	scopeWarn   string
	repos       []neno.Repo
	createMode  bool
	newRepo     string
	selected    string
	saving      bool
	saveErr     string
	importText  string
	importErr   string
	initialized bool
}

var repoNameRE = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func (a *App) syncSection(c *ui.Context) {
	if a.engine.Config().Configured() {
		a.syncConfigured(c)
	} else {
		a.syncWizard(c)
	}
}

func (a *App) syncConfigured(c *ui.Context) {
	p := a.pal
	cfg := a.engine.Config()
	st := a.status
	ui.Column(c).Gap(12).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(10, 12).Radius(10).Background(p.surface2).Children(func() {
			ui.Icon(c, icGithub).FontSize(20)
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				l := ui.Text(c, cfg.RepoKey()).FontSize(14).Bold().Cursor(ui.CursorPointer).Tooltip("在 GitHub 上打开")
				if l.Clicked() {
					go mygo.Shell.OpenExternal(neno.RepoURL(cfg.RepoKey()))
				}
				var status string
				color := p.ink3
				switch {
				case st.AuthError:
					status, color = "Token 已失效, 同步已暂停, 本地笔记不受影响", p.danger
				case st.Total > 0 && st.Pulling:
					status = fmt.Sprintf("正在同步新内容 %d/%d", st.Done, st.Total)
				case st.Error != "":
					status, color = "同步失败 | "+st.Error, p.danger
				case !st.LastSyncAt.IsZero():
					status = "已同步 · " + relativeTime(st.LastSyncAt)
				default:
					status = "等待同步"
				}
				ui.Text(c, status).FontSize(12).TextColor(color)
			})
			sync := ui.Button(c, "").Children(func() {
				ui.Icon(c, icRefresh)
				ui.Text(c, "立即同步").SingleLine()
			})
			if sync.Clicked() {
				a.engine.SyncNow()
			}
		})
		if st.AuthError {
			ui.Text(c, "请在下方重新登录, 填写新的 Token。").FontSize(13).TextColor(p.ink2)
			a.syncWizard(c)
		}
		ui.Row(c).Gap(8).Wrap().Children(func() {
			share := ui.Button(c, "").Children(func() {
				ui.Icon(c, icQR)
				ui.Text(c, "同步到其他设备").SingleLine()
			})
			if share.Clicked() {
				a.sets.showShare = !a.sets.showShare
			}
			copyTok := ui.Button(c, "").Tooltip("neno token 可用于 utools, CLI, 浏览器插件等扩展工具").Children(func() {
				ui.Icon(c, icCopy)
				ui.Text(c, "复制 neno token").SingleLine()
			})
			if copyTok.Clicked() {
				a.svc.WriteClipboard(neno.EncodeNenoToken(cfg))
				a.toast("已复制 neno token")
			}
			ui.Spacer(c)
			out := ui.Button(c, "").Children(func() {
				ui.Icon(c, icLogout)
				ui.Text(c, "退出登录").SingleLine()
			})
			if out.Clicked() {
				a.sets.confirmOut = true
			}
		})
		if a.sets.showShare {
			a.shareSync(c, cfg)
		}
	})
	switch ui.AlertDialog(c, &a.sets.confirmOut, "退出登录?", "本地笔记会保留, 但不再与 GitHub 仓库同步。之后可以随时重新登录。", "取消", "退出登录") {
	case 1:
		a.cfg.setGithub(neno.GitHubConfig{})
		a.engine.SetConfig(neno.GitHubConfig{})
		a.setup = syncSetup{}
		a.sets.showShare = false
	}
}

func relativeTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	}
	return t.Format("2006-01-02 15:04")
}

// shareSync 显示同步链接的二维码: 在另一台设备上扫码即可导入配置。
func (a *App) shareSync(c *ui.Context, cfg neno.GitHubConfig) {
	p := a.pal
	link := neno.SyncLink(cfg)
	ui.Row(c).Gap(16).AlignItems(ui.Center).Padding(12).Radius(10).Border(1, p.line).Children(func() {
		qrCode(c, link, 148)
		ui.Column(c).Grow(1).Gap(8).Children(func() {
			ui.Text(c, "在另一台设备上扫码, 或打开同步链接, 即可自动导入配置。").FontSize(13)
			ui.Text(c, "二维码和链接中包含你的 Token, 请勿分享给他人").FontSize(12).TextColor(p.danger)
			if ui.Button(c, "复制同步链接").AlignSelf(ui.Start).Clicked() {
				a.svc.WriteClipboard(link)
				a.toast("已复制同步链接")
			}
		})
	})
}

func qrCode(c *ui.Context, text string, size float32) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return
	}
	ui.Box(c).Size(size, size).Background(ui.RGB(255, 255, 255)).Radius(6).Label("同步二维码").Draw(func(pt *ui.Painter, r ui.Rect) {
		const quiet = 2
		n := code.Size + quiet*2
		cell := r.W / float32(n)
		for y := 0; y < code.Size; y++ {
			for x := 0; x < code.Size; x++ {
				if code.Black(x, y) {
					pt.Fill(ui.Rect{X: r.X + float32(x+quiet)*cell, Y: r.Y + float32(y+quiet)*cell, W: cell + 0.3, H: cell + 0.3}, ui.RGB(0, 0, 0), 0)
				}
			}
		}
	})
}

// syncWizard 是同步设置向导: 填写 Token, 选择或新建仓库; 或者导入其他设备的配置。
func (a *App) syncWizard(c *ui.Context) {
	p := a.pal
	s := &a.setup
	if !s.initialized {
		s.initialized = true
		s.newRepo = neno.DefaultRepoName
		s.createMode = true
	}
	ui.Column(c).Gap(14).Children(func() {
		// 第一步: Token
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, "1. 生成 GitHub 访问 Token").FontSize(14).Bold()
			ui.Text(c, "已为你预先勾选所需权限(repo, workflow), 打开后滑到页面底部点击 Generate token 并复制。").FontSize(13).TextColor(p.ink2)
			ui.Row(c).Gap(8).Children(func() {
				gen := ui.Button(c, "").Children(func() {
					ui.Icon(c, icExternal)
					ui.Text(c, "前往 GitHub 生成 Token").SingleLine()
				})
				if gen.Clicked() {
					go mygo.Shell.OpenExternal(neno.TokenURL)
				}
				fg := ui.Button(c, "细粒度 Token").Tooltip("想要更安全? 使用只能访问笔记仓库的细粒度 Token: Repository access 选择笔记仓库, Permissions 中把 Contents 设为 Read and write。细粒度 Token 有有效期, 过期后在这里重新填写即可。")
				if fg.Clicked() {
					go mygo.Shell.OpenExternal(neno.FineGrainedTokenURL)
				}
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c, &s.token).Placeholder("ghp_... 或 github_pat_...").Grow(1).Label("GitHub Token")
				if !s.showToken {
					in.Password()
				}
				if in.Changed() {
					s.account, s.repos, s.tokenErr, s.scopeWarn = nil, nil, "", ""
				}
				eye := icEye
				if s.showToken {
					eye = icEyeOff
				}
				if a.iconButton(c, eye, "显示 Token").Clicked() {
					s.showToken = !s.showToken
				}
				check := ui.PrimaryButton(c, "验证").Disabled(strings.TrimSpace(s.token) == "" || s.checking)
				if check.Clicked() || in.Submitted() {
					a.verifyToken()
				}
				if s.checking {
					ui.Spinner(c)
				}
			})
			if s.tokenErr != "" {
				ui.Text(c, s.tokenErr).FontSize(12).TextColor(p.danger)
			}
			if s.account != nil {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icCheck).FontSize(14).TextColor(p.primaryText)
					ui.Text(c, "已验证: "+s.account.Name+" (@"+s.account.Login+")").FontSize(13).TextColor(p.primaryText)
				})
			}
			if s.scopeWarn != "" {
				ui.Text(c, s.scopeWarn).FontSize(12).TextColor(p.danger)
			}
		})

		// 第二步: 仓库
		if s.account != nil {
			ui.Column(c).Gap(8).Children(func() {
				ui.Text(c, "2. 笔记仓库").FontSize(14).Bold()
				mode := 1
				if s.createMode {
					mode = 0
				}
				if ui.Segmented(c, &mode, "新建一个私有仓库(推荐)", "使用已有仓库").Changed() {
					s.createMode = mode == 0
				}
				if s.createMode {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "新仓库名").FontSize(13)
						ui.TextInput(c, &s.newRepo).Width(220).Label("新仓库名")
					})
					if s.newRepo != "" && !repoNameRE.MatchString(s.newRepo) {
						ui.Text(c, "仓库名只能包含字母, 数字, '.', '-' 和 '_'").FontSize(12).TextColor(p.danger)
					}
				} else {
					if len(s.repos) == 0 {
						ui.Text(c, "(没有可写入的仓库)").FontSize(13).TextColor(p.ink3)
					} else {
						names := make([]string, len(s.repos))
						for i, r := range s.repos {
							names[i] = r.FullName
						}
						ui.Select(c, &s.selected, names).Width(320).Label("已有仓库")
						ui.Text(c, "已有的 neno 数据会自动同步到本地; 请不要选择存放其他内容的仓库").FontSize(12).TextColor(p.ink3)
					}
				}
				ready := !s.saving && ((s.createMode && repoNameRE.MatchString(s.newRepo)) || (!s.createMode && s.selected != ""))
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					label := "完成并开始同步"
					if s.saving {
						label = "正在配置..."
					}
					if ui.PrimaryButton(c, label).Disabled(!ready).Clicked() {
						a.finishSetup()
					}
					if s.saveErr != "" {
						ui.Text(c, s.saveErr).FontSize(12).TextColor(p.danger)
					}
				})
			})
		}

		ui.Divider(c)
		// 导入其他设备的配置
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, "已经在其他设备上使用 NENO?").FontSize(14).Bold()
			ui.Text(c, "在已配置的设备上打开 设置 → 同步到其他设备, 复制 neno token 或同步链接粘贴到这里。").FontSize(13).TextColor(p.ink2)
			ui.Row(c).Gap(8).Children(func() {
				in := ui.TextInput(c, &s.importText).Placeholder("neno token 或同步链接").Grow(1).Label("neno token 或同步链接")
				if ui.Button(c, "导入").Disabled(strings.TrimSpace(s.importText) == "").Clicked() || in.Submitted() {
					cfg, err := neno.DecodeNenoToken(s.importText)
					if err != nil {
						s.importErr = err.Error()
					} else {
						s.importErr = ""
						a.applyGithub(cfg)
					}
				}
			})
			if s.importErr != "" {
				ui.Text(c, s.importErr).FontSize(12).TextColor(p.danger)
			}
		})
	})
}

func (a *App) verifyToken() {
	s := &a.setup
	token := strings.TrimSpace(s.token)
	if token == "" || s.checking {
		return
	}
	s.checking, s.tokenErr, s.scopeWarn, s.account, s.repos = true, "", "", nil, nil
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		acc, err := neno.FetchAccount(ctx, token)
		var repos []neno.Repo
		if err == nil {
			repos, err = neno.ListRepos(ctx, token)
		}
		a.post(func() {
			s.checking = false
			if err != nil {
				s.tokenErr = neno.DescribeError(err)
				return
			}
			s.account, s.repos = acc, repos
			if acc.Scopes != nil && !contains(acc.Scopes, "repo") {
				s.scopeWarn = "这个 Token 没有勾选 repo 权限, 将无法读写笔记仓库"
			}
			s.createMode, s.selected = true, ""
			for _, r := range repos {
				if r.Name == neno.DefaultRepoName || r.Name == "neno" {
					s.createMode, s.selected = false, r.FullName
					break
				}
			}
			if s.selected == "" && len(repos) > 0 {
				s.selected = repos[0].FullName
			}
		})
	}()
}

func (a *App) finishSetup() {
	s := &a.setup
	token := strings.TrimSpace(s.token)
	s.saving, s.saveErr = true, ""
	create, name, selected := s.createMode, s.newRepo, s.selected
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		var cfg neno.GitHubConfig
		var err error
		if create {
			var r neno.Repo
			r, err = neno.CreateRepo(ctx, token, name)
			cfg = neno.GitHubConfig{AccessToken: token, GithubName: r.Owner, RepoName: r.Name}
		} else {
			owner, repo, _ := strings.Cut(selected, "/")
			cfg = neno.GitHubConfig{AccessToken: token, GithubName: owner, RepoName: repo}
		}
		a.post(func() {
			s.saving = false
			if err != nil {
				s.saveErr = neno.DescribeError(err)
				return
			}
			a.applyGithub(cfg)
		})
	}()
}

func (a *App) applyGithub(cfg neno.GitHubConfig) {
	a.cfg.setGithub(cfg)
	a.engine.SetConfig(cfg)
	a.setup = syncSetup{}
	a.toast("已开始同步 " + cfg.RepoKey())
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
