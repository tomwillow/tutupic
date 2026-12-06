package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tutupic/internal/api"
	"tutupic/internal/config"
	"tutupic/internal/db"
	"tutupic/internal/scanner"
	"tutupic/internal/thumb"
)

func main() {
	cfg := flag.String("config", "config.json", "配置文件路径")
	flag.Parse()

	// 配置文件路径相对可执行文件目录解析（部署时从任意 cwd 启动都稳定）
	exeDir, _ := filepath.Abs(filepath.Dir(os.Args[0]))
	cfgPath := *cfg
	if !filepath.IsAbs(cfgPath) {
		cfgPath = filepath.Join(exeDir, cfgPath)
	}
	if err := config.Load(cfgPath); err != nil {
		log.Fatalf("加载配置失败 (%s): %v", cfgPath, err)
	}
	log.Printf("照片根目录: %s", config.C.PhotosRoot)
	log.Printf("缓存目录: %s", config.C.CacheDir)
	log.Printf("CR2 工具: %v", thumb.IsCR2ToolAvailable())

	if err := db.Open(config.C.DBPath); err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	// 清理历史已完成任务记录
	db.CleanDoneTasks()

	s := scanner.New()
	srv := &api.Server{Scanner: s}

	// 启动即时入队缩略图任务：缓存文件已存在则直接补标状态、不再入队，避免重启时任务堆积
	enqueue := func(a *db.Asset) {
		if a.MediaType == "video" {
			return
		}
		if existing, err := db.GetByPath(a.Path); err == nil && existing.ThumbStatus == 1 {
			return // 已标记完成
		}
		if p := thumb.CacheAbsPath(a.Path, 320); p != "" {
			if _, err := os.Stat(p); err == nil {
				// 缓存文件已在（之前生成过），补标状态即可
				db.SetThumbStatusByPath(a.Path, 1)
				return
			}
		}
		db.Enqueue("thumb", a.Path, 1)
	}

	// 首次全量扫描（后台），完成后启动 inotify 监听
	go func() {
		if err := s.ScanFull(enqueue); err != nil {
			log.Printf("全量扫描错误: %v", err)
		}
		log.Println("全量扫描完成，启动 inotify 监听")
		if err := s.Watch(func(rel string, removed bool) {
			if removed {
				db.DeleteByPath(rel)
				return
			}
			abs := filepath.Join(config.C.PhotosRoot, filepath.FromSlash(rel))
			fi, err := os.Stat(abs)
			if err != nil {
				return
			}
			ext := strings.ToLower(filepath.Ext(rel))
			if !config.IsMedia(ext) {
				return
			}
			// 增量：复用 buildAsset 逻辑通过一次单文件扫描实现
			a := scanOne(rel, abs, fi, ext)
			if a != nil {
				db.UpsertAsset(a)
				db.Enqueue("thumb", a.Path, 1)
			}
		}); err != nil {
			log.Printf("inotify 启动失败: %v", err)
		}
	}()

	// 缩略图任务 worker（单并发，优先级由队列表保证）
	go func() {
		for {
			t, err := db.NextTask()
			if err != nil {
				time.Sleep(2 * time.Second)
				continue
			}
			switch t.Type {
			case "thumb":
				a, err := db.GetByPath(t.Target)
				if err != nil {
					db.FinishTask(t.ID, true, "asset not found")
					continue
				}
				if _, err := thumb.Generate(a); err != nil {
					db.SetThumbStatus(a.ID, 2)
					db.FinishTask(t.ID, true, err.Error())
				} else {
					db.SetThumbStatus(a.ID, 1)
					db.FinishTask(t.ID, false, "")
				}
			}
		}
	}()

	r := srv.Router()
	// 托管前端静态文件（生产构建产物 frontend/dist），单端口访问
	dist := filepath.Join(exeDir, "..", "frontend", "dist")
	if _, err := os.Stat(dist); err == nil {
		r.NoRoute(func(c *gin.Context) {
			// SPA 回退：非 /api 且文件不存在时返回 index.html
			c.File(filepath.Join(dist, "index.html"))
		})
		r.StaticFS("/assets", http.Dir(filepath.Join(dist, "assets")))
		r.StaticFile("/", filepath.Join(dist, "index.html"))
		r.StaticFile("/favicon.ico", filepath.Join(dist, "favicon.ico"))
		log.Printf("前端静态目录: %s", dist)
	}
	log.Printf("服务启动: http://%s", config.C.Listen)
	if err := r.Run(config.C.Listen); err != nil {
		log.Fatal(err)
	}
}

// scanOne 扫描单个文件生成 Asset（增量用）。
func scanOne(rel, abs string, fi os.FileInfo, ext string) *db.Asset {
	a, err := scanner.BuildAsset(rel, abs, fi, ext)
	if err != nil {
		return nil
	}
	return a
}
