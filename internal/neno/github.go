package neno

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GitHubAPI 是 GitHub REST / GraphQL 的地址。
const GitHubAPI = "https://api.github.com"

// apiBase 是请求的地址, 测试时指向模拟的 GitHub。
var apiBase = GitHubAPI

// GitHubError 是 GitHub 接口返回的错误, Status 为 0 表示网络错误。
type GitHubError struct {
	Message string
	Status  int
	Type    string
}

func (e *GitHubError) Error() string { return e.Message }

// StatusOf 返回错误的 HTTP 状态码, 不是 GitHub 错误时返回 -1。
func StatusOf(err error) int {
	var ge *GitHubError
	if errors.As(err, &ge) {
		return ge.Status
	}
	return -1
}

var httpClient = &http.Client{Timeout: 60 * time.Second}

type restResult struct {
	data        json.RawMessage
	header      http.Header
	etag        string
	notModified bool
}

func githubHeaders(req *http.Request, token string) {
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "token "+strings.TrimSpace(token))
	req.Header.Set("User-Agent", "neno-desktop")
	req.Header.Set("Cache-Control", "no-store")
}

func readGitHubError(resp *http.Response) error {
	msg := resp.Status
	var body struct {
		Message string `json:"message"`
	}
	if data, err := io.ReadAll(resp.Body); err == nil && json.Unmarshal(data, &body) == nil && body.Message != "" {
		msg = body.Message
	}
	return &GitHubError{Message: msg, Status: resp.StatusCode}
}

// rest 发送 REST 请求。传入 etag 时发送条件请求: 内容没有变化时返回 notModified,
// GitHub 不计入请求配额。
func rest(ctx context.Context, token, method, path string, query url.Values, body any, etag string) (*restResult, error) {
	u := apiBase + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return nil, err
	}
	githubHeaders(req, token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &GitHubError{Message: "网络连接失败", Status: 0}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return &restResult{header: resp.Header, etag: etag, notModified: true}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, readGitHubError(resp)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &GitHubError{Message: "网络连接失败", Status: 0}
	}
	return &restResult{data: data, header: resp.Header, etag: resp.Header.Get("ETag")}, nil
}

func graphql(ctx context.Context, token, query string, variables any, out any) error {
	data, _ := json.Marshal(map[string]any{"query": query, "variables": variables})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+"/graphql", bytes.NewReader(data))
	if err != nil {
		return err
	}
	githubHeaders(req, token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &GitHubError{Message: "网络连接失败", Status: 0}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return readGitHubError(resp)
	}
	var result struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return &GitHubError{Message: "网络连接失败", Status: 0}
	}
	if len(result.Errors) > 0 {
		return &GitHubError{Message: result.Errors[0].Message, Status: 200, Type: result.Errors[0].Type}
	}
	if out != nil {
		return json.Unmarshal(result.Data, out)
	}
	return nil
}

// ---------- 账号与仓库(同步设置使用) ----------

const (
	// TokenURL 生成经典 Token, 预先勾选权限: repo 读写仓库, workflow 用于同步到 notion 的 action。
	TokenURL = "https://github.com/settings/tokens/new?scopes=repo,workflow&description=NENO"
	// FineGrainedTokenURL 生成只能访问笔记仓库的细粒度 Token。
	FineGrainedTokenURL = "https://github.com/settings/personal-access-tokens/new"
	// DefaultRepoName 是新建仓库的默认名字。
	DefaultRepoName = "neno-data"
	// WebAppURL 是网页版的地址, 同步链接指向它。
	WebAppURL = "https://neno.pages.dev/"
)

// RepoURL 返回仓库的网页地址。
func RepoURL(fullName string) string { return "https://github.com/" + fullName }

// DescribeError 把接口错误转换成用户能看懂的提示。
func DescribeError(err error) string {
	switch status := StatusOf(err); {
	case status == 401:
		return "Token 无效或已过期, 请重新生成"
	case status == 403:
		return "Token 权限不足, 请确认已勾选仓库读写权限"
	case status == 404:
		return "找不到对应的资源, 请检查 Token 的仓库访问范围"
	case status == 422:
		return "仓库名已存在或不合法, 请换一个名字"
	case status == 0 || status >= 500:
		return "网络连接失败, 请检查网络后重试"
	case err != nil:
		return err.Error()
	}
	return "未知错误"
}

// Account 是 Token 对应的 GitHub 用户。
type Account struct {
	Login string
	Name  string
	// Scopes 是经典 Token 的授权范围, 细粒度 Token 没有(nil)。
	Scopes []string
}

