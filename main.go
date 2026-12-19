package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"daohang/config"
	"daohang/handler"
	"daohang/store"
	"daohang/view"
)

//go:embed all:view/templates
var tmplFS embed.FS

//go:embed all:static
var staticFS embed.FS

func main() {
	cfg := config.Load()

	// 统一网关前缀与 socket 路径。未设置时保持原有根路径访问行为，
	// 因此 Docker / systemd / 手动启动方式完全不受影响。
	gatewayPrefix := strings.TrimRight(os.Getenv("GATEWAY_PREFIX"), "/")
	gatewaySocket := os.Getenv("GATEWAY_SOCKET")

	db, err := store.OpenSQLite(cfg.DBPath)
	if err != nil {
		slog.Error("数据库初始化失败", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	// 读取后台访问路径前缀（默认 "admin"，可在后台设置自定义）
	adminPath := "admin"
	if v, err := db.GetSetting(context.Background(), "admin_path"); err == nil && v != "" {
		adminPath = v
	}
	handler.SetAdminBase(adminPath)

	// 注册进程自重启回调：后台路径修改后自动重启生效
	handler.SetRestartHook(restartProcess)

	// DEV=1 时从磁盘读取模板与静态资源，便于开发期热更新
	dev := os.Getenv("DEV") == "1"

	var tmplRoot fs.FS
	if dev {
		tmplRoot = os.DirFS("view/templates")
	} else {
		if tmplRoot, err = fs.Sub(tmplFS, "view/templates"); err != nil {
			slog.Error("模板目录解析失败", "error", err)
			os.Exit(1)
		}
	}

	renderer, err := view.New(tmplRoot)
	if err != nil {
		slog.Error("模板解析失败", "error", err)
		os.Exit(1)
	}
	// 注入站点数据提供者，让所有页面统一携带自定义 favicon 与站点名
	renderer.SetSiteData(func() (string, string) {
		return handler.SitePageData(context.Background(), db)
	})

	e := echo.New()
	e.Renderer = renderer
	e.HTTPErrorHandler = errorHandler(renderer, db)

	// Echo v5 的路由匹配发生在 Use 中间件之前，前缀剥离必须放在 Pre 中。
	// 同一个 Pre 中间件还会包装响应写入器，在 Location 写出前补上网关前缀。
	// 端口直连请求不带前缀，两项均为空操作。
	e.Pre(gatewayBaseMiddleware(gatewayPrefix))
	e.Use(middleware.RequestLogger())
	e.Use(middleware.Recover())
	e.Use(middleware.Gzip())
	e.Use(securityHeaders)

	// 静态资源
	var staticRoot fs.FS
	if dev {
		staticRoot = os.DirFS("static")
	} else {
		staticRoot = echo.MustSubFS(staticFS, "static")
	}
	// 静态资源带 1 天强缓存，用内容哈希做版本号拼到 URL 后，改动后可立即失效。
	renderer.SetAssetVersion(staticAssetVersion(staticRoot))
	e.StaticFS("/static", staticRoot, cacheControl)

	// 前台
	site := handler.NewSite(cfg, db)
	e.GET("/", site.Index)

	// 后台访问路径前缀（可自定义，默认 /admin）
	adminBase := handler.AdminBase()

	// setup / login / logout 三个路由必须注册在鉴权中间件之外，否则会重定向死循环
	auth := handler.NewAuth(cfg, db)
	e.GET(adminBase+"/setup", auth.SetupPage)
	e.POST(adminBase+"/setup", auth.Setup)
	e.GET(adminBase+"/login", auth.LoginPage)
	e.POST(adminBase+"/login", auth.Login)
	e.POST(adminBase+"/logout", auth.Logout)

	// 背景图上传目录（与数据库同目录下的 uploads）
	uploadRoot := filepath.Join(filepath.Dir(cfg.DBPath), "uploads")
	e.Static("/uploads", uploadRoot)

	// 后台（整体鉴权）
	adminH := handler.NewAdmin(db)
	settingsH := handler.NewSettings(cfg, db, uploadRoot)
	admin := e.Group(adminBase)
	admin.Use(auth.RequireAuth())
	admin.Use(auth.RequireCSRF())
	admin.GET("", adminH.Dashboard)
	admin.GET("/icons", adminH.IconsPage)
	admin.POST("/categories", adminH.CreateCategory)
	admin.POST("/categories/quick", adminH.QuickCreateCategory)
	admin.POST("/categories/:id", adminH.UpdateCategory)
	admin.POST("/categories/:id/delete", adminH.DeleteCategory)
	admin.POST("/links", adminH.CreateLink)
	admin.POST("/links/quick", adminH.QuickCreateLink)
	admin.POST("/links/quick/:id", adminH.QuickUpdateLink)
	admin.POST("/links/:id", adminH.UpdateLink)
	admin.POST("/links/:id/delete", adminH.DeleteLink)
	admin.POST("/links/delete", adminH.DeleteLinks)
	admin.GET("/password", settingsH.PasswordPage)
	admin.POST("/password", settingsH.ChangePassword)
	admin.GET("/loginlogs", settingsH.LoginLogsPage)
	admin.POST("/loginlogs/clear", settingsH.ClearLoginLogs)
	admin.GET("/backgrounds", settingsH.BackgroundsPage)
	admin.POST("/backgrounds", settingsH.UploadBackground)
	admin.POST("/backgrounds/:id/activate", settingsH.SwitchBackground)
	admin.POST("/backgrounds/:id/delete", settingsH.RemoveBackground)
	admin.POST("/backgrounds/toggle", settingsH.ToggleBackground)
	admin.GET("/display", settingsH.DisplayPage)
	admin.POST("/display", settingsH.SaveDisplay)
	admin.POST("/display/logo", settingsH.UploadLogo)
	admin.POST("/display/logo/clear", settingsH.ClearLogo)
	admin.POST("/display/favicon", settingsH.UploadFavicon)
	admin.POST("/display/favicon/clear", settingsH.ClearFavicon)

	aboutH := handler.NewAbout(db, handler.AboutInfo{
		Version:       appVersion(),
		Addr:          cfg.Addr,
		DBPath:        cfg.DBPath,
		SessionDays:   int(cfg.SessionTTL.Hours() / 24),
		Dev:           dev,
		GatewayPrefix: gatewayPrefix,
		GatewaySocket: gatewaySocket,
	})
	admin.GET("/about", aboutH.AboutPage)

	importH := handler.NewImport(db)
	admin.GET("/import", importH.ImportPage)
	admin.POST("/import", importH.UploadImport)
	admin.POST("/import/save", importH.SaveImport)

	backupH := handler.NewBackup(db)
	admin.GET("/backup", backupH.BackupPage)
	admin.GET("/backup/export", backupH.Export)
	admin.POST("/backup/import", backupH.Import)

	// 启动并等待中断信号，收到后优雅关闭
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 未创建管理员时给出明确的引导入口
	if inited, err := db.IsInitialized(context.Background()); err == nil && !inited {
		slog.Info("首次使用：请访问 " + adminBase + "/setup 创建管理员账号")
	}

	// 启动日志里的站点名取后台设置，未设置时用默认名称
	siteName := "Sr网址导航"
	if v, err := db.GetSetting(context.Background(), "site_name"); err == nil && v != "" {
		siteName = v
	}

	slog.Info(siteName+" 已启动",
		"addr", cfg.Addr,
		"db", cfg.DBPath,
		"dev", dev,
		"session_days", int(cfg.SessionTTL.Hours()/24),
	)

	servers := make([]*http.Server, 0, 2)

	// 统一网关入口：与 TCP 端口共用同一个 echo.Handler，业务逻辑完全一致。
	if gatewaySocket != "" {
		if err := os.Remove(gatewaySocket); err != nil && !os.IsNotExist(err) {
			slog.Error("无法清理旧网关 socket", "error", err, "socket", gatewaySocket)
			os.Exit(1)
		}
		ln, err := net.Listen("unix", gatewaySocket)
		if err != nil {
			slog.Error("网关 socket 监听失败", "error", err, "socket", gatewaySocket)
			os.Exit(1)
		}
		if err := os.Chmod(gatewaySocket, 0666); err != nil {
			slog.Warn("网关 socket 权限设置失败", "error", err)
		}
		gwServer := &http.Server{Handler: e}
		servers = append(servers, gwServer)
		go func() {
			if err := gwServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Error("网关服务异常退出", "error", err)
			}
		}()
		slog.Info("统一网关已监听", "socket", gatewaySocket, "prefix", gatewayPrefix)
	}

	// 端口直连入口：未设置 GATEWAY_SOCKET 时仍是原来的单 TCP 服务。
	// 用 tcp4 显式建监听器：ListenAndServe 内部走 "tcp"，在双栈系统上会同时
	// 绑定 IPv4(0.0.0.0) 与 IPv6([::])；"tcp4" 保证任何部署方式都只监听 IPv4。
	tcpLn, err := net.Listen("tcp4", cfg.Addr)
	if err != nil {
		slog.Error("TCP 端口监听失败（仅监听 IPv4）", "error", err, "addr", cfg.Addr)
		os.Exit(1)
	}
	tcpServer := &http.Server{Handler: e}
	servers = append(servers, tcpServer)
	go func() {
		if err := tcpServer.Serve(tcpLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("服务异常退出", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range servers {
		_ = srv.Shutdown(shutdownCtx)
	}
	if gatewaySocket != "" {
		_ = os.Remove(gatewaySocket)
	}
	slog.Info("服务已停止")
}

// errorHandler 统一渲染错误页面。
func errorHandler(r *view.Renderer, db store.Store) echo.HTTPErrorHandler {
	return func(c *echo.Context, err error) {
		code := http.StatusInternalServerError
		msg := "服务器开小差了，请稍后再试"

		// 优先通过 HTTPStatusCoder 接口提取状态码，兼容 Echo v5 的 *HTTPError
		// 与私有 *httpError（如路由未匹配的 ErrNotFound），避免 404 被误判成 500。
		if sc := echo.StatusCode(err); sc != 0 {
			code = sc
		}
		var he *echo.HTTPError
		if errors.As(err, &he) && he.Message != "" {
			msg = he.Message
		}

		if code >= 500 {
			c.Logger().Error("请求处理失败", "error", err, "path", c.Request().URL.Path)
		}

		// 响应已提交则无法再渲染页面。
		// v5 中 c.Response() 返回 http.ResponseWriter，需解包为 *echo.Response 才能读取提交状态
		if resp, uerr := echo.UnwrapResponse(c.Response()); uerr == nil && resp.Committed {
			return
		}

		// 显式写入状态码，避免错误被渲染成 200 导致客户端误判
		if resp, uerr := echo.UnwrapResponse(c.Response()); uerr == nil {
			resp.Status = code
		}

		// 注入站点级数据（favicon、站点名），让错误页也能展示自定义图标与标题
		favicon, siteName := handler.SitePageData(c.Request().Context(), db)

		data := map[string]any{
			"Code":     code,
			"Message":  msg,
			"Favicon":  favicon,
			"SiteName": siteName,
		}
		if renderErr := r.Render(c, c.Response(), "error.html", data); renderErr != nil {
			_ = c.String(code, msg)
		}
	}
}

// cacheControl 为静态资源设置缓存头。
func cacheControl(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		c.Response().Header().Set("Cache-Control", "public, max-age=86400")
		return next(c)
	}
}

// securityHeaders 为所有响应补充基础安全头。
// 未启用 CSP：页面里有内联脚本和 style 属性，启用后需要放行内联，收益有限。
func securityHeaders(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		h := c.Response().Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		return next(c)
	}
}

// staticAssetVersion 计算前台/后台入口静态资源的内容哈希，作为缓存失效版本号。
// 只取入口 CSS/JS，避免遍历整个 static 目录（字体等大文件无意义）。
func staticAssetVersion(fsys fs.FS) string {
	h := sha256.New()
	for _, name := range []string{
		"theme.css", "admin.css", "app.js", "admin.js", "icons.js",
		"fontawesome/css/all.min.css", "icon-catalog.json",
	} {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			continue
		}
		_, _ = h.Write([]byte(name))
		_, _ = h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil))[:10]
}

