# tutupic 需求文档

> 局域网 Web 相册。把手机照片/视频归档到 Ubuntu 服务器，在线浏览体验对齐手机原生图库。
> 状态：**需求已定稿**（2026-12-06），共 33 条决策，全部经确认。本文档只描述「做什么」，不含实现代码。

---

## 1. 定位与边界

| 项 | 结论 |
|---|---|
| 产品 | tutupic（照片项目，与 tutudu 词汇 App 无关） |
| 项目落点 | `Z:\services\tutupic` |
| 访问方式 | 局域网 Web（手机 + PC 浏览器） |
| 用户机制 | **不做**。无登录、无权限控制、无用户隔离 |
| 数据安全职责 | **不承担**。服务器照片已在其他服务做了自动备份，本系统只负责归档 + 浏览 + 整理 |
| 第一版核心 | 时间线浏览 + 文件视图整理 |
| 后置功能 | 地图视图、人物视图、收藏、分享、编辑、AI、投屏、同步客户端 |

---

## 2. 服务器现状（探查事实，2026-12-06）

路径 `Z:\FILE\photos`（WebDAV 映射自 Ubuntu 服务器 home 目录）：

- **规模**：293.38 GiB / 25,195 文件 / 675 目录 / 36 个顶层目录
- **顶层命名**：年份或年段（`2009高中之前`、`2009-2013`、…、`2023`、`2026`）与主题（`兔子家人`、`华阳装修`、`山南`、`车`…）混用
- **事件目录**：主流 `YYYY.MM.DD 事件名`（如 `2018/2018.04.29 武侯祠`），也有 `YYYY.MM`、日期区间（`2017.01.16-23 广州之旅`）、纯事件名
- **三级结构**：常见 `JPEG/`、`视频/`、`Selected/`、`Camera/未分类照片/`
- **已存在**「未整理」目录（含 `新建文件夹`/`Video`/`Camera未分类照片`/`未鉴定`）
- **格式分布**：jpg 16461、cr2 2502、mp4 1476、heic 374、mov 340、jpeg 1451、png 92、avi 64、mts 34；非媒体 doc 1197、xmp 685、picasa.ini 205
- **伴随文件**：CR2 多带同名 `.xmp`；历史遗留 `.picasa.ini` 205 个、`.BridgeSort` 9 个
- **动态**：探查期间 `2026` 目录在增长 → 服务器正被外部写入，索引必须容忍外部改动

---

## 3. 核心架构决策

| # | 决策 | 结论 |
|---|---|---|
| D1 | 真相来源 | **文件系统目录为唯一真相**，DB 只是索引缓存 |
| D2 | 外部改动 | 文件可被映射盘/其他服务直接改动；inotify 实时监听 + 启动时全量扫描兜底 |
| D3 | 日期依据 | 时间线分组用 EXIF 拍摄时间，缺失回退文件 mtime；目录命名用同一日期 |
| D4 | 派生文件位置 | 独立目录 `data/cache`（容器内 `/data/cache`），按 hash 分目录；照片树内仅允许隐藏目录 `.tutupic_trash`（回收站），其被扫描与 inotify 跳过，避免自触发循环 |
| D5 | 回收站位置 | `~/FILE/photos/.tutupic_trash`（容器内 `/data/photos/.tutupic_trash`）/按日期，删除 = `os.Rename` 瞬时 mv 进来，可恢复；与照片同挂载以避免跨 bind mount 的 EXDEV 全文件复制 |
| D6 | 技术栈 | Go(Gin) + Vue3(Vite) + **SQLite**（单用户零并发，DB 单文件可随照片备份） |
| D7 | 部署方式 | **Docker Compose 单容器**。`config/`、`data/` 两个显眼挂载目录置于项目根；dcraw 打进镜像；照片目录 rw 挂载（2026-12-06 补充） |

---

## 4. 功能需求

### 4.1 时间线视图（照片 tab）

- 按日期分组，样式对齐手机图库（图：`doc/refs/c12e652b16782c96afba2ca31f70463a.jpg`）
- 顶部「全部 ▼」下拉：切顶层大类（36 个），选一个只看该大类；时间线内仍按日期分组
- 翻页（左右滑）**不出当前筛选集合**：选了 2026 就只在 2026 内翻，不跨界
- 列表用预生成的多级缩略图；点开先模糊占位后原图，相邻图片预加载

### 4.2 文件视图（文件 tab）

