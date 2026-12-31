package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/adapters"
	"github.com/double-cloth-studio/PageHub/backend/internal/certificate"
	"github.com/double-cloth-studio/PageHub/backend/internal/control"
	"github.com/double-cloth-studio/PageHub/backend/internal/docker"
	"github.com/double-cloth-studio/PageHub/backend/internal/gateway"
	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/managed"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
func run() error {
	root := os.Getenv("PAGEHUB_ROOT")
	if root == "" {
		root = "/srv/pagehub"
	}
	if !filepath.IsAbs(root) {
		return errors.New("PAGEHUB_ROOT 必须为绝对路径")
	}
	store := registry.Store{Root: filepath.Clean(root)}
	port := os.Getenv("PAGEHUB_GATEWAY_PORT")
	if port == "" {
		port = "8080"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1024 || n > 65535 {
		return errors.New("网关端口无效")
	}
	image := os.Getenv("PAGEHUB_CADDY_IMAGE")
	if image == "" {
		image = "caddy:2.10.2-alpine"
	}
	d := docker.Client{}
	adapter := adapters.Builtin{Docker: d, GatewayURL: "http://127.0.0.1:" + port, DevImages: os.Getenv("PAGEHUB_DEV_IMAGES") == "true"}
	g := gateway.Gateway{Store: store, Docker: d, Image: image}
	service := lifecycle.Service{Store: store, Adapter: adapter, Gateway: g}
	args := os.Args[1:]
	if len(args) == 0 {
		return errors.New("需要命令: serve/status/app/add-app/recover/gateway/backup/update/rollback/remove-app/doctor")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	managedService := managed.Service{Legacy: service}
	if args[0] == "desired" {
		return managedService.CLI(ctx, args[1:])
	}
	switch args[0] {
	case "cert":
		return certificate.New(store).CLI(ctx, args[1:], os.Stdin)
	case "serve":
		listener, err := httpapi.UnixListener("/run/pagehub/runner.sock", 0660)
		if err != nil {
			return err
		}
		server := &http.Server{Handler: control.RunnerHandler(service), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 31 * time.Minute, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
		return server.Serve(listener)
	case "pack-node":
		if len(args) < 4 {
			return errors.New("用法: pack-node <id> <源码目录> <输出.zip> [--port 3000] [--path /路径/] [--health /] [--name 名称] [--script 脚本名]")
		}
		flags := flag.NewFlagSet("pack-node", flag.ContinueOnError)
		opts := importer.NodeOptions{ID: args[1]}
		flags.StringVar(&opts.Script, "script", "start", "package.json 中的 npm 启动脚本名")
		flags.StringVar(&opts.Name, "name", opts.ID, "应用名称")
		flags.StringVar(&opts.Path, "path", "/"+opts.ID+"/", "公开路径")
		flags.StringVar(&opts.Health, "health", "/", "容器内健康路径")
		flags.IntVar(&opts.Port, "port", 3000, "容器监听端口")
		if err = flags.Parse(args[4:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New("打包参数无效")
		}
		return importer.PackNode(ctx, args[2], args[3], opts)
	case "compose-review":
		if len(args) != 4 || !filepath.IsAbs(args[1]) || !manifests.RelativeFile(args[2]) || !manifests.ValidProject(args[3]) {
			return errors.New("用法: compose-review <绝对目录> <compose文件> <项目名>")
		}
		out, err := d.Run(ctx, args[1], "compose", "--project-directory", args[1], "--project-name", args[3], "-f", filepath.Join(args[1], args[2]), "config", "--format", "json")
		if err != nil {
			return err
		}
		var config map[string]any
		if err = json.Unmarshal(out, &config); err != nil {
			return err
		}
		canonical, err := json.Marshal(config)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(canonical)
		approvals := map[string]any{}
		services, _ := config["services"].(map[string]any)
		for name, value := range services {
			service, _ := value.(map[string]any)
			for key, value := range service {
				approvals[name+"."+key] = value
			}
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"config_sha256": hex.EncodeToString(sum[:]), "approvals": approvals})
	case "status":
		if _, err := os.Stat(store.Path("config", "pagehub.yaml")); err == nil {
			return managedService.CLI(ctx, []string{"status"})
		}
		r, err := store.Load()
		if err != nil {
			return err
		}
		statuses := []adapters.Status{}
		for _, a := range r.Apps {
			statuses = append(statuses, adapter.Inspect(ctx, a))
		}
		return json.NewEncoder(os.Stdout).Encode(statuses)
	case "doctor":
		if _, err := os.Stat(managedService.ConfigFile()); err == nil {
			return managedService.Doctor(ctx)
		}
		return service.Doctor(ctx)
	case "gateway":
		if len(args) != 2 || args[1] != "reload" {
			return errors.New("用法: gateway reload")
		}
		return g.Reload(ctx)
	case "app":
		if len(args) != 3 {
			return errors.New("用法: app start|stop|restart <id>")
		}
		a, err := store.Get(args[2])
		if err != nil {
			return err
		}
		plan, err := adapter.Plan(a, args[1])
		if err != nil {
			return err
		}
		return service.Execute(ctx, plan)
	case "recover":
		f := flag.NewFlagSet("recover", flag.ContinueOnError)
		force := f.Bool("force", false, "")
		check := f.Bool("check", false, "")
		_ = f.Bool("boot", false, "")
		if err = f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 0 || (*force && *check) {
			return errors.New("恢复参数无效，检查与强制恢复不能混用")
		}
		return service.Recover(ctx, *force, *check)
	case "add-app", "update", "adopt-app":
		update := args[0] == "update"
		offset := 1
		id := ""
		if update {
			if len(args) < 3 {
				return errors.New("用法: update <id> <package> [选项]")
			}
			id = args[1]
			offset = 2
		}
		if len(args) <= offset {
			return errors.New("缺少应用包路径")
		}
		archive := args[offset]
		f := flag.NewFlagSet("import", flag.ContinueOnError)
		dry := f.Bool("dry-run", false, "")
		sha := f.String("approved-sha256", "", "")
		receipt := f.String("maintenance-receipt", "", "")
		project := f.String("project-name", "", "")
		expectedID := f.String("expected-id", "", "")
		if err = f.Parse(args[offset+1:]); err != nil {
			return err
		}
		if f.NArg() != 0 {
			return errors.New("应用包路径后有多余参数")
		}
		imp := importer.Importer{Store: store, Adapter: adapter, Gateway: g}
		if args[0] == "adopt-app" && *project == "" {
			return errors.New("接管需要 --project-name <现有项目名>")
		}
		if args[0] != "adopt-app" && *project != "" {
			return errors.New("--project-name 仅用于显式 adopt-app")
		}
		if update {
			if *expectedID != "" && *expectedID != id {
				return errors.New("指定目标 ID 冲突")
			}
			*expectedID = id
		}
		plan, err := imp.Import(ctx, archive, importer.Options{DryRun: *dry, ApprovedSHA256: *sha, Update: update, MaintenanceReceipt: *receipt, AdoptProject: *project, ExpectedID: *expectedID})
		_ = json.NewEncoder(os.Stdout).Encode(plan)
		return err
	case "restore":
		if len(args) < 3 || len(args) > 4 || (len(args) == 4 && args[3] != "--dry-run") {
			return errors.New("用法: restore <id> <备份目录> [--dry-run]")
		}
		if managedService.IsManaged(args[1]) {
			a, err := store.Get(args[1])
			if err != nil {
				return err
			}
			if a.Manifest.Kind == "compose" {
				if len(args) == 4 {
					return managedService.VerifyBackup(ctx, args[1], args[2])
				}
				return managedService.CLI(ctx, []string{"restore", args[1], "--backup", args[2]})
			}
		}
		return service.Restore(ctx, args[1], args[2], len(args) == 4)
	case "backup":
		if len(args) == 4 && args[1] == "verify" && managedService.IsManaged(args[2]) {
			a, e := store.Get(args[2])
			if e != nil {
				return e
			}
			if a.Manifest.Kind == "compose" {
				return managedService.VerifyBackup(ctx, args[2], args[3])
			}
		}
		if len(args) == 2 && managedService.IsManaged(args[1]) {
			return managedService.CLI(ctx, args)
		}
		if len(args) == 4 && args[1] == "verify" {
			return service.VerifyBackup(ctx, args[2], args[3])
		}

		if len(args) != 2 {
			return errors.New("用法: backup <id>")
		}
		dest, err := service.Backup(ctx, args[1])
		if err == nil {
			fmt.Println(dest)
		}
		return err
	case "rollback":
		if len(args) == 2 && managedService.IsManaged(args[1]) {
			return managedService.Rollback(ctx, args[1])
		}
		if len(args) < 2 {
			return errors.New("用法: rollback <id> [--maintenance-receipt <file>]")
		}
		f := flag.NewFlagSet("rollback", flag.ContinueOnError)
		receipt := f.String("maintenance-receipt", "", "")
		if err = f.Parse(args[2:]); err != nil {
			return err
		}
		if f.NArg() != 0 {
			return errors.New("回滚目标后有多余参数")
		}
		return service.Rollback(ctx, args[1], *receipt)
	case "remove-app":
		if len(args) != 2 {
			return errors.New("用法: remove-app <id>")
		}
		if managedService.IsManaged(args[1]) {
			return managedService.Uninstall(ctx, args[1])
		}
		return service.Remove(ctx, args[1])
	case "logs":
		if len(args) != 2 {
			return errors.New("用法: logs <id>")
		}
		a, err := store.Get(args[1])
		if err != nil {
			return err
		}
		if a.Manifest.Kind == "static" {
			fmt.Println("静态应用由共享网关提供访问日志，请使用 pagehub logs gateway")
			return nil
		}
		out, err := d.Compose(ctx, a, "logs", "--tail", "100", "--no-color")
		if err == nil {
			fmt.Print(string(out))
		}
		return err
	default:
		return errors.New("未知命令")
	}
}
