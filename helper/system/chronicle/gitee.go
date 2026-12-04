package chronicle

// 文件职责：通过 Gitee Open API v5 拉取指定仓库主分支的提交历史与版本标签。
// 使用：SyncSnapshot 在线同步时优先调用 FetchFromGitee。
// 边界：直接访问 gitee.com，不经过私有应用服务器客户端；遵守分页上限避免无限请求。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	systemAPI "DysonSphereBox/apiDefinition/system"
	"DysonSphereBox/core"
	"DysonSphereBox/utils"
)

const (
	giteeRequestTimeout = 12 * time.Second
	giteePerPage        = 100
	giteeMaxCommitPages = 5
)

// FetchFromGitee 从 Gitee Open API v5 获取主分支提交与标签并规范化为 Snapshot。
// 职责：分页拉取主分支提交记录，补充仓库标签列表，并统一按提交时间由旧到新排序。
// 使用：运行期在线同步流程调用；可选读取环境变量 GITEE_TOKEN 提升匿名配额上限。
// 边界：HTTP 403 限流、网络超时或非 2xx 均返回明确错误，由上层决定回退缓存或开发期 git。
func FetchFromGitee(ctx context.Context) (*Snapshot, error) {
	client := core.NewHTTPStandardClient(giteeRequestTimeout)
	token := strings.TrimSpace(os.Getenv("GITEE_TOKEN"))
	pathParams := systemAPI.GiteeRepoPathParams{
		Owner: systemAPI.ChronicleDefaultOwner,
		Repo:  systemAPI.ChronicleDefaultRepo,
	}

	commitsPath, err := utils.ResolveAPIPath(systemAPI.GiteeRepoCommitsPath, pathParams)
	if err != nil {
		return nil, fmt.Errorf("resolve gitee commits path: %w", err)
	}
	tagsPath, err := utils.ResolveAPIPath(systemAPI.GiteeRepoTagsPath, pathParams)
	if err != nil {
		return nil, fmt.Errorf("resolve gitee tags path: %w", err)
	}

	rawCommits := make([]systemAPI.GiteeCommitResponse, 0, giteePerPage*2)
	for page := 1; page <= giteeMaxCommitPages; page++ {
		query := url.Values{}
		query.Set("sha", systemAPI.ChronicleDefaultBranch)
		query.Set("per_page", strconv.Itoa(giteePerPage))
		query.Set("page", strconv.Itoa(page))
		if token != "" {
			query.Set("access_token", token)
		}

		endpoint := systemAPI.GiteeAPIBaseURL + commitsPath + "?" + query.Encode()
		var batch []systemAPI.GiteeCommitResponse
		if err := fetchGiteeJSON(ctx, client, endpoint, &batch); err != nil {
			if page == 1 {
				return nil, err
			}
			break
		}
		if len(batch) == 0 {
			break
		}
		rawCommits = append(rawCommits, batch...)
		if len(batch) < giteePerPage {
			break
		}
	}

	if len(rawCommits) == 0 {
		return nil, fmt.Errorf("gitee master commits returned empty list")
	}

	// 标签列表请求失败时降级为空标签，不丢弃已成功拉取的提交历史。
	tagQuery := url.Values{}
	tagQuery.Set("per_page", strconv.Itoa(giteePerPage))
	if token != "" {
		tagQuery.Set("access_token", token)
	}
	tagsEndpoint := systemAPI.GiteeAPIBaseURL + tagsPath + "?" + tagQuery.Encode()
	var rawTags []systemAPI.GiteeTagResponse
	_ = fetchGiteeJSON(ctx, client, tagsEndpoint, &rawTags)

	snapshot := buildGiteeSnapshot(rawCommits, rawTags, LoadPersistedContributors())
	EnrichContributorsFromGitee(ctx, client, token, snapshot.Contributors)
	return snapshot, nil
}

func fetchGiteeJSON(ctx context.Context, client *http.Client, endpoint string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("create gitee request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "DysonSphereBox-Chronicle")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request gitee api: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("gitee api %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode gitee api response: %w", err)
	}
	return nil
}