按真实目录树浏览，文件视图本质是文件管理器（三类行：媒体 / 非媒体 / 文件夹一视同仁）。目标布局参考 `doc/refs/8df9449f9b86de38699aed359fb23370.jpg`（文件选择器）与 `doc/refs/8536a4535434bf2b02e29d02c4214606.jpg`（现有长按态）。

**5.1 两种互斥模式（底部条）**
- 无选中：底部维持「照片 / 文件 / 发现」三图标 tabbar。
- 进入多选（触发点 = 长按任意行 500ms 或点工具栏「选择」，**不是**选中数 ≥1）：底部替换为文件选择控件 = 「移动到… / 删除」两项（0 选中时置灰但保留）。
- 选择控件抬到 App 层（`selection-change` 事件）与 tabbar 互斥渲染；选中项只加右侧勾选圈 + 整行浅底，不加大小/权限/日期列。黑色 `selbar`「已选 N 项」删除。

**5.2 全路径面包屑**
- 删除「↑上级」「🏠根」两个按钮，改为全路径；第一级 `/`，分隔符 `/`，每段可点直达，当前段不可点。
- 层级过深时横向滚动，进入目录自动滚到最右，允许横向拖动查看。
- 点击任一级跳转 = 清空选择 + 退出多选；`navigate()` 与 `watch(props.dir)` 均显式退出，但单层加载本身只清选择集（加载完成回调里 `clearSelection()`，移动/删除后刷新不误踢出多选）。
- 浏览器返回 / 刷新 / popstate 直接退出并清空，不弹「放弃选择」确认。
- 路径是相对 `PhotosRoot` 的逻辑路径，前端自行 split。

**5.3 可选范围与列表行**
- 抹掉 `is_media` 限制：媒体行、非媒体 📄 行、文件夹行三类都能长按 500ms 进入多选并自动勾选、都能勾选、都进「全选」；`M = dirs.length + files.length`，文件夹计 1 项不展开子树。
- 普通模式：单击文件夹名进入子目录、单击媒体打开查看器、单击 📄 静默（cursor 默认，不弹「不可预览」）；多选模式：点行 = 切换勾选，**不提供进子目录**（靠「取消」或点面包屑），「看图」按钮多选态隐藏；删除 `@dblclick`（与单击重复）。
- 桌面端只用「选择」按钮 + 点行勾选，不做 hover checkbox / Ctrl / Shift 区间选择。
- 「全选」只在顶部选择栏，全选态变「取消全选」；底部不重复放。不做复制 / 剪切 / 区间选择 /「更多」。重命名见 §5.8。

**5.4 顶部选择栏**
- 仅多选模式出现：左「已选 N / 共 M 项」，右「全选 / 取消全选」+「取消」。普通模式顶部保留品牌行 + 设置 / 回收站 / 上传。

**5.5 文件夹语义**
- 删除文件夹：独立二次确认，弹窗显示路径 + 递归影响的媒体文件数（不是简单的「删除 N 个文件」）。
- 移动：整棵子树移动；目标下拉在前端过滤掉「自身及其后代」，后端 `/api/move/execute` 再兜底校验；`openMove` 默认目标由「当前目录」（原地移动）改为上级，要求用户确认。
- 混合选中（目录 + 其下文件同时被选）：提交前前端归一化，剔除被选中目录覆盖的后代项，避免重复处理。
- **目录允许「全部覆盖」**（Q16）：三个策略（跳过 / 重命名加后缀 / 覆盖）对目录与文件一致。

**5.6 后端目录展开（方案 A）与回收站（Q17=③ / Q18=② / Q19=③）**
- 删除 / 移动目录时：磁盘整棵 `os.Rename` 一次；DB 与回收站 manifest 按「目录展开成一批文件」逐条处理 —— 递归枚举子树，每个子文件复用现有单文件删 / 移逻辑（`DeleteByPath` / `UPDATE assets SET path`、`db.go:100`、`ops.go:281-309`），天然兼容现有回收站恢复。不新增 `LIKE 'dir/%'` 批量 SQL（方案 B，要连恢复逻辑重写）。
- 覆盖备份：覆盖前先把目标子树逐条移进回收站并写 manifest（与 `/api/delete` 同格式、同日期目录，不新增 manifest 字段、回收站条目平铺不特殊标注），再执行 `os.Rename`。
- 恢复语义：统一「重命名加后缀」还原到同级目录（`目录名_恢复1`），绝不碰已覆盖后的新目录；复用 `conflict:"rename"` 的加后缀逻辑（`ops.go:220-228`），不重写。
- Toast（两处，新增轻量全局 toast，替代 `alert`）：覆盖完成 → `已覆盖，原目录已备份到回收站（N 个文件）`；恢复完成 → `为避免覆盖，已恢复为「XXX_恢复1」`。
- `paths` 是相对路径拼 `filepath.Join(PhotosRoot, rel)`（`api.go:114-116`），实现时补 `..` 穿越校验。
- 核对 `restore` 的 `filepath.Walk`（`ops.go:336/355`）与「manifest 逐条记子文件」格式兼容。

