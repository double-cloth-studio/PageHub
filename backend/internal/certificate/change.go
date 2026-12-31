package certificate

import (
	"context"
	"crypto/sha256"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

// 浏览器只回传操作、策略名称与本次摘要，无法指定域名、签发机构、材料版本或文件路径。
type Option struct {
	Method        string `json:"method"`
	Action        string `json:"action"`
	Fingerprint   string `json:"fingerprint,omitempty"`
	Reason        string `json:"reason,omitempty"`
	NeedsMaterial bool   `json:"needs_material,omitempty"`
	target        Policy
}

func (s Service) options(st Status, mode string, current Policy) []Option {
	if st.Method == "http" {
		return nil
	}
	var options []Option
	for _, method := range []string{"auto", "cloudflare", "alidns", "tencentcloud", "import"} {
		p := Policy{Method: method}
		if method != "auto" {
			staged, err := s.staged(method)
			if err == nil {
				p = staged
			} else if current.Method == method && os.IsNotExist(err) {
				p = current
			}
			p.LocalTLS = mode == "local" || p.Method == current.Method && current.LocalTLS
		}
		a, err := s.site(p, mode)
		if err != nil {
			continue
		}
		option := Option{Method: a.Method, Action: "cert-switch", target: p}
		if a.automatic() && st.NotBefore == nil {
			option.Action = "cert-issue"
		} else if st.Method == a.Method && (current == p || !a.localTLS()) {
			continue
		}
		switch {
		case !p.valid() || s.checkMaterials(p) != nil:
			option.NeedsMaterial = true
			option.Reason = "请先在部署主机准备证书材料"
		case option.Action == "cert-issue" && st.rateLimited():
			option.Reason = "近期签发受到 CA 限流，请稍后再试"
		default:
			data := fmt.Sprintf("%s/%s/%v/%x/%s/%v", s.Origin, mode, current, st.leafHash, option.Action, p)
			option.Fingerprint = fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
		}
		options = append(options, option)
	}
	return options
}

func (st Status) rateLimited() bool {
	for _, event := range st.Events {
		if strings.Contains(event.Message, "限流") && time.Since(event.At) < time.Hour {
			return true
		}
	}
	return false
}

func (s Service) Change(ctx context.Context, action, method, expected string) error {
	unlock, err := registry.Lock(s.Store.Path("state", "platform.lock"))
	if err != nil {
		return errors.New("平台正忙")
	}
	defer unlock()
	mode, err := s.mode()
	if err != nil {
		return err
	}
	current, err := s.policy()
	if err != nil {
		return errPolicy
	}
	st, err := s.probe(ctx, current, mode)
	if err != nil {
		return err
	}
	var next Policy
	for _, option := range s.options(st, mode, current) {
		if expected != "" && option.Method == method && option.Action == action && option.Fingerprint == expected {
			next = option.target
			break
		}
	}
	if !next.valid() {
		return errors.New("证书、入口或备用材料已变化，请重新检查")
	}
	if err := s.checkTransition(ctx, mode, current); err != nil {
		return err
	}
	var imported [32]byte
	if next.Method == "import" {
		dir := filepath.Join(s.secretDir(), next.Revision)
		chain, e1 := readPEM(filepath.Join(dir, "fullchain.pem"))
		key, e2 := readPEM(filepath.Join(dir, "private.key"))
		if e1 != nil || e2 != nil || checkPair(chain, key, st.Host, nil) != nil {
			return errors.New("导入证书校验失败，请在部署主机重新准备材料")
		}
		block, _ := pem.Decode(chain)
		imported = sha256.Sum256(block.Bytes)
	}
	verify := func() error {
		return s.waitForTLS(ctx, mode, next, imported)
	}
	if next == current {
		// 未取得叶证书才允许重新触发原生自动 HTTPS。相同配置的普通 /load 会被 Caddy 忽略。
		if _, err := os.Stat(s.Store.Path("state", "https", "pagehub.sock")); os.IsNotExist(err) {
			if s.recoverEntry(ctx) != nil {
				return errors.New("HTTPS 入口启动失败，请检查服务和端口")
			}
		} else if len(st.Events) == 0 || st.Events[0].Message != "开始申请证书" || time.Since(st.Events[0].At) > 6*time.Minute {
			// 已开始的挑战留给当前实例完成，避免热加载中断 DNS 传播。
			config, err := s.config(next, st.site)
			if err != nil {
				return errPolicy
			}
			reload, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			if _, err := s.adminRequest(reload, "POST", "/load", config, true); err != nil {
				return err
			}
		}
		return verify()
	}
	// 切出由主机录入的策略时保留一个可切回的版本，不覆盖管理员已准备的新材料。
	if current.Revision != "" && current.Method != next.Method {
		if _, err := s.staged(current.Method); os.IsNotExist(err) {
			saved := Policy{Method: current.Method, Revision: current.Revision}
			if registry.WriteJSON(s.stagedPath(current.Method), saved, 0600) != nil {
				return errors.New("无法保留原证书材料")
			}
		}
	}
	return s.apply(ctx, mode, current, next, verify)
}

func (s Service) waitForTLS(ctx context.Context, mode string, p Policy, imported [32]byte) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	for {
		st, err := s.probe(ctx, p, mode)
		if err != nil {
			return err
		}
		if st.Verified && (p.Method != "import" || st.leafHash == imported) {
			return nil
		}
		if !st.Automatic || st.rateLimited() || ctx.Err() != nil {
			return errors.New("未确认新证书生效，请检查入口和证书事件")
		}
		select {
		case <-ctx.Done():
			return errors.New("等待证书签发超时，请检查入口和证书事件")
		case <-time.After(2 * time.Second):
		}
	}
}
