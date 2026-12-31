package managed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

var commitPattern = regexp.MustCompile(`^[a-f0-9]{40}$`)

func gitCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// 禁止继承 Git 配置注入、凭据助手、代理命令和交互凭据提示。
	for _, key := range []string{"PATH", "SYSTEMROOT", "TMPDIR", "TEMP"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.followRedirects", "GIT_CONFIG_VALUE_0=false")
	return cmd
}

func git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	out, err := gitCommand(ctx, dir, args...).Output()
	if err != nil {
		return nil, errors.New("Git 操作失败，请检查审核仓库、分支和网络")
	}
	return out, nil
}

func remoteCommit(ctx context.Context, repository, branch string) (string, error) {
	out, err := git(ctx, "", "ls-remote", "--exit-code", repository, "refs/heads/"+branch)
	if err != nil {
		return "", err
	}
	parts := strings.Fields(string(out))
	if len(parts) != 2 || !commitPattern.MatchString(parts[0]) || parts[1] != "refs/heads/"+branch {
		return "", errors.New("远程分支未返回唯一 commit")
	}
	return parts[0], nil
}

func checkout(ctx context.Context, cache, repository, branch, commit, destination string, sparse []string) error {
	if !commitPattern.MatchString(commit) {
		return errors.New("必须冻结完整 commit SHA")
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0700); err != nil {
		return err
	}
	if _, err := os.Stat(cache); errors.Is(err, os.ErrNotExist) {
		if _, err = git(ctx, "", "init", "--bare", cache); err != nil {
			return err
		}
	}
	// 直接使用审核过的 URL，忽略缓存中的 remote 设置。
	if _, err := git(ctx, cache, "fetch", "--no-tags", "--depth=1", repository, "refs/heads/"+branch); err != nil {
		return err
	}
	if _, err := git(ctx, cache, "cat-file", "-e", commit+"^{commit}"); err != nil {
		return errors.New("冻结 commit 已不可获取，请重新生成计划")
	}
	if err := os.MkdirAll(destination, 0750); err != nil {
		return err
	}
	archive := filepath.Join(filepath.Dir(destination), fmt.Sprintf("source-%s.zip", commit))
	defer os.Remove(archive)
	args := []string{"archive", "--format=zip", "--output=" + archive, commit}
	if len(sparse) > 0 {
		args = append(args, "--")
		args = append(args, sparse...)
	}
	if _, err := git(ctx, cache, args...); err != nil {
		return err
	}
	_, err := importer.ExtractSource(ctx, archive, destination)
	return err
}

// 使用一次性裸仓库，禁止凭据、跳转、子模块和工作树钩子。只输出本次克隆的提交内容。
func CloneGitHub(ctx context.Context, source registry.GitHub, kind, dir string, output io.Writer) (string, error) {
	if source.Kind != "git" || !source.ValidSource(kind) {
		return "", errors.New("GitHub 仓库或分支无效")
	}
	session, cancel := context.WithCancel(ctx)
	defer cancel()
	repo := filepath.Join(dir, "repository.git")
	args := []string{"-c", "http.followRedirects=false", "-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "clone", "--bare", "--depth=1", "--single-branch", "--no-tags", "--no-local"}
	if source.Ref != "" {
		args = append(args, "--branch", source.Ref)
	}
	args = append(args, "--", "https://github.com/"+source.Repository+".git", repo)
	// 浅克隆的临时对象也限制磁盘用量。最终归档还会按导入器的大小、文件数量和路径规则检查。
	done := make(chan error, 1)
	go func() { _, err := git(session, dir, args...); done <- err }()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
fetching:
	for {
		select {
		case err := <-done:
			if err != nil {
				return "", err
			}
			break fetching
		case <-ticker.C:
			var size int64
			entries, _ := os.ReadDir(filepath.Join(repo, "objects", "pack"))
			for _, entry := range entries {
				if info, err := entry.Info(); err == nil {
					size += info.Size()
				}
			}
			if size > importer.MaxExpanded {
				cancel()
				<-done
				return "", errors.New("Git 仓库过大，请改用 Release 构建产物")
			}
		}
	}
	head, err := git(ctx, repo, "rev-parse", "--verify", "HEAD")
	revision := strings.TrimSpace(string(head))
	if err != nil || !commitPattern.MatchString(revision) {
		return "", errors.New("无法确定 Git 提交")
	}
	args = []string{"archive", "--format=zip", "-0", revision}
	if source.Directory != "" {
		args = append(args, "--", source.Directory)
	}
	cmd := gitCommand(session, repo, args...)
	cmd.Stdout = output
	if cmd.Run() != nil {
		return "", errors.New("源码归档失败，请核对目录并确保归档不超过 64 MiB")
	}
	return revision, nil
}