func buildGiteeSnapshot(
	rawCommits []systemAPI.GiteeCommitResponse,
	rawTags []systemAPI.GiteeTagResponse,
	existingContributors []ContributorRecord,
) *Snapshot {
	commits := make([]CommitRecord, 0, len(rawCommits))
	commitDateBySHA := make(map[string]string, len(rawCommits))
	seen := make(map[string]struct{}, len(rawCommits))

	for _, item := range rawCommits {
		sha := strings.TrimSpace(item.SHA)
		if sha == "" {
			continue
		}
		if _, dup := seen[sha]; dup {
			continue
		}
		seen[sha] = struct{}{}

		ts := strings.TrimSpace(item.Commit.Author.Date)
		if ts == "" {
			ts = strings.TrimSpace(item.Commit.Committer.Date)
		}
		dateOnly := extractDateOnly(ts)
		commitDateBySHA[sha] = dateOnly

		subject, body := splitCommitMessage(item.Commit.Message)
		record := CommitRecord{
			SHA:         sha,
			Date:        dateOnly,
			Timestamp:   ts,
			AuthorName:  strings.TrimSpace(item.Commit.Author.Name),
			AuthorEmail: strings.TrimSpace(item.Commit.Author.Email),
			Subject:     subject,
			Body:        body,
			ParentCount: len(item.Parents),
		}
		if item.Author != nil {
			record.AuthorLogin = strings.TrimSpace(item.Author.Login)
			if record.AuthorName == "" {
				record.AuthorName = strings.TrimSpace(item.Author.Name)
			}
			record.AuthorAvatar = strings.TrimSpace(item.Author.AvatarURL)
			record.AuthorURL = strings.TrimSpace(item.Author.HTMLURL)
		}
		commits = append(commits, record)
	}

	// Gitee commits 默认按最新在前返回，这里转为从立项到最新（旧 -> 新）顺序。
	sort.SliceStable(commits, func(i, j int) bool {
		if commits[i].Timestamp != commits[j].Timestamp {
			return commits[i].Timestamp < commits[j].Timestamp
		}
		return commits[i].SHA < commits[j].SHA
	})

	tags := make([]TagRecord, 0, len(rawTags))
	for _, item := range rawTags {
		name := strings.TrimSpace(item.Name)
		sha := strings.TrimSpace(item.Commit.SHA)
		if name == "" || sha == "" {
			continue
		}
		// 仅保留落在主分支提交集里的标签，避免混入未合入的实验标签。
		dateOnly, inBranch := commitDateBySHA[sha]
		if !inBranch {
			continue
		}
		if !item.Commit.Date.IsZero() && dateOnly == "" {
			dateOnly = item.Commit.Date.Format("2006-01-02")
		}
		tags = append(tags, TagRecord{
			Name: name,
			SHA:  sha,
			Date: dateOnly,
		})
	}

	sort.SliceStable(tags, func(i, j int) bool {
		if tags[i].Date != tags[j].Date {
			return tags[i].Date < tags[j].Date
		}
		return tags[i].Name < tags[j].Name
	})

	latestSHA := ""
	if len(commits) > 0 {
		latestSHA = commits[len(commits)-1].SHA
	}

	return &Snapshot{
		Owner:        systemAPI.ChronicleDefaultOwner,
		Repo:         systemAPI.ChronicleDefaultRepo,
		Branch:       systemAPI.ChronicleDefaultBranch,
		Source:       SourceGiteeAPI,
		GeneratedAt:  time.Now().UTC().Format(time.RFC3339),
		LatestSHA:    latestSHA,
		TotalCommits: len(commits),
		Commits:      commits,
		Tags:         tags,
		Contributors: BuildContributors(commits, existingContributors),
	}
}

func extractDateOnly(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 10 {
		if parsed, err := time.Parse(time.RFC3339, trimmed); err == nil {
			return parsed.Format("2006-01-02")
		}
		return trimmed[:10]
	}
	return trimmed
}

func splitCommitMessage(message string) (string, string) {
	normalized := strings.ReplaceAll(strings.TrimSpace(message), "\r\n", "\n")
	if normalized == "" {
		return "", ""
	}
	parts := strings.SplitN(normalized, "\n", 2)
	subject := strings.TrimSpace(parts[0])
	body := ""
	if len(parts) > 1 {
		body = strings.TrimSpace(parts[1])
	}
	return subject, body
}