// FetchAccount 校验 Token 并返回用户信息。
func FetchAccount(ctx context.Context, token string) (*Account, error) {
	re, err := rest(ctx, token, "GET", "/user", nil, nil, "")
	if err != nil {
		return nil, err
	}
	var u struct {
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	if err := json.Unmarshal(re.data, &u); err != nil {
		return nil, err
	}
	a := &Account{Login: u.Login, Name: u.Name}
	if a.Name == "" {
		a.Name = a.Login
	}
	if v, ok := re.header["X-Oauth-Scopes"]; ok {
		a.Scopes = []string{}
		for _, s := range strings.Split(strings.Join(v, ","), ",") {
			if s = strings.TrimSpace(s); s != "" {
				a.Scopes = append(a.Scopes, s)
			}
		}
	}
	return a, nil
}

// Repo 是一个仓库。
type Repo struct {
	Owner, Name, FullName string
	Private               bool
}

type rawRepo struct {
	FullName    string `json:"full_name"`
	Private     bool   `json:"private"`
	Permissions *struct {
		Push  bool `json:"push"`
		Admin bool `json:"admin"`
	} `json:"permissions"`
}

func (r rawRepo) repo() Repo {
	owner, name, _ := strings.Cut(r.FullName, "/")
	return Repo{Owner: owner, Name: name, FullName: r.FullName, Private: r.Private}
}

// ListRepos 列出 Token 可以写入的仓库, 按更新时间倒序。
func ListRepos(ctx context.Context, token string) ([]Repo, error) {
	re, err := rest(ctx, token, "GET", "/user/repos", url.Values{"sort": {"updated"}, "per_page": {"100"}}, nil, "")
	if err != nil {
		return nil, err
	}
	var raws []rawRepo
	if err := json.Unmarshal(re.data, &raws); err != nil {
		return nil, err
	}
	var repos []Repo
	for _, r := range raws {
		if r.Permissions == nil || r.Permissions.Push || r.Permissions.Admin {
			repos = append(repos, r.repo())
		}
	}
	return repos, nil
}

// CreateRepo 新建一个私有仓库, auto_init 保证仓库有默认分支和第一次提交。
func CreateRepo(ctx context.Context, token, name string) (Repo, error) {
	re, err := rest(ctx, token, "POST", "/user/repos", nil, map[string]any{
		"name": name, "private": true, "auto_init": true, "description": "NENO 笔记数据",
	}, "")
	if err != nil {
		return Repo{}, err
	}
	var r rawRepo
	if err := json.Unmarshal(re.data, &r); err != nil {
		return Repo{}, err
	}
	return r.repo(), nil
}

// ---------- neno token ----------

// GitHubConfig 是同步配置。
type GitHubConfig struct {
	AccessToken string `json:"access_token"`
	RepoName    string `json:"repoName"`
	GithubName  string `json:"githubName"`
}

// Configured 返回是否已配置同步。
func (c GitHubConfig) Configured() bool {
	return c.AccessToken != "" && c.GithubName != "" && c.RepoName != ""
}

// RepoKey 返回 owner/repo。
func (c GitHubConfig) RepoKey() string { return c.GithubName + "/" + c.RepoName }

// EncodeNenoToken 返回其他设备/插件(utools, cli, 浏览器插件)使用的 neno token:
// 配置的 base64 编码, 与网页版格式相同。
func EncodeNenoToken(c GitHubConfig) string {
	data, _ := json.Marshal(map[string]string{
		"access_token": c.AccessToken,
		"repoName":     c.RepoName,
		"githubName":   c.GithubName,
		"gitUrl":       GitHubAPI,
	})
	return base64.StdEncoding.EncodeToString(data)
}

// SyncLink 返回网页版的同步链接, 配置放在 # 之后, 不会随请求发送到服务器。
func SyncLink(c GitHubConfig) string {
	return WebAppURL + "#neno-config=" + url.QueryEscape(EncodeNenoToken(c))
}

// DecodeNenoToken 读取 neno token 或同步链接。
func DecodeNenoToken(text string) (GitHubConfig, error) {
	value := strings.TrimSpace(text)
	if i := strings.Index(value, "#neno-config="); i >= 0 {
		v, err := url.QueryUnescape(value[i+len("#neno-config="):])
		if err != nil {
			return GitHubConfig{}, errors.New("无法识别, 请粘贴完整的 neno token 或同步链接")
		}
		value = v
	}
	data, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(value, "="))
	}
	if err != nil {
		return GitHubConfig{}, errors.New("无法识别, 请粘贴完整的 neno token 或同步链接")
	}
	var raw struct {
		AccessToken string `json:"access_token"`
		RepoName    string `json:"repoName"`
		GithubName  string `json:"githubName"`
		GitURL      string `json:"gitUrl"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return GitHubConfig{}, errors.New("无法识别, 请粘贴完整的 neno token 或同步链接")
	}
	if raw.GitURL != "" && raw.GitURL != GitHubAPI {
		return GitHubConfig{}, errors.New("NENO 已不再支持 Gitee, 请改用 GitHub")
	}
	if raw.AccessToken == "" || raw.RepoName == "" || raw.GithubName == "" {
		return GitHubConfig{}, errors.New("配置不完整")
	}
	return GitHubConfig{AccessToken: raw.AccessToken, RepoName: raw.RepoName, GithubName: raw.GithubName}, nil
}

func repoPath(c GitHubConfig, suffix string) string {
	return fmt.Sprintf("/repos/%s/%s%s", url.PathEscape(c.GithubName), url.PathEscape(c.RepoName), suffix)
}
