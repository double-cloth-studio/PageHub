package certificate

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type Status struct {
	site
	history
	Options     []Option `json:"options,omitempty"`
	leafHash    [32]byte
	Issuer      string     `json:"issuer,omitempty"`
	NotBefore   *time.Time `json:"not_before,omitempty"`
	NotAfter    *time.Time `json:"not_after,omitempty"`
	Days        *int       `json:"days,omitempty"`
	Verified    bool       `json:"verified"`
	Automatic   bool       `json:"automatic"`
	CanRenew    bool       `json:"can_renew"`
	Warning     string     `json:"warning,omitempty"`
	Fingerprint string     `json:"fingerprint,omitempty"`
}

func (s Service) Inspect(ctx context.Context) (Status, error) {
	p, err := s.policy()
	if err != nil {
		return Status{}, err
	}
	mode, err := s.mode()
	if err != nil {
		return Status{}, err
	}
	st, err := s.probe(ctx, p, mode)
	if err == nil {
		st.Options = s.options(st, mode, p)
	}
	return st, err
}

func (s Service) probe(ctx context.Context, p Policy, mode string) (Status, error) {
	a, err := s.site(p, mode)
	if err != nil {
		return Status{}, err
	}
	st := Status{site: a, Automatic: a.automatic()}
	if a.Method == "http" {
		return st, nil
	}
	if a.localTLS() {
		st.history = s.history()
	}
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	host := a.Host
	if a.localTLS() {
		host = "127.0.0.1"
	}
	// 仅握手读取证书，不发送业务数据。随后独立验证完整信任链、域名和时间，便于展示过期证书。
	d := tls.Dialer{Config: &tls.Config{ServerName: a.Host, InsecureSkipVerify: true}}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(a.Port)))
	if err != nil {
		st.Warning = "TLS 握手失败，请检查入口、端口及签发状态"
		return st, nil
	}
	defer conn.Close()
	chain := conn.(*tls.Conn).ConnectionState().PeerCertificates
	if len(chain) == 0 {
		st.Warning = "入口没有返回证书"
		return st, nil
	}
	leaf := chain[0]
	st.leafHash = sha256.Sum256(leaf.Raw)
	st.Verified = trusted(chain, a.Host, nil)
	st.Issuer = leaf.Issuer.CommonName
	if st.Issuer == "" {
		st.Issuer = leaf.Issuer.String()
	}
	st.NotBefore, st.NotAfter = &leaf.NotBefore, &leaf.NotAfter
	days := int(math.Floor(time.Until(leaf.NotAfter).Hours() / 24))
	st.Days = &days
	switch {
	case time.Now().Before(leaf.NotBefore):
		st.Warning = "证书尚未生效，请检查系统时钟"
	case time.Now().After(leaf.NotAfter):
		st.Warning = "证书已过期"
	case !st.Verified:
		st.Warning = "域名或信任链校验失败，请检查自签证书及中间证书"
	case time.Until(leaf.NotAfter) < min(7*24*time.Hour, leaf.NotAfter.Sub(leaf.NotBefore)/6):
		st.Warning = "证书即将到期，请确认续期状态"
	}
	if st.Automatic {
		st.Fingerprint = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%s/%s/%x", s.Origin, mode, p.Method, p.Revision, st.leafHash))))
		code, err := s.admin(ctx, "GET", "/pagehub/renew", nil)
		st.CanRenew = err == nil && code == 200
		if e := st.LastRenewal; e != nil && strings.Contains(e.Message, "限流") && time.Since(e.At) < time.Hour {
			st.CanRenew = false
		}
		if err != nil && st.Warning == "" {
			st.Warning = "无法查询续期窗口，旧版入口请在维护窗口重启 pagehub-server"
		}
		if event := st.LastRenewal; event != nil && strings.Contains(event.Message, "失败") && event.At.After(leaf.NotBefore) && st.Warning == "" {
			st.Warning = event.Message
		}
	}
	return st, nil
}

func (s Service) Renew(ctx context.Context, expected string) error {
	unlock, err := registry.Lock(s.Store.Path("state", "platform.lock"))
	if err != nil {
		return errors.New("平台正忙")
	}
	defer unlock()
	before, err := s.Inspect(ctx)
	if err != nil {
		return err
	}
	if !before.CanRenew || before.Fingerprint == "" {
		return errors.New("尚未进入 Caddy 续期窗口或当前入口不支持手动续期")
	}
	if expected != "" && before.Fingerprint != expected {
		return errors.New("证书或配置已变化，请重新检查")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	code, err := s.admin(ctx, "POST", "/pagehub/renew", nil)
	if err != nil {
		return err
	}
	if code != 200 {
		return errors.New("续期条件已变化，请重新检查")
	}
	after, err := s.Inspect(ctx)
	if err != nil || !after.Verified || after.Fingerprint == before.Fingerprint || after.Fingerprint == "" {
		return errors.New("尚未确认新证书生效，请检查入口及证书事件")
	}
	return nil
}

func scanEvents(in io.Reader, save func(string, bool) error) error {
	r := bufio.NewReaderSize(in, 64<<10)
	for {
		line, prefix, err := r.ReadLine()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if prefix {
			for prefix && err == nil {
				_, prefix, err = r.ReadLine()
			}
			continue
		}
		var item struct{ Logger, Msg, Level string }
		if json.Unmarshal(line, &item) != nil || !strings.HasPrefix(item.Logger, "tls.") {
			continue
		}
		renew := strings.Contains(item.Logger, "renew")
		var message string
		switch item.Msg {
		case "obtaining certificate":
			message = "开始申请证书"
		case "certificate obtained successfully":
			message = "证书签发成功"
		case "renewing certificate":
			message = "开始续期"
		case "certificate renewed successfully":
			message = "证书续期成功"
		case "could not get certificate from issuer", "will retry", "renewing certificate failed":
			message = "签发失败，Caddy 将按策略重试"
			if renew {
				message = "续期失败，保留现有证书"
			}
			switch {
			case bytes.Contains(line, []byte("rateLimited")) || bytes.Contains(line, []byte("429")):
				message += "（CA 限流）"
			case bytes.Contains(line, []byte("propagation")):
				message += "（DNS 传播超时）"
			case bytes.Contains(line, []byte("timeout")):
				message += "（网络超时）"
			}
		default:
			if strings.Contains(item.Msg, "cleaning up") && item.Level != "info" {
				message = "验证记录清理异常，请核对 TXT"
			} else {
				continue
			}
		}
		if err = save(message, renew && message != "开始续期"); err != nil {
			fmt.Fprintln(os.Stderr, "证书事件保存失败")
		}
	}
}
