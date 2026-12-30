package presentation

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image/png"
	"log"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

const ImagePrefix = "/_pagehub/api/portal/images/"

var imageName = regexp.MustCompile(`^(avatar|project-[a-z][a-z0-9-]{1,47})-[a-f0-9]{64}\.png$`)

type ImageUpload struct {
	AppID string `json:"appId,omitempty"`
	PNG   []byte `json:"png"`
}

func imageSlot(appID string) string {
	if appID == "" {
		return "avatar"
	}
	return "project-" + appID
}

// 图片按用途和内容命名。上传只保存文件，配置提交后才允许公开访问。
func UploadImage(store registry.Store, upload ImageUpload) (string, error) {
	limit := 512
	if upload.AppID != "" {
		if !manifests.IDPattern.MatchString(upload.AppID) {
			return "", errors.New("项目标识无效")
		}
		app, err := store.Get(upload.AppID)
		if err != nil || !DisplayReady(store, app) {
			return "", errors.New("项目暂不可展示")
		}
		limit = 256
	}
	config, err := png.DecodeConfig(bytes.NewReader(upload.PNG))
	if err != nil || config.Width > limit || config.Height > limit {
		return "", fmt.Errorf("请上传边长不超过 %d 像素的 PNG 图片", limit)
	}
	img, err := png.Decode(bytes.NewReader(upload.PNG))
	if err != nil {
		return "", errors.New("图片内容无效")
	}
	// 重新编码，去掉元数据、额外数据块和文件尾部内容。
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		return "", errors.New("图片处理失败")
	}
	name := fmt.Sprintf("%s-%x.png", imageSlot(upload.AppID), sha256.Sum256(data.Bytes()))
	unlock, err := registry.Lock(store.Path("state", "portal", "settings.lock"))
	if err != nil {
		return "", errors.New("展示配置正在写入，请稍后重试")
	}
	defer unlock()
	if err := registry.AtomicWrite(store.Path("state", "portal", "images", name), data.Bytes(), 0600); err != nil {
		return "", errors.New("图片保存失败，请检查存储空间和权限")
	}
	return ImagePrefix + name, nil
}

func validImage(store registry.Store, path, appID string) bool {
	if localAsset(path) {
		return true
	}
	name, ok := strings.CutPrefix(path, ImagePrefix)
	parts := imageName.FindStringSubmatch(name)
	if !ok || parts == nil || parts[1] != imageSlot(appID) {
		return false
	}
	info, err := os.Lstat(store.Path("state", "portal", "images", name))
	return err == nil && info.Mode().IsRegular()
}

func ReadImage(store registry.Store, name string, admin bool) ([]byte, error) {
	parts := imageName.FindStringSubmatch(name)
	if parts == nil {
		return nil, os.ErrNotExist
	}
	settings, err := readSettings(store)
	if err != nil {
		return nil, os.ErrNotExist
	}
	// 按文件名定位单个项目，只对该项目复核与公开目录相同的准入条件。
	path := ImagePrefix + name
	allowed := parts[1] == "avatar" && settings.Profile.AvatarPath == path
	if appID, ok := strings.CutPrefix(parts[1], "project-"); ok {
		for _, project := range settings.Projects {
			if project.AppID != appID || project.IconPath != path {
				continue
			}
			if admin {
				allowed = true
			} else if project.DisplayEnabled {
				app, err := store.Get(appID)
				allowed = err == nil && DisplayReady(store, app)
			}
			break
		}
	}
	if !allowed {
		return nil, os.ErrNotExist
	}
	data, err := os.ReadFile(store.Path("state", "portal", "images", name))
	if err != nil || !strings.HasSuffix(name, fmt.Sprintf("-%x.png", sha256.Sum256(data))) {
		return nil, os.ErrNotExist
	}
	return data, nil
}

// 在配置锁内清理旧文件，保留上一版本以及其他标签页最近一天上传的草稿。
func cleanImages(store registry.Store, current, previous Settings) {
	dir := store.Path("state", "portal", "images")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("读取展示图片目录失败: %v", err)
		return
	}
	keep := map[string]bool{current.Profile.AvatarPath: true, previous.Profile.AvatarPath: true}
	for _, version := range []Settings{current, previous} {
		for _, project := range version.Projects {
			keep[project.IconPath] = true
		}
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, entry := range entries {
		name := entry.Name()
		if !imageName.MatchString(name) || keep[ImagePrefix+name] {
			continue
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() && info.ModTime().Before(cutoff) {
			if err := os.Remove(store.Path("state", "portal", "images", name)); err != nil {
				log.Printf("清理展示图片失败: %v", err)
			}
		}
	}
}