// gatewayBaseMiddleware 识别统一网关前缀并把它从路由路径中剥离。
// 网关转发时保留 /app/xxx 前缀，而本项目路由注册在根路径；端口直连请求
// 不带前缀，此处为空操作。base 存入 Context 供模板与跳转使用。
func gatewayBaseMiddleware(prefix string) func(next echo.HandlerFunc) echo.HandlerFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			base := ""
			p := c.Request().URL.Path
			if prefix != "" && (p == prefix || strings.HasPrefix(p, prefix+"/")) {
				base = prefix
				if p == prefix {
					c.Request().URL.Path = "/"
				} else {
					c.Request().URL.Path = strings.TrimPrefix(p, prefix)
				}
				c.Request().URL.RawPath = ""
				c.Request().RequestURI = c.Request().URL.RequestURI()
			}
			c.Set("publicBase", base)
			if base != "" {
				c.SetResponse(&prefixRedirectWriter{ResponseWriter: c.Response(), base: base})
			}
			return next(c)
		}
	}
}

// prefixRedirectWriter 在响应头真正写出前给 Location 补上网关前缀。
// Echo 的 c.Redirect 会立即调用 WriteHeader，后置中间件来不及修改。
type prefixRedirectWriter struct {
	http.ResponseWriter
	base string
	done bool
}