**5.7 目录数据所有权（唯一数据源，与照片视图对齐）**
- 单层目录的 `dirs/files` 由消费方持有（`composables/useDirList.ts`：`load` / `removePaths` / `total` / `allPaths`），`DirBrowser` 退化为纯渲染组件（`props: path/dirs/files` + `navigate` 等事件），不再自己 `api.files()`。
- 删除 / 移动成功后就地过滤**同一份数组**（`useDirList.removePaths`），渲染源 === 数据源，DOM 立即少行 —— 与 `Timeline.items` 同构。不接受「父级过滤副本、子组件仍渲染原件」的双份状态（曾导致文件视图删完行不动、而照片视图正常）。
- 文件视图与移动对话框各建一个 `useDirList` 实例；移动对话框的 `initial` 失效降级时同步把目标目录改成降级后的目录，避免「搬向不存在的目录」。
- 文件视图查看器里的 `list` 仍是 `openMedia` 时的拷贝（与数据源独立），删除后由 `Viewer.deleted → FileView.syncRemoved` 回写数据源；`openMedia` 对 `index === -1`（残留行）直接返回。

**5.8 重命名（选择栏「移动到… / 重命名 / 删除」中间项，Q0 推翻原「不做重命名」）**
- **范围**：文件 / 文件夹 / 照片都能重命名，两个视图底部选择栏都放此按钮。仅 `count === 1` 时 enable，否则置灰 + tooltip「仅可重命名单个项目」。严格限当前目录内改 basename，不夹带移动（`/` `\` 均禁）。
- **对话框**：焦点默认在文本框、内容=当前名；文件只选主名（保留扩展名）、文件夹全选；下方「确认 / 取消」；Enter 确认 / Esc 取消 / 点遮罩**不**关闭（防误触丢输入）。
- **校验**（`frontend/src/rename.ts` validateRenameName 与后端 `ops.go` validateRenameName 一一对应）：首尾空格/点自动 **trim**（Q15）；禁 `< > : " / \ | ? *` + 控制字符；禁保留名 `CON/PRN/AUX/NUL/COM1–9/LPT1–9`（含 `CON.txt` 变体）；长度 ≤255 字节（ext4 上限，取 ext4 ∩ NTFS 严格交集，挂载盘为 NTFS）；大小写不敏感重名（`abc`→`ABC`）按冲突报错。
- **无效输入反馈**（Q5，替代原「弹窗」方案）：对话框**不退出**，文本框标红 + 快速左右晃动 + 下方红字显示原因；用户任意输入后红框与红字立即消失。后端失败（重名/权限/IO，Q11）复用同一套内联反馈，不自动加后缀、不另弹 alert。
- **成功**：对话框消失、列表刷新。
  - 名称未变化：静默关闭 + toast 当前文件名。
  - 成功：toast `旧名->新名`。文件视图按 name 升序会跳位，需滚动定位并把选中态留在新路径；照片视图按 `taken_at` 排序不受影响，就地换 path、保留位置/滚动/选中。
- **后端**（`POST /api/rename`，`ops.go` renameAsset）：`safeRel` + 上述校验 → inotify 抑制窗口（`scanner.MutePaths` 2 秒，防 MOVED_FROM/MOVED_TO 覆盖）→ `os.Rename` → 事务更新 DB `assets.path`（文件单条；目录 `listFilesUnder` 展开子树逐条，方案 A）→ 失败反向 `os.Rename` 回滚磁盘。
- **测试**：前端 `rename.test.ts`（校验 + 默认选中）；后端 `rename_test.go`（校验规则、文件/目录 DB 联动、重名/大小写冲突、未变化）。

**5.7 测试覆盖**
- `frontend/src/logic.test.ts` 原有 45 例**无一条覆盖多选**，补三组纯函数测试：选中集归一化（剔除被选目录后代）、面包屑分段、全选 / 取消全选态。

### 4.3 大图查看器

参考图：`doc/refs/49632593a38f89572063ead8e9ad1f50.jpg`（白底）、`doc/refs/c5a03d47b7e190f6d1767d055d9157d0.jpg`（沉浸）

