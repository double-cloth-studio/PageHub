package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func (b Builtin) externalArgs(a registry.Record) []string {
	s := a.Manifest.Source
	return []string{"compose", "--project-name", s.Project, "--project-directory", s.ComposeDirectory, "-f", filepath.Join(s.ComposeDirectory, s.ComposeFile)}
}

func (b Builtin) validateExternalCompose(ctx context.Context, a registry.Record) error {
	if err := a.Manifest.Validate(b.DevImages); err != nil {
		return err
	}
	config, digest, err := b.externalConfig(ctx, a)
	if err != nil {
		return err
	}
	if digest != a.Manifest.Source.ConfigSHA256 {
		return errors.New("既有 Compose 配置摘要已变化，请重新审核")
	}
	return checkExternalApprovals(config, a.Manifest.Source.Approvals)
}

func (b Builtin) externalConfig(ctx context.Context, a registry.Record) (map[string]any, string, error) {
	out, err := b.Docker.Run(ctx, a.Manifest.Source.ComposeDirectory, append(b.externalArgs(a), "config", "--format", "json")...)
	if err != nil {
		return nil, "", err
	}
	var config map[string]any
	if err = json.Unmarshal(out, &config); err != nil {
		return nil, "", err
	}
	canonical, err := json.Marshal(config)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(canonical)
	return config, hex.EncodeToString(sum[:]), nil
}

// 审核与执行共用同一个白名单。完整值只保留在 Runner，管理页按字段和整份配置的摘要审批。
func (b Builtin) ReviewExternal(ctx context.Context, source manifests.Source) (manifests.Source, error) {
	if !manifests.ValidProject(source.Project) || !manifests.RelativeFile(source.ComposeFile) || !filepath.IsAbs(source.ComposeDirectory) || filepath.Clean(source.ComposeDirectory) != source.ComposeDirectory {
		return source, errors.New("工程目录、文件或工程名无效")
	}
	a := registry.Record{Manifest: manifests.Manifest{Source: source}}
	config, digest, err := b.externalConfig(ctx, a)
	if err != nil {
		return source, err
	}
	source.ConfigSHA256 = digest
	source.Approvals, err = externalApprovals(config)
	return source, err
}

func checkExternalApprovals(config, approvals map[string]any) error {
	required, err := externalApprovals(config)
	if err != nil {
		return err
	}
	for field, value := range required {
		approved, exists := approvals[field]
		left, _ := json.Marshal(approved)
		right, _ := json.Marshal(value)
		if !exists || string(left) != string(right) {
			return fmt.Errorf("需要精确授权 source.approvals[%s]", field)
		}
	}
	return nil
}

func externalApprovals(config map[string]any) (map[string]any, error) {
	services, ok := config["services"].(map[string]any)
	if !ok || len(services) == 0 {
		return nil, errors.New("Compose 缺少服务")
	}
	required := make(map[string]any)
	for name, value := range services {
		service, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("Compose 服务无效")
		}
		for key, value := range service {
			// 普通字段沿用标准白名单，挂载和安全相关字段必须逐项确认具体值。
			if key != "volumes" && (key != "security_opt" || allowedSecurityOptions(value)) && allowedServiceField(key, value) {
				continue
			}
			field := name + "." + key
			if _, exists := required[field]; exists {
				return nil, errors.New("审批字段存在歧义")
			}
			required[field] = value
		}
	}
	return required, nil
}

func (b Builtin) externalComposeAction(ctx context.Context, a registry.Record, action string) error {
	if err := b.validateExternalCompose(ctx, a); err != nil {
		return err
	}
	_, err := b.Docker.Run(ctx, a.Manifest.Source.ComposeDirectory, append(b.externalArgs(a), action)...)
	return err
}
