package handler

import (
	"net/http"

	"github.com/labstack/echo/v5"

	"daohang/config"
	"daohang/model"
	"daohang/store"
)

// SiteHandler 处理前台页面。
type SiteHandler struct {
	cfg   *config.Config
	store store.Store
}

func NewSite(cfg *config.Config, s store.Store) *SiteHandler {
	return &SiteHandler{cfg: cfg, store: s}
}

// csrfForPage 给首页右键弹窗准备 CSRF token。
// 老会话可能只有 session Cookie 没有 CSRF Cookie；后台路由会自动补发，
// 但用户可能登录后就一直停留在首页，因此这里也补一份并把 token 写进模板数据。
func (h *SiteHandler) csrfForPage(c *echo.Context, loggedIn bool) string {
	if ck, err := c.Cookie(csrfCookieName); err == nil && ck.Value != "" {
		return ck.Value
	}
	if !loggedIn {
		return ""
	}
	token, err := newCSRFToken(h.cfg.SessionKey)
	if err != nil {
		return ""
	}
	c.SetCookie(&http.Cookie{
		Name:     csrfCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(h.cfg.SessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.cfg.Secure,
	})
	return token
}

// Index 渲染首页：查询分类与链接并按分类组装。
func (h *SiteHandler) Index(c *echo.Context) error {
	ctx := c.Request().Context()

	// 尚未创建管理员时，直接引导到初始化页面。
	// 此时前台必然是空的，展示空状态再让用户点按钮属于多余操作。
	inited, err := h.store.IsInitialized(ctx)
	if err != nil {
		return err
	}
	if !inited {
		return c.Redirect(http.StatusSeeOther, AdminURL("/setup"))
	}

	// 前台需要登录时：未登录则跳转到登录页，登录后回跳前台。
	requireLogin, err := h.store.GetSetting(ctx, settingRequireLogin)
	if err != nil {
		return err
	}
	loggedIn := verifyToken(readSessionCookie(c), h.cfg.SessionKey)
	if requireLogin == "1" && !loggedIn {
		return c.Redirect(http.StatusSeeOther, AdminURL("/login?next=/"))
	}

	csrfToken := h.csrfForPage(c, loggedIn)

	cats, err := h.store.ListCategories(ctx)
	if err != nil {
		return err
	}
	// visible 会原地过滤 cats 的底层数组，先复制一份给右键弹窗的“全部分类”使用。
	allCats := append([]model.Category(nil), cats...)
	links, err := h.store.ListLinks(ctx)
	if err != nil {
		return err
	}

	// 前台按分类树展示：父分类即使没有直链，只要子树里有网址也要保留。
	categoryTree := model.BuildCategoryTree(allCats)
	model.AttachLinks(categoryTree, links)
	visibleTree := model.PruneCategoryTree(categoryTree)
	visibleCats := model.FillCategoryStats(model.FlattenCategoryTree(visibleTree))

	// 快捷添加用的全部分类下拉（含空分类，带层级路径）。
	categoryOptions := model.FlattenCategoryTree(model.BuildCategoryTree(allCats))

	// 背景图：仅在「已开启」且存在生效图时才展示
	bg, err := h.store.ActiveBackground(ctx)
	if err != nil {
		return err
	}
	if enabled, err := h.store.GetSetting(ctx, settingBackgroundEnabled); err == nil && enabled != "1" {
		bg = nil
	} else if err != nil {
		return err
	}

	// 前台显示设置（网址文字 / 网址图标 / 分类图标）
	showLinkURL, err := h.store.GetSetting(ctx, settingShowLinkURL)
	if err != nil {
		return err
	}
	showLinkIcon, err := h.store.GetSetting(ctx, settingShowLinkIcon)
	if err != nil {
		return err
	}
	showCatIcon, err := h.store.GetSetting(ctx, settingShowCatIcon)
	if err != nil {
		return err
	}
	// 未设置时默认显示（值为空或 "1" 视为显示）
	display := map[string]bool{
		"ShowLinkURL":  showLinkURL == "" || showLinkURL == "1",
		"ShowLinkIcon": showLinkIcon == "" || showLinkIcon == "1",
		"ShowCatIcon":  showCatIcon == "" || showCatIcon == "1",
	}

	// 前台显示偏好（默认主题 / 显示模式 / 列数），后台设置、数据库存储
	defaultTheme, err := h.store.GetSetting(ctx, settingDefaultTheme)
	if err != nil {
		return err
	}
	if defaultTheme == "" {
		defaultTheme = "light"
	}
	defaultView, err := h.store.GetSetting(ctx, settingDefaultView)
	if err != nil {
		return err
	}
	if defaultView == "" {
		defaultView = "grid"
	}
	defaultCols, err := h.store.GetSetting(ctx, settingDefaultCols)
	if err != nil {
		return err
	}
	if defaultCols == "" {
		defaultCols = "0"
	}

	// 站点 Logo（空表示使用默认 SVG Logo）
	logoLight, logoDark, err := siteLogos(ctx, h.store)
	if err != nil {
		return err
	}
	// 站点名称
	name, err := siteName(ctx, h.store)
	if err != nil {
		return err
	}
	// 站点 Favicon
	favicon, err := siteFavicon(ctx, h.store)
	if err != nil {
		return err
	}

	// 只统计真正展示出来的网址，避免脏数据里指向已删分类的孤儿链接被计入
	totalLinks := 0
	for _, c := range visibleCats {
		totalLinks += len(c.Links)
	}
	return c.Render(http.StatusOK, "index.html", map[string]any{
		"Categories": visibleCats,
		// 含空分类的全量列表，供首页右键弹窗的下拉框使用。
		"AllCategories":   allCats,
		"CategoryOptions": categoryOptions,
		"TotalLinks":      totalLinks,
		// 数据库中是否存在分类（含空分类），用于空状态给出更准确的提示
		"HasCategories": len(allCats) > 0,
		"Background":    bg,
		"Display":       display,
		"DefaultTheme":  defaultTheme,
		"DefaultView":   defaultView,
		"DefaultCols":   defaultCols,
		"Logo":          logoLight,
		"LogoLight":     logoLight,
		"LogoDark":      logoDark,
		"Favicon":       favicon,
		"SiteName":      name,
		// 当前访问者是否已登录（用于控制是否展示后台入口，避免泄露后台路径）。
		// 注意：不能用 IsAdmin（那会触发前台加载 admin.css，破坏前台顶栏样式），
		// 单独用 IsLoggedIn 标志。
		"IsLoggedIn": loggedIn,
		// 首页右键管理项只依赖登录态（本项目当前仅一个管理员账号）。
		"CanQuickAdd": loggedIn,
		"CSRFToken":   csrfToken,
	})
}