**布局**
- 顶栏：返回 + `16/1920` 页码 + 仅「信息(i)」（显示拍摄时间/设备/焦距/GPS/尺寸/大小）；AI/投屏不做
- 底栏：仅「删除」+「更多」（更多含：移动到目录 / 查看详情 / 下载原图）；分享/收藏/编辑后置
- 页码分母 = 当前筛选集合内总数

**双模式**
- 白底工具栏 ↔ 黑底沉浸：点照片切换；左右滑翻页两种模式下都生效；视频共用同一套

**缩放手势**
- 双指放大 → 触发原图加载；顶部细条「正在加载原图…」，到位自动消失，失败变「原图加载失败·点击重试」
- 双指缩小到小于适应屏幕、松手 → 退出查看器，回到来源页（照片页或文件页），自动滚动到**当前这张**并短暂高亮
- 放大后：单指拖动平移；双击在「适应屏幕」↔「放大态」切换
- 白底/黑底两种模式都支持上述手势

**原图说明**
- JPG/PNG → 原始文件；HEIC/HEIF/CR2 → **按需生成的全尺寸派生 JPG**（严格保持原图像素，HEIC/HEIF 经 libheif 有损转码；原件永不直接喂浏览器）
- 查看器置顶原图状态横条：未加载原图档时显示「放大查看原图」；加载中显示「正在加载原图…」；JPG/PNG 原图已显示时隐藏；HEIC/HEIF/CR2 派生图已显示时显示「由于格式(实际扩展名)原因无法直接加载原图」。仅当前项显示，视频/编辑态隐藏，沉浸模式保留
- 视频：`<video>` 直出 + HTTP Range 按需取，**不转码**

### 4.4 上传

- 网页手动上传，**不做同步客户端**（第一版）
- 上传页选目标目录：列出全部目录、默认选中「未整理」、支持当场新建目录；本次上传全进选中目录
- 大文件分片上传 + 断点续传
- 内容 hash 查重 → 提示「疑似重复」，由用户决定跳过/保留，**不静默去重**
- 分享：不做原生分享按钮（Web Share API 强制 HTTPS，局域网 http 用不了）；「更多」里放「下载原图」，下载后从手机相册发微信/QQ

### 4.5 整理操作

- **移动** = 真 mv，保留原文件名，连同同名 sidecar（`.xmp`/`.picasa.ini`）一起搬
- **重名**：移动前预扫，集中列清单，三选一（跳过 / 加后缀重命名 / 覆盖需二次确认），默认高亮「跳过」
- **重命名** = 同目录内改 basename，与移动相互独立；规则、交互与数据联动见 §5.8
- **删除** = mv 到隐藏回收站目录，UI 有回收站可恢复或彻底清空；不做直接物理删除

### 4.6 存量导入与索引

- 存量 293GiB / 25k 文件**全量建索引**，只索引不搬文件
- 非媒体文件（doc/xmp/ini）不进媒体库，但文件视图照常显示
- 首次索引：后台任务队列 + 设置页进度（已索引 X/25k、已生成缩略图 Y），支持中断续跑
- 优先级：缩略图优先（保证能浏览）→ CR2 转码低优先级慢慢跑

### 4.7 数据库预留（为地图/人物视图）

- 资产主表：路径、hash、EXIF 拍摄时间、mtime、尺寸、类型
- EXIF 全量 JSON 元数据表：原始 EXIF 全量存入，地图视图以后直接读 GPS 字段，不改表结构
- 未来按视图加表（person/face 关联表等），**不动核心结构**

---

## 5. 数据模型草案

> 基于 D1/D3/D4/D7 的方向性草案，字段可随实现调整，但核心结构（FS 真相 + EXIF 全量 JSON + 未来加表）不变。

- `assets`：id, path(唯一), sha256, exif_taken_at, mtime, width, height, media_type, size_bytes, indexed_at
- `asset_metadata`：asset_id, exif_json（原始 EXIF 全量）
- `tasks`：id, type(thumbnail/cr2_transcode/index), target_path, status, progress, error
- 派生文件与回收站不走 DB 主表，靠目录约定 + 路径规则识别

---

## 6. 参考图索引

| 文件 | 用途 |
|---|---|
| `doc/refs/c12e652b16782c96afba2ca31f70463a.jpg` | 时间线主界面（按日期分组，照片/相册/发现 tab） |
| `doc/refs/fa01c0712ed033989debad8d7d5e3803.jpg` | 文件视图（目录树 + 存储占用） |
| `doc/refs/49632593a38f89572063ead8e9ad1f50.jpg` | 大图查看器白底模式（页码 + 顶栏 + 底栏） |
| `doc/refs/c5a03d47b7e190f6d1767d055d9157d0.jpg` | 大图查看器黑底沉浸模式（UI 隐藏） |

