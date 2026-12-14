package handler

import (
	"fmt"
	"net/http"
	"runtime"
	"time"

	"github.com/labstack/echo/v5"

	"daohang/store"
)

// AboutInfo 汇总「关于系统」页要展示的部署信息，由 main 在启动时注入。
//
// 这些值都属于进程启动时确定的静态信息（改端口、改路径都要重启才生效），
// 因此构造一次即可，不必每个请求重新采集。
type AboutInfo struct {
	Version       string // 程序版本号，来自 packaging/fnos/version.txt
	Addr          string // 监听地址（ADDR）
	DBPath        string // SQLite 数据库文件路径（DB_PATH）
	SessionDays   int    // 登录有效期（天）
	Dev           bool   // 是否为 DEV=1 开发模式
	GatewayPrefix string // 统一网关前缀（未部署网关时为空）
	GatewaySocket string // 统一网关 socket 路径（未部署网关时为空）
}

// AboutHandler 渲染后台「关于系统」页面。
type AboutHandler struct {
	store   store.Store
	info    AboutInfo
	started time.Time
}

// NewAbout 创建关于页处理器，同时记录进程启动时间用于计算已运行时长。
func NewAbout(s store.Store, info AboutInfo) *AboutHandler {
	return &AboutHandler{store: s, info: info, started: time.Now()}
}

// AboutPage 展示系统简介、版本号与当前运行环境。
//
// 页面只读，没有任何写操作，因此不注册 POST 路由，也不需要 CSRF token。
// 展示的数据库路径、后台路径等信息仅对已登录管理员可见。
func (h *AboutHandler) AboutPage(c *echo.Context) error {
	catCount, linkCount, err := h.store.Count(c.Request().Context())
	if err != nil {
		return err
	}

	mode := "生产模式（模板与静态资源已编入可执行文件）"
	if h.info.Dev {
		mode = "开发模式（DEV=1，模板与静态资源从磁盘读取）"
	}

	gateway := "未启用（直接监听 TCP 端口）"
	if h.info.GatewaySocket != "" {
		gateway = "socket " + h.info.GatewaySocket
		if h.info.GatewayPrefix != "" {
			gateway += "，前缀 " + h.info.GatewayPrefix
		}
	}

	version := h.info.Version
	if version == "" {
		version = "unknown"
	}

	return c.Render(http.StatusOK, "admin_about.html", map[string]any{
		"Title":        "关于系统",
		"IsAdmin":      true,
		"CatCount":     catCount,
		"LinkCount":    linkCount,
		"SettingsOpen": true,
		"ActiveTab":    "about",
		"Version":      version,
		"Mode":         mode,
		"Addr":         h.info.Addr,
		"DBPath":       h.info.DBPath,
		"AdminPath":    AdminBase(),
		"Gateway":      gateway,
		"GoVersion":    runtime.Version(),
		"Platform":     runtime.GOOS + "/" + runtime.GOARCH,
		"StartedAt":    h.started.Format("2006-01-02 15:04:05"),
		"Uptime":       humanUptime(time.Since(h.started)),
		"SessionDays":  h.info.SessionDays,
	})
}

// humanUptime 把运行时长格式化成「3 天 4 小时」这类便于阅读的形式。
func humanUptime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d 分 %d 秒", int(d.Minutes()), int(d.Seconds())%60)
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时 %d 分", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%d 天 %d 小时", int(d.Hours())/24, int(d.Hours())%24)
	}
}
