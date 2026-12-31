package certificate

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

// 每种方式只登记一个可复用的材料版本。版本和文件路径始终留在主机。
func (s Service) stagedPath(method string) string {
	return filepath.Join(s.secretDir(), method+".json")
}

func (s Service) staged(method string) (Policy, error) {
	if method != "import" && !(Policy{Method: method}).dns() {
		return Policy{}, errPolicy
	}
	p, err := readPolicy(s.stagedPath(method))
	if err != nil {
		return Policy{}, err
	}
	if p.Method != method || p.LocalTLS {
		return Policy{}, errPolicy
	}
	return p, nil
}

func (s Service) stage(args []string, in io.Reader, remove bool) error {
	unlock, err := registry.Lock(s.Store.Path("state", "platform.lock"))
	if err != nil {
		return errors.New("平台正忙")
	}
	defer unlock()
	current, err := s.policy()
	if err != nil {
		return err
	}
	old, err := s.staged(args[0])
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	path := s.stagedPath(args[0])
	if remove {
		if err := os.Remove(path); err != nil {
			return errors.New("未能撤销备用证书材料，请确认已准备该策略")
		}
	} else {
		p, err := s.prepare(args, in)
		if err != nil {
			return err
		}
		if err := registry.WriteJSON(path, p, 0600); err != nil {
			return err
		}
	}
	if old.Revision != "" && old.Revision != current.Revision {
		return os.RemoveAll(filepath.Join(s.secretDir(), old.Revision))
	}
	return nil
}