func (w *prefixRedirectWriter) WriteHeader(code int) {
	if !w.done {
		w.done = true
		loc := w.Header().Get("Location")
		if loc != "" && strings.HasPrefix(loc, "/") && loc != w.base &&
			!strings.HasPrefix(loc, w.base+"/") {
			w.Header().Set("Location", w.base+loc)
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

// Unwrap 让 echo.UnwrapResponse 能取回底层 *echo.Response。
func (w *prefixRedirectWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// restartProcess 自重启：重新拉起自身进程并退出当前进程。
//
// 用于后台路径修改后自动生效。以相同的工作目录、环境变量与参数重新启动
// 同一个可执行文件，之后优雅退出当前进程，由新进程接管端口。
//
// 注意：Windows 下使用 exec.Command 启动新进程（旧进程退出后新进程独立运行）；
// Linux 下同样走 exec.Command，兼容 systemd 与手动启动两种方式。
func restartProcess() {
	exe, err := os.Executable()
	if err != nil {
		slog.Error("重启失败：无法定位可执行文件", "error", err)
		return
	}

	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	cmd.Env = os.Environ()
	// 独立于父进程，避免父进程退出时被一并终止（Windows 关键）
	cmd.SysProcAttr = restartSysProcAttr()

	slog.Info("正在重启服务以应用新配置...", "exe", exe)
	if err := cmd.Start(); err != nil {
		slog.Error("重启失败：无法启动新进程", "error", err)
		return
	}

	// 新进程已启动，优雅退出当前进程。
	// 直接 os.Exit(0) 跳过 defer 清理，因为新进程会重新初始化。
	os.Exit(0)
}
