# tutupic · 局域网 Web 相册

> 把手机照片归档到自家服务器，用浏览器像刷原生图库一样浏览、整理。

[English](README_EN.md) · 中文

[![Docker](https://img.shields.io/badge/Docker-compose-2496ED?logo=docker&logoColor=white)](https://www.docker.com/)
[![Go](https://img.shields.io/badge/Go-1.20-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Vue 3](https://img.shields.io/badge/Vue-3-42B883?logo=vuedotjs&logoColor=white)](https://vuejs.org/)
[![SQLite](https://img.shields.io/badge/SQLite-003B57?logo=sqlite&logoColor=white)](https://www.sqlite.org/)

---

## 📸 界面预览

| 时间线（按日期分组） | 文件视图（目录树） |
|:---:|:---:|
| ![时间线](doc/screenshots/01-timeline.png) | ![文件视图](doc/screenshots/02-file-root.png) |

| 文件视图（媒体文件） | 设置页 |
|:---:|:---:|
| ![文件视图-媒体](doc/screenshots/03-file-demo.png) | ![设置](doc/screenshots/04-settings.png) |

| 大图查看器 |
|:---:|
| ![查看器](doc/screenshots/05-viewer.png) |

> 截图中的照片为无版权的示例图片，目录名已打码。

---

## 为什么做 tutupic

手机里的照片越攒越多，云相册要么隐私存疑、要么按容量收费。tutupic 把照片留在**你自己的服务器**上，浏览器直接访问，不做用户体系、不搞复杂功能——把「归档 + 浏览 + 整理」这三件事做到顺手。

核心设计哲学：

- **文件系统是唯一真相**：照片原样躺在目录里，数据库只是索引缓存。任何时候删掉数据库重新扫描，照片都还在。
- **不搬动、不接管**：不要求把照片导入某个私有格式，不写任何派生文件进照片树。
- **极简单容器**：Go 后端 + Vue 前端 + SQLite 全部打进一个镜像（含 HEIC/视频解码依赖），一条命令跑起来。

---

## ✨ 功能

- **时间线浏览**：按 EXIF 拍摄时间分组，体验对齐手机原生图库；顶部下拉切顶层相册，翻页不跨界；滚动到底自动加载更多。
- **文件视图**：按真实目录树浏览，媒体 / 非媒体 / 文件夹一视同仁；全路径面包屑直达；长按进入多选，批量移动 / 重命名 / 删除。
- **大图查看器**：白底 / 黑底沉浸双模式，左右滑切图，双指缩放看原图，返回自动定位到当前图；CR2/HEIC/HEIF 显示按需生成的全尺寸派生 JPG，视频直出不转码。
- **上传**：网页选目录上传（默认「未整理」），大文件分片 + 断点续传，内容 hash 查重由你决定跳过还是保留。
- **回收站**：删除 = 移到隐藏回收站，随时恢复或彻底清空，不做物理删除。
- **外部改动跟随**：inotify 实时监听 + 启动时全量扫描兜底，用映射盘或其他服务改了文件，刷新就能跟上。

---

## ⚖️ 与同类产品对比

| 维度 | tutupic | Immich | PhotoPrism | 群晖 Photos | Google Photos |
|---|---|---|---|---|---|
| 定位 | 局域网轻量相册 | 自托管照片管理 | 自托管 AI 相册 | NAS 内置套件 | 公有云 |
| 部署 | 单容器，无外部服务 | 多容器 + Redis/DB | 多容器 + MariaDB | NAS 一键安装 | 无需部署 |
| 用户体系 | ❌ 单用户，无登录 | ✅ 多用户 | ✅ 多用户 | ✅ 多用户 | ✅ 账号 |
| 真相来源 | 文件系统 | 数据库 | 数据库 | 数据库 | 云存储 |
| 文件级整理 | ✅ 移动/重命名/删除 | 部分 | 部分 | ✅ 有 | 有限 |
| RAW / CR2 | ✅ dcraw 派生 | ✅ | ✅ | ✅ | 部分 |
| AI 人脸 / 地图 | ❌ 后置 | ✅ | ✅ | ✅ | ✅ |
| 数据主权 | ✅ 全在本地 | ✅ 全在本地 | ✅ 全在本地 | ✅ 全在本地 | ❌ 在云 |

> tutupic 的取舍：用「不做什么」换简单——不做多用户、不做 AI、不做同步客户端，换来极轻的部署和「文件系统即真相」的安心。

---

## 🚀 快速开始

前置：一台 Linux 服务器（Ubuntu 22.04+）、Docker + Docker Compose。

1. 克隆仓库：
   ```bash
   git clone git@github.com:tomwillow/tutupic.git
   cd tutupic
   ```
2. 准备配置：
   ```bash
   cp config/config.example.json config/config.json
   # 编辑 config.json，确认路径；默认照片目录挂载见 docker-compose.yml
   ```
3. 一键部署：
   ```bash
   bash scripts/deploy.sh
   ```
4. 浏览器打开 `http://<服务器IP>:1025`，首次索引在后台运行。

> 默认端口 **1025**。`config/` 和 `data/` 是项目根目录下两个显眼的挂载目录，改配置后 `docker compose restart tutupic` 生效。

---

## 🏗️ 技术架构

```
tutupic/
├── docker-compose.yml        # 单容器编排，挂载集中声明
├── Dockerfile                # Go + Vue dist + dcraw 打进镜像
├── config/
│   ├── config.example.json   # 配置模板
│   └── config.json           # 生效配置（.gitignore 忽略）
├── data/                     # 持久化：db + cache + trash
│   ├── tutupic.db            # SQLite 索引（WAL 三件套）
│   ├── cache/                # 缩略图派生缓存（按 hash 分目录）
│   └── trash/                # 回收站（按日期）
├── backend/                  # Go (Gin) 后端：索引 / 缩略图 / API
├── frontend/                 # Vue 3 (Vite) 前端：三视图 + 查看器
├── doc/                      # 需求文档 + 截图
└── scripts/                  # deploy.sh 部署脚本
```

- **后端**：Go 1.20 + Gin，SQLite 存索引（`assets` / `tasks` / `settings`），inotify 监听外部改动，dcraw 处理 CR2、heif-convert 处理 HEIC/HEIF。
- **前端**：Vue 3 + Vite，无路由库（视图状态写进 URL query，支持返回逐层退出与刷新恢复）。
- **真相**：`photos_root` 目录本身；DB、缩略图缓存、回收站都在 `data/`，单目录备份即可。

---

## ⚙️ 配置与运维

`config/config.json` 关键项：

| 字段 | 含义 | 默认 |
|---|---|---|
| `photos_root` | 照片根目录（容器内路径） | `/data/photos` |
| `cache_dir` | 缩略图缓存目录 | `/data/cache` |
| `trash_dir` | 回收站目录（与照片同挂载以支持瞬时 mv） | `/data/photos/.tutupic_trash` |
| `db_path` | SQLite 索引路径 | `/data/tutupic.db` |
| `listen` | 监听地址 | `0.0.0.0:1025` |
| `thumb_sizes` | 缩略图档位 | `[320, 1024]` |
| `media_exts` | 识别的媒体扩展名 | jpg/png/heic/cr2/mp4… |
| `cr2_tool` | CR2 转码工具 | `dcraw` |

常用命令：

```bash
bash scripts/deploy.sh                    # 构建 + 启动 + 健康检查
bash scripts/deploy.sh --rebuild-index    # 删库全量重建索引（慎用）
docker compose logs -f tutupic            # 跟随日志
docker compose restart tutupic            # 改 config.json 后重启生效
```

---

## 🚧 已知限制 & 非目标

- 单用户、无登录、无权限控制 —— 设计为局域网内使用。
- 不承担数据备份职责 —— 请在服务器侧另行备份照片。
- 不做：同步客户端、原生分享、收藏、编辑 / AI 修图、投屏。
- 地图视图、人物视图、AI 功能后置（数据库已预留 EXIF 全量 JSON）。
- 视频不转码（`<video>` 直出 + HTTP Range），宽度/高度字段暂为 0。

---

## 🗺️ 路线图

- [ ] 地图视图（读 EXIF GPS）
- [ ] 人物视图
- [ ] 收藏与标签
- [ ] AI 能力（后置）

---

## 📄 许可证

本项目采用 [MIT 许可证](LICENSE)。