---

## 7. 第一版非目标（明确不做）

- 用户/登录/权限/多用户隔离
- 同步客户端（手机 App 自动备份）
- 原生分享（Web Share API）、收藏、编辑、AI 修图、投屏
- 地图视图、人物视图（DB 预留即可，UI 后置）
- 视频转码（HLS 多档）
- 静默去重、物理删除

---

## 8. 验收要点（可逐条核对）

1. 手机 + PC 浏览器访问局域网地址，时间线按日期分组，体验对齐图 1
2. 「全部 ▼」切 36 个顶层大类，翻页不跨界
3. 文件视图能看到全部文件（含 doc/xmp/ini），多选照片可移动到目录
4. 移动后 sidecar 一并搬走；重名场景弹出集中清单三选一
5. 删除进隐藏回收站，UI 可恢复
6. 上传页选目录（默认未整理、可新建）；大文件断点续传；重复文件提示
7. 大图：双模式切换、左右滑、双指缩放/平移/双击、页码当前集合内、返回定位到当前图并高亮
8. 原图加载有顶部提示条，失败可重试
9. 视频直出可播；CR2/HEIC/HEIF 显示按需生成的全尺寸派生 JPG，原件不动；查看器原图状态横条四态正确
10. 外部用映射盘改动文件后，刷新页面索引能跟上（inotify + 启动全量兜底）
11. 首次索引后台队列有进度页、可中断续跑
12. 派生文件不进入照片树，无 inotify 循环

---

## 9. 部署方式（Docker Compose，2026-12-06 补充）

**单容器**，Go 后端 + 前端 dist + dcraw + heif-convert + ffmpeg 全打进镜像（含 HEIC/视频解码依赖），SQLite 索引随 `data/` 持久化。

### 显眼挂载目录（项目根）

```
tutupic/
├── docker-compose.yml        # 所有挂载集中声明
├── Dockerfile
├── config/
│   ├── config.json           # 生效配置（.gitignore 忽略）
│   └── config.example.json   # 模板
├── data/
│   ├── tutupic.db*           # 索引库（WAL 三件套）
│   ├── cache/                # 缩略图派生缓存
│   └── trash/                # 回收站
├── backend/  frontend/  doc/  scripts/
└── .gitignore
```

- `config/config.json` → 容器 `/app/config.json`（只读）
- `data/` → 容器 `/data`（db/cache/trash 全在此，单目录备份即可）
- `/home/jiaoshou/FILE/photos` → 容器 `/data/photos`（**rw**，移动/删除/上传要写真目录）
- 容器内全用 `/data/*` 规范路径，宿主机绝对路径只出现在 compose 一处

### 关键决策

- **dcraw 进镜像**：Debian 运行阶段 `apt-get install dcraw`，CR2 转码不依赖宿主机
- **存量数据已迁移**（保住 22828 资产 / 6331 缩略图，未重扫）：停裸机 → SQLite checkpoint 合并 WAL → 搬 db 到 `data/` → rsync 1016MB 缓存到 `data/cache/`
- **端口 1025**（1024 被 tutudu 占用）；裸机服务已停，Docker 独占
- **inotify 在 bind mount 下生效**，但按既有设计要等启动全量扫描完成后才开始监听

### 运维命令

```bash
cd ~/services/tutupic
bash scripts/deploy.sh              # 构建 + 启动 + 健康检查
bash scripts/deploy.sh --rebuild-index  # 删库全量重建（慎用）
docker compose logs -f tutupic      # 日志
docker compose restart tutupic      # 改 config.json 后重启生效
```

### .gitignore 忽略

`data/` 下 db 与缓存、`config/config.json`、构建产物（`backend/tutupic-server`、`frontend/dist/`、`node_modules/`）、日志与进程临时文件。目录结构用 `.gitkeep` 保留。

---

## 10. 体验修复（2026-12-06 补充，含测试）

