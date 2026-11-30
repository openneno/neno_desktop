package main

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"

	"github.com/openneno/neno_desktop/internal/neno"
)

// settings 是保存在本机的设置(config.json)。GitHub Token 保存在系统的凭据管理器中,
// 不写入这个文件; 凭据管理器不可用时才退回到文件。
type settings struct {
	ThemeMode  string `json:"themeMode"`  // light | dark | system
	ThemeColor string `json:"themeColor"` // green | teal | blue | violet | rose | orange

	GithubName string `json:"githubName"`
	RepoName   string `json:"repoName"`
	// TokenInFile: 凭据管理器不可用时 Token 保存在这里。
	TokenInFile string `json:"access_token,omitempty"`

	Notion notionSettings `json:"notion"`

	SidebarHidden bool `json:"sidebarHidden"`
	HeatmapHidden bool `json:"heatmapHidden"`

	// CloseAction: 关闭窗口时 "" 留在托盘, "quit" 退出
	CloseAction     string `json:"closeAction"`
	TrayNoticeShown bool   `json:"trayNoticeShown"`
	// 每日回顾提醒
	ReminderEnabled bool   `json:"reminderEnabled"`
	ReminderTime    string `json:"reminderTime"`
	LastReminder    string `json:"lastReminder"`
	ShareTemplate   string `json:"shareTemplate"`
	// AsrKeyInFile: 凭据管理器不可用时 DeepSeek API Key 保存在这里。
	AsrKeyInFile string `json:"asrKey,omitempty"`
}

type notionSettings struct {
	IntegrationToken string `json:"internalIntegrationToken"`
	DatabaseID       string `json:"databaseId"`
}

const (
	secretKey = "github-token"
	asrSecret = "deepseek-api-key"
)

// asrKey 返回 DeepSeek API Key, 只保存在这台设备上(不同步到仓库, 也不包含在同步链接中)。
func (c *configStore) asrKey() string {
	if c.s.AsrKeyInFile != "" {
		return c.s.AsrKeyInFile
	}
	if key, err := mygo.Secrets.Get(asrSecret); err == nil {
		return string(key)
	}
	return ""
}

func (c *configStore) setAsrKey(key string) {
	c.s.AsrKeyInFile = ""
	if key == "" {
		mygo.Secrets.Delete(asrSecret)
	} else if err := mygo.Secrets.Set(asrSecret, []byte(key)); err != nil {
		c.s.AsrKeyInFile = key
	}
	c.save()
}

type configStore struct {
	path string
	s    settings
}

func loadConfig(dir string) *configStore {
	c := &configStore{path: filepath.Join(dir, "config.json"), s: settings{ThemeMode: "system", ThemeColor: "green"}}
	if data, err := os.ReadFile(c.path); err == nil {
		if err := json.Unmarshal(data, &c.s); err != nil {
			log.Printf("读取设置失败: %v", err)
		}
	}
	if c.s.ThemeMode == "" {
		c.s.ThemeMode = "system"
	}
	if c.s.ThemeColor == "" {
		c.s.ThemeColor = "green"
	}
	return c
}

func (c *configStore) save() {
	data, _ := json.MarshalIndent(c.s, "", "  ")
	if err := os.WriteFile(c.path, data, 0o600); err != nil {
		log.Printf("保存设置失败: %v", err)
	}
}

// github 返回同步配置, Token 从凭据管理器读取。
func (c *configStore) github() neno.GitHubConfig {
	cfg := neno.GitHubConfig{GithubName: c.s.GithubName, RepoName: c.s.RepoName, AccessToken: c.s.TokenInFile}
	if cfg.AccessToken == "" && cfg.GithubName != "" {
		if token, err := mygo.Secrets.Get(secretKey); err == nil {
			cfg.AccessToken = string(token)
		} else if !errors.Is(err, mygo.ErrSecretNotFound) {
			log.Printf("读取 Token 失败: %v", err)
		}
	}
	return cfg
}

// setGithub 保存同步配置; 空配置表示断开。
func (c *configStore) setGithub(cfg neno.GitHubConfig) {
	c.s.GithubName, c.s.RepoName, c.s.TokenInFile = cfg.GithubName, cfg.RepoName, ""
	if cfg.AccessToken == "" {
		mygo.Secrets.Delete(secretKey)
	} else if err := mygo.Secrets.Set(secretKey, []byte(cfg.AccessToken)); err != nil {
		log.Printf("凭据管理器不可用, Token 保存在设置文件中: %v", err)
		c.s.TokenInFile = cfg.AccessToken
	}
	c.save()
}
