package certificate

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func (s Service) configure(ctx context.Context, args []string, in io.Reader) error {
	unlock, err := registry.Lock(s.Store.Path("state", "platform.lock"))
	if err != nil {
		return errors.New("平台正忙")
	}
	defer unlock()
	mode, err := s.mode()
	if err != nil {
		return err
	}
	previous, err := s.policy()
	if err != nil && mode != "local" {
		return errors.New("证书策略损坏，请先切换到 local，再重新配置")
	}
	if err := s.checkTransition(ctx, mode, previous); err != nil {
		return err
	}
	p, err := s.prepare(args, in)
	if err != nil {
		return err
	}
	p.LocalTLS = mode == "local" && previous.LocalTLS && p.Method != "auto"
	return s.apply(ctx, mode, previous, p, nil)
}

func (s Service) checkTransition(ctx context.Context, mode string, previous Policy) error {
	unit := ""
	if mode == "server" {
		unit = "pagehub-wsl.service"
	} else if mode == "wsl" && (previous.Method == "auto" || s.publicBinding(previous)) {
		unit = "pagehub-server.service"
	}
	if unit != "" {
		err := exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", unit).Run()
		if err == nil {
			return errors.New("请先完成或取消入口预切换")
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 3 {
			return errors.New("无法确认入口状态，请检查系统服务")
		}
	}
	return nil
}

func (s Service) recoverEntry(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return exec.CommandContext(ctx, "bash", s.Store.Path("current", "scripts", "entrypoint.sh"), "recover").Run()
}

// CLI 与网页共用入口切换和回退。网页额外等待实际 TLS 验收，期间保留旧材料。
func (s Service) apply(ctx context.Context, mode string, previous, p Policy, verify func() error) error {
	if mode == "local" && p.LocalTLS {
		path := s.Store.Path("config", "entrypoint")
		if _, err := os.Stat(path); os.IsNotExist(err) {
			if registry.AtomicWrite(path, []byte("local\n"), 0600) != nil {
				return errors.New("无法保存本机入口")
			}
		}
	}
	path := s.Store.Path("config", "certificate.json")
	if err := registry.WriteJSON(path, p, 0600); err != nil {
		return errors.New("无法保存证书策略")
	}
	var err error
	if mode != "local" || previous.LocalTLS || p.LocalTLS {
		err = s.recoverEntry(ctx)
	}
	var verification error
	if err == nil && verify != nil {
		verification = verify()
	}
	if err == nil && verification == nil {
		// 成功切换后收回上一版本的凭据，失败现场与独立平台备份不受影响。
		if previous.valid() && previous.Revision != "" && previous.Revision != p.Revision {
			staged, e := s.staged(previous.Method)
			if staged.Revision == previous.Revision || (e != nil && !os.IsNotExist(e)) {
				return nil
			}
			if err := os.RemoveAll(s.Store.Path("secrets", "https", previous.Revision)); err != nil {
				fmt.Fprintln(os.Stderr, "旧凭据清理失败，请检查 HTTPS 凭据目录")
			}
		}
		return nil
	}
	if registry.WriteJSON(path, previous, 0600) != nil || s.recoverEntry(context.Background()) != nil {
		return errors.New("证书配置应用失败，原入口恢复未确认，请保留现场并检查服务")
	}
	if verification != nil {
		return fmt.Errorf("%w，已恢复原入口", verification)
	}
	return errors.New("证书配置应用失败，已恢复原入口")
}

func (s Service) CLI(ctx context.Context, args []string, in io.Reader) (err error) {
	if len(args) == 0 {
		args = []string{"status"}
	}
	op := args[0]
	if op == "setup" || op == "import" || op == "renew" || op == "stage" || op == "unstage" {
		defer func() {
			state := "succeeded"
			if err != nil {
				state = "error"
			}
			receipt := object{"id": "self", "action": "cert-" + op, "state": state, "actor": "cli", "at": time.Now().UTC()}
			if registry.WriteJSON(s.Store.Path("state", "operations", "cert-"+rand.Text()+".json"), receipt, 0600) != nil {
				fmt.Fprintln(os.Stderr, "证书操作收据写入失败")
			}
		}()
	}
	switch {
	case op == "events" && len(args) == 1:
		return s.events(in)
	case op == "setup" && len(args) == 2:
		return s.configure(ctx, args[1:], in)
	case op == "import" && len(args) == 3:
		return s.configure(ctx, args, in)
	case op == "stage" && (len(args) == 2 || len(args) == 4), op == "unstage" && len(args) == 2:
		return s.stage(args[1:], in, op == "unstage")
	case op == "renew" && len(args) == 1:
		if err := s.Renew(ctx, ""); err != nil {
			return err
		}
		fmt.Println("新证书已通过本机 TLS 验收")
		return nil
	case op == "logs" && len(args) == 1:
		h := s.history()
		if len(h.Events) == 0 {
			fmt.Println("暂无 Caddy 证书事件")
		}
		for _, e := range h.Events {
			fmt.Println(e.At.Format(time.RFC3339), e.Message)
		}
		return nil
	case (op == "status" || op == "check") && len(args) == 1:
		st, e := s.Inspect(ctx)
		if e != nil {
			return e
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err = enc.Encode(st); err != nil {
			return err
		}
		if op == "check" && st.Method != "http" && !st.Verified {
			return errors.New("证书验收未通过")
		}
		return nil
	case op == "binding" && len(args) == 1:
		p, e := s.policy()
		if e != nil {
			return e
		}
		fmt.Println(s.publicBinding(p))
		return nil
	case op == "target" && len(args) == 2, op == "render" && len(args) == 3 && (args[2] == "running" || args[2] == "starting"):
		p, e := s.policy()
		if e != nil {
			return e
		}
		a, e := s.site(p, args[1])
		if e != nil {
			return e
		}
		if op == "target" {
			fmt.Println(a.Method)
			return nil
		}
		return s.render(ctx, p, a, args[2] == "running")
	}
	return errors.New("用法: pagehub cert status|setup|stage|unstage|check|renew|import <fullchain.pem> <private.key>|logs")
}