| # | 问题 | 修复 |
|---|---|---|
| E1 | 时间线「加载更多」按钮 | 去掉按钮，IntersectionObserver 滚动到底自动加载；按滚动位置裁剪渲染窗口，视口外 DOM 卸载（数据数组保留），DOM 恒定几百个 |
| E2 | 滑动切图不跟手 | 三图轨道并排，当前图跟随手指位移、左右邻图并排预览，松手按位移阈值切换；边界 clamp 不循环 |
| E3 | 点返回/更多误入沉浸 | touch 监听从 `.viewer` 移到图片 `.stage`，按钮点击不再被判为单击 |
| E4 | 手机返回手势直接退站 | 原生 History API 把 tab/分类/目录/查看器/面板写进 URL query；返回逐层退出（查看器→面板→主界面→回退上一页），刷新可恢复；不引 vue-router |
| E5 | 切相册/目录缩略图慢 | 切分类/目录时把首屏可见批次（≤60 张）通过 `POST /api/tasks/promote` 顶到最高优先级（幂等、跳过 running）；worker 收到插队信号用 goroutine + 通道打断当前生成，立即切高优先级（当前任务后台跑完、缓存不浪费） |

**测试**：前端 Vitest（`src/logic.test.ts` 20 例：滑动判定/单击/日期分组/URL 状态往返/渲染窗口）、后端 go test（`internal/db/db_test.go` 6 例：入队去重/优先级出队/插队幂等/跨分批/跳过 running）。全部通过。

---

## 11. 二次回归修复（2026-12-07，TDD：先 FAIL 后 PASS）

对第 10 节 E1/E2/E5 的回归与体验补强。每项先写测试复现、确认 FAIL，再修复至 PASS。

| # | 现象 | 根因 | 修复 |
|---|---|---|---|
| E6 | 部分图片点进去全空白（如 `DSCF0091.jpg`，位于时间线 index=3） | `Viewer.vue` 三图轨道位移写成 `translateX(-idx*100%)`；轨道只有 prev/current/next 三张，idx=3 时偏移到 `-300%` 越过轨道末尾 → 空白。只有 idx=1 恰好正确 | 轨道基准偏移恒为 `-100%`（current 永远在中间那张），手指位移叠加其上；抽成纯函数 `trackTransform(idx,dragX,dragging)`，与 idx 解耦 |
| E7 | 首页看到部分图片后，继续滚动再无新内容加载 | ①`load()` 无论 reset 与否都把 `scrollTop` 归零，增量加载后跳回顶部；②JS 窗口裁剪（ROW_H=120 按「项」当「行」算）只渲染约 23 项，容器高度不足以让哨兵再次进入视口 | 去掉 JS 窗口裁剪，全部已加载项入 DOM、靠图片 `loading=lazy` 控制成本；`loadScrollTop(reset,cur)` 仅在 reset 时回顶；`canLoadMore()` 守卫。滚动宿主 `.main` + IntersectionObserver 哨兵自动续页 |
| E8 | 切「全部」→「2015」缩略图插队看不到生效 | 后端 promote 链路实测正常（对照实验：promoted 组先出图、control 组为 0）；真实原因是 `load()` 的 `if(loading) return` 守卫把加载中的分类切换直接吞掉，导致切到 2015 后没有重新取数、也没有发起 promote | `shouldQueueReload(loading,reset)`：加载中遇到 reset（切分类/目录）就置 `pendingReload`，本次结束后 `queueMicrotask` 立即重载；增量的 loadMore 不排队 |
| E9 | 触底后希望能再拖出一条「已到底」分割条 | 新增需求 | `.main` 触底（`isAtBottom`）后继续上拖，`overscrollReveal()` 算出 0..72px 露出高度，渲染带「已到底 · 共 N 张」文字的分割条；松手回弹。触屏 + 鼠标拖拽均支持，拖动中禁用过渡以跟手 |

**测试**：`frontend/src/logic.test.ts` 由 20 例增至 34 例，新增 `trackTransform`（任意 idx 基准恒 `-100%`、DSCF0091 的 idx=3 用例）、`loadScrollTop`、`shouldQueueReload`、`canLoadMore`、`overscrollReveal`、`isAtBottom`。**修复前先确认 FAIL（4 例红），修复后 34 例全绿；`npm run build` 通过；后端 `go test ./...` 通过。** 已重新构建镜像并部署，`http://192.168.2.6:1025` 健康检查正常。

## 12. 体验修复 E10：目录名含 + 的图片缩略图 404

**现象**：2015 相册中 `microMsg.1465316505947.jpg` 及同目录若干图片始终无缩略图（占位文字）。这些图片都在「2015.09 104寝室+读研生活」目录下——共同点是**路径含 `+`**。

