package presentation

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

const ImagePrefix = "/_pagehub/api/portal/images/"

var imageName = regexp.MustCompile(`^(avatar|background|project-[a-z][a-z0-9-]{1,47})-[a-f0-9]{64}\.png$`)

type ImageUpload struct {
	AppID      string `json:"appId,omitempty"`
	Background bool   `json:"background,omitempty"`
	PNG        []byte `json:"png"`
}

// 与前端 grayLevel 使用相同的亮度权重与中性灰。RGBA 已预乘透明度，补上底色即可。
func grayscaleBackground(src image.Image) *image.Gray {
	bounds := src.Bounds()
	dst := image.NewGray(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := src.At(x, y).RGBA()
			light := (0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b)) / 257
			gray := light + 96*(1-float64(a)/65535)
			dst.SetGray(x, y, color.Gray{Y: uint8(math.Round(gray))})
		}
	}
	return dst
}

// 图片按用途和内容命名。上传只保存文件，配置提交后才允许公开访问。
func UploadImage(store registry.Store, upload ImageUpload) (string, error) {
	slot, limit := "avatar", 512
	if upload.Background {
		if upload.AppID != "" {
			return "", errors.New("背景图不能指定项目")
		}
		slot, limit = "background", 256
	} else if upload.AppID != "" {
		if !manifests.IDPattern.MatchString(upload.AppID) {
			return "", errors.New("项目标识无效")
		}
		app, err := store.Get(upload.AppID)
		if err != nil || !DisplayReady(store, app) {
			return "", errors.New("项目暂不可展示")
		}
		slot, limit = "project-"+upload.AppID, 256
	}
	config, err := png.DecodeConfig(bytes.NewReader(upload.PNG))
	if err != nil || config.Width > limit || config.Height > limit {
		return "", fmt.Errorf("请上传边长不超过 %d 像素的 PNG 图片", limit)
	}
	img, err := png.Decode(bytes.NewReader(upload.PNG))
	if err != nil {
		return "", errors.New("图片内容无效")
	}
	if upload.Background {
		img = grayscaleBackground(img)
	}
	// 重新编码，去掉元数据、额外数据块和文件尾部内容。
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		return "", errors.New("图片处理失败")
	}
	name := fmt.Sprintf("%s-%x.png", slot, sha256.Sum256(data.Bytes()))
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

func validImage(store registry.Store, path, slot string) bool {
	if localAsset(path) {
		return true
	}
	name, ok := strings.CutPrefix(path, ImagePrefix)
	parts := imageName.FindStringSubmatch(name)
	if !ok || parts == nil || parts[1] != slot {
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
	allowed := parts[1] == "avatar" && settings.Profile.AvatarPath == path ||
		parts[1] == "background" && slices.Contains(settings.Profile.BackgroundPaths, path)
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
	keep := map[string]bool{}
	for _, version := range []Settings{current, previous} {
		keep[version.Profile.AvatarPath] = true
		for _, path := range version.Profile.BackgroundPaths {
			keep[path] = true
		}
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