**根因**：后端拼 `thumb_url`/`preview_url` 时 `urlQuery()` 只把空格替换成 `%20`，`+` 原样输出。query string 解析规则中 `+` 解码为空格，于是服务端拿到的路径变成「104寝室 读研生活」（+ 丢失）→ DB 查不到、文件系统也找不到 → 404。且该 404 发生在按需生成之后：生成器只写 `thumb_sizes` 配置的档位（320/1024），请求的档位文件依然不存在，最终 `c.File` 打出 404。

**修复**：`urlQuery` 改用 `url.QueryEscape` 完整编码（+ → %2B，往返无损）。前端 `encodeURIComponent` 本就正确，未改。

**测试**（backend/internal/api/api_test.go，先 FAIL 后 PASS）：
- `TestURLQueryRoundTrip`：空格/+/中文/&/=/% 等字符路径经 urlQuery 编码后必须被标准 query 解析还原为原路径（含用户实际目录名用例）。
- `TestAssetURLsUseProperQueryEncoding`：thumb_url/preview_url 编码结果解析后 + 字符语义不丢失。

**验证**：目标图片 thumb/preview 均 200；「2015.09 104寝室+读研生活」目录下 44 个缩略图/预览 URL 全部可请求。

## 13. 体验修复 E11：scanner 尺寸提取，width/height 落库

**现象**：全库 assets 表 width/height 全为 0——BuildAsset 里只有一行死代码存根（`x.Get(exif.ImageWidth); _ = w`），尺寸从未真正提取。

**修复**（backend/internal/scanner/scanner.go，按格式分级兜底）：
- 视频：跳过（Go 无解码器，交由前端播放器自适应）。
- jpg/png：`image.DecodeConfig` 只读文件头（每张几十字节，全量扫描近零成本）。
- CR2：Go 无解码器且 goexif 解不开其 TIFF 头 → `dcraw -i -v` 快速识别（只读元数据不解码像素），解析 "Image size:" 行。
- HEIC/HEIF：goexif 和 image 包都无法解析 → 自实现 ISOBMFF 盒解析，遍历 meta→iprp→ipco→ispe 属性盒取宽高。
- 兜底失败（无法识别的格式）：回退 EXIF PixelXDimension/PixelYDimension，仍失败则保持 0。

**测试**（backend/internal/scanner/scanner_test.go，先 FAIL 后 PASS）：
- TestBuildAssetExtractsDimensions：jpeg 无 EXIF / 竖图（文件名含空格+号）/ png 三例。
- TestBuildAssetVideoDimensionsAreZero：视频不解析不报错。
- TestParseDcrawDims：dcraw -i -v 输出解析（含无 Image size 行的负例）。
- TestParseHeicDims：手工构造 ISOBMFF 字节流（ftyp/meta/iprp/ipco/ispe/mdat）。
- TestBuildAssetUnsupportedFormatNoError：假 heic 数据不报错。

**存量回填**：UpsertAsset 的 ON CONFLICT 会以新值覆盖 width/height，启动全量扫描自动回填。已在真实 HEIC 文件上验证解析（1080×1920、512×512）。CR2 实测落库正确（如 Canon 6D → 5496×3670）。

**已知限制**：视频 width/height 保持 0（如需可后续接入 ffprobe）。

## 14. 体验修复 E12：翻页吸附动画（相邻图平移到主图位，不再闪现）

**现象**：三图轨道跟手滑动正常，但松手翻页时，相邻的下一张/上一张**瞬间闪现**为当前图，缺少「从手指当前位置平移到主图位」的过渡。

**根因**：onTouchEnd 判定 swipe 后直接调用 go() 改 idx + dragX=0。三图轨道内容瞬间重排，基准恒为 -100%，目标图直接出现在正中——没有中间动画帧。

**修复**（两阶段提交）：
1. 阶段一（动画）：idx 不变，仅把 dragX 从手指位置动画到 ±stageW（settleSwipe 计算），transition 0.25s，让相邻图平滑滑到主图位。
2. 阶段二（提交）：动画结束后关闭过渡（dragging=true），同一帧内 idx += commitDelta 且 dragX=0。由于动画末端与提交后显示的是同一张图、位置相同，肉眼无跳变；下一帧恢复过渡供后续手势使用。
3. 边界处理：动画中途新触摸先立即提交落地；首尾越界只回弹不提交；定时器 260ms 对齐 0.25s 过渡。

**纯函数**（frontend/src/logic.ts）：settleSwipe(swipe, idx, listLen, stageW) 返回 {targetDragX, commitDelta}；centerSlideIndex(idx, dragX, stageW) 计算主图位显示第几张。

**测试**（frontend/src/logic.test.ts，6 例先 FAIL 后 PASS）：下一张/上一张吸附目标、不切图、首尾边界、**视觉连续性核心断言**（动画末端居中图 == 提交后居中图）、超一屏位移整页计算。40 例全绿，build 通过。

### E12 补充：提交复位二次跳变

**现象**：E12 修复后，相邻图能平移到主图位，但到位后又反向滑一次（重复跳变）。

**根因**：commitSettle 里用 nextTick 从「关过渡复位」恢复过渡。nextTick 是 microtask、同一渲染帧内执行，浏览器尚未 paint「transition:none + transform:0」这一帧，就把 dragging=true/false 两次变更合并 → 最终以 0.25s 播放了 dragX 从 ±stageW 回 0 的复位动画。

**修复**：新增 committing 状态，复位帧强制 transition=none；用双 requestAnimationFrame（COMMIT_FREEZE_FRAMES=2）确保浏览器 paint 至少一帧无过渡状态后才恢复过渡。trackTransform 增加 committing 参数，transition 由纯函数 trackTransition(dragging, committing) 决定。

**测试**：logic.test.ts 新增 2 例（trackTransition 三种组合断言 + COMMIT_FREEZE_FRAMES>=2），先 FAIL 后 PASS；42 例全绿。

## 13. 体验修复 E13：HEIC/HEIF 支持与通用原图状态横条

**现象**：HEIC/HEIF 已纳入扫描且尺寸可解析，但缩略图走 Go `image.Decode`（无 HEIC 解码器）必然失败；原图直出 HEIC 在 Chrome/Edge 无法解码；HEIC 的 EXIF 嵌在 ISOBMFF 中，goexif 读不到，导致 taken_at 回退 mtime。

**修复**：
- 镜像安装 `libheif-examples`（Debian bookworm 包名，提供 `heif-convert`；`libheif-tools` 是较新发行版的包名），缩略图对 HEIC/HEIF 走 `heif-convert` 高质量 JPEG 解码。
- CR2/HEIC/HEIF 的 `/api/original` 改为按需生成**全尺寸派生 JPG**（严格保持原图像素，quality=90），复用现有指纹缓存；普通 320/1024 缩略图仍由 worker 预生成，全尺寸图仅缓存 miss 时生成。
- HEIC/HEIF 扫描时用镜像自带的 `exiftool -j -a -G1` 回填完整 `exif_json`（保留 group 前缀）与 `taken_at`；时间回退链为 DateTimeOriginal → CreateDate → mtime。
- 查看器新增通用置顶横条：未加载原图档 →「放大查看原图」；加载中 →「正在加载原图…」；原始文件已显示 → 隐藏；派生图已显示 →「由于格式(HEIC/HEIF/CR2)原因无法直接加载原图」。仅 current 显示，视频/编辑态隐藏，沉浸模式保留。
- HEIC 编辑旋转与「下载原图」按钮本次不做。

**测试**：后端新增 HEIC 路径识别、全尺寸派生缓存、exiftool JSON/回退链、original 分派测试；前端新增横条四态纯函数与组件测试。先 FAIL 后 PASS：`go test ./...` 全绿，前端 169 例全绿，`npm run build` 通过。真实 HEIC 样本回归与部署结果见部署记录。

**部署记录（2026-12-20）**：
- 已部署到 `192.168.2.6:1025`，健康检查通过；容器内 `heif-convert` 与 `exiftool` 均就位。
- 真实 HEIC 样本 `2024/2024羽羽/IMG_20240913_101503.HEIC`（主图 3072×4096）：`/api/thumb` 320 档返回 240×320 JPEG，1024 档返回 768×1024 JPEG；`/api/original` 返回 3072×4096 全尺寸 JPEG。
- 真实 CR2 样本 `未整理/新建文件夹/IMG_8679.CR2`：`/api/original` 返回 5496×3670 全尺寸 JPEG。
- 全尺寸缓存命中约 7ms；普通缩略图重新生成不会清理 `_-1.jpg` 全尺寸缓存。
- HEIC 的 `ispe` 可能先命中内嵌缩略图（实测 512×512），已修复为优先采用 exiftool 的主图 `ImageWidth/ImageHeight`，`ispe` 仅作兜底。
- 目标 HEIC 真实 `BuildAsset + UpsertAsset` 回填验证：`taken_at=2024-09-13 10:15:04 UTC`，主图 3072×4096，`exif_json` 131 个字段；`ExifIFD:DateTimeOriginal` / `IFD0:Make` 等 group 前缀保留，`SourceFile` 已剔除。
