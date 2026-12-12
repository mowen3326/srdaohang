package handler

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	"daohang/model"
	"daohang/store"
)

// 后台标签页锚点。
//
// 增删改完成后重定向到带锚点的地址，前端会据此切回对应标签，
// 避免每次操作都跳回概览页。锚点名与模板中的 data-panel 保持一致。
// 由于后台路径前缀可自定义，这里用函数动态拼接。
func anchorCategories() string { return AdminURL("#categories") }
func anchorLinks() string      { return AdminURL("#links") }

// anchorLinksFiltered 构造带筛选状态的网址管理锚点地址。
// 保留分类筛选（link_cat）与搜索关键词（link_q），使删除后停留在原筛选视图。
func anchorLinksFiltered(c *echo.Context) string {
	q := url.Values{}
	if cat := strings.TrimSpace(c.FormValue("link_cat")); cat != "" {
		q.Set("link_cat", cat)
	}
	if kw := strings.TrimSpace(c.FormValue("link_q")); kw != "" {
		q.Set("link_q", kw)
	}
	if raw := q.Encode(); raw != "" {
		return AdminURL("?" + raw + "#links")
	}
	return anchorLinks()
}

// AdminHandler 处理后台的增删改查。
type AdminHandler struct {
	store store.Store
}

func NewAdmin(s store.Store) *AdminHandler {
	return &AdminHandler{store: s}
}

// 后台列表每页条数。
const pageSize = 20

// Dashboard 后台主页，同时提供分类与链接列表（分页）。
func (h *AdminHandler) Dashboard(c *echo.Context) error {
	ctx := c.Request().Context()

	catPage := queryInt(c, "cat_page", 1)
	linkPage := queryInt(c, "link_page", 1)
	catQ := c.QueryParam("cat_q")
	linkQ := c.QueryParam("link_q")
	linkCat := queryInt64(c, "link_cat", 0)

	// 分类：分页列表（表格用）+ 全量列表（网址弹窗下拉、分类名映射用）
	cats, catTotal, err := h.store.ListCategoriesPaged(ctx, catQ, catPage, pageSize)
	if err != nil {
		return err
	}
	allCats, err := h.store.ListCategories(ctx)
	if err != nil {
		return err
	}

	// 网址：分页列表（支持按分类筛选）
	links, linkTotal, err := h.store.ListLinksPaged(ctx, linkQ, linkCat, linkPage, pageSize)
	if err != nil {
		return err
	}

	catCount, linkCount, err := h.store.Count(ctx)
	if err != nil {
		return err
	}

	bgs, err := h.store.ListBackgrounds(ctx)
	if err != nil {
		return err
	}

	logoLight, logoDark, err := siteLogos(ctx, h.store)
	if err != nil {
		return err
	}
	name, err := siteName(ctx, h.store)
	if err != nil {
		return err
	}

	return c.Render(http.StatusOK, "admin_dashboard.html", map[string]any{
		"Title":      "后台管理",
		"IsAdmin":    true,
		"Categories": cats,
		"AllCategories": allCats,
		"Links":      links,
		"CatCount":   catCount,
		"LinkCount":  linkCount,
		"BGCount":    len(bgs),
		"Logo":       logoLight,
		"LogoLight":  logoLight,
		"LogoDark":   logoDark,
		"SiteName":   name,
		// 分页信息
		"CatPage":     catPage,
		"CatTotal":    catTotal,
		"CatPages":    (catTotal + pageSize - 1) / pageSize,
		"CatQ":        catQ,
		"LinkPage":     linkPage,
		"LinkTotal":    linkTotal,
		"LinkPages":    (linkTotal + pageSize - 1) / pageSize,
		"LinkQ":        linkQ,
		"LinkCat":      linkCat,
		"LinkPageSize": len(links),
	})
}

// queryInt 读取查询参数中的整数，解析失败或缺省时返回 def。
func queryInt(c *echo.Context, key string, def int) int {
	v := c.QueryParam(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return def
	}
	return n
}

// queryInt64 读取查询参数中的 64 位整数，解析失败或缺省时返回 def。
func queryInt64(c *echo.Context, key string, def int64) int64 {
	v := c.QueryParam(key)
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return n
}

// ---------- 分类 ----------

// buildCategoryFromForm 从表单构造分类对象；fallback 非空时为编辑模式。
// 新增与快捷新增共用这套校验，避免后台表单和首页右键弹窗规则漂移。
func (h *AdminHandler) buildCategoryFromForm(c *echo.Context, fallback *model.Category) (*model.Category, error) {
	name, _ := echo.FormValueOr[string](c, "name", "")
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, echo.NewHTTPError(http.StatusBadRequest, "分类名称不能为空")
	}

	icon, _ := echo.FormValueOr[string](c, "icon", "")
	cat := &model.Category{
		Name: name,
		Icon: strings.TrimSpace(icon),
	}

	if fallback != nil {
		cat.ID = fallback.ID
		// 编辑时显式提交 0 表示放到最前；字段缺失才沿用原值。
		cat.SortOrder = fallback.SortOrder
		if v, err := echo.FormValueOr[int](c, "sort_order", fallback.SortOrder); err == nil {
			cat.SortOrder = v
		}
		return cat, nil
	}

	sortOrder, ok := formInt(c, "sort_order")
	if !ok || sortOrder == 0 {
		sortOrder = h.nextCategorySort(c)
	}
	cat.SortOrder = sortOrder
	return cat, nil
}

func (h *AdminHandler) CreateCategory(c *echo.Context) error {
	cat, err := h.buildCategoryFromForm(c, nil)
	if err != nil {
		return err
	}
	if err := h.store.CreateCategory(c.Request().Context(), cat); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, anchorCategories())
}

// QuickCreateCategory 供首页右键菜单添加分类使用，返回 JSON 而非重定向。
func (h *AdminHandler) QuickCreateCategory(c *echo.Context) error {
	cat, err := h.buildCategoryFromForm(c, nil)
	if err != nil {
		return quickFormError(c, err)
	}
	if err := h.store.CreateCategory(c.Request().Context(), cat); err != nil {
		c.Logger().Error("快捷新增分类失败", "error", err)
		return quickJSONError(c, http.StatusInternalServerError, "保存失败，请稍后重试")
	}
	return c.JSON(http.StatusOK, map[string]any{"ok": true, "id": cat.ID, "name": cat.Name})
}

func (h *AdminHandler) UpdateCategory(c *echo.Context) error {
	id, err := echo.PathParamOr[int64](c, "id", 0)
	if err != nil || id <= 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "无效的分类 ID")
	}

	ctx := c.Request().Context()
	cat, err := h.store.GetCategory(ctx, id)
	if err != nil {
		return err
	}
	if cat == nil {
		return echo.NewHTTPError(http.StatusNotFound, "分类不存在")
	}

	updated, err := h.buildCategoryFromForm(c, cat)
	if err != nil {
		return err
	}
	if err := h.store.UpdateCategory(ctx, updated); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, anchorCategories())
}

func (h *AdminHandler) DeleteCategory(c *echo.Context) error {
	id, err := echo.PathParamOr[int64](c, "id", 0)
	if err != nil || id <= 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "无效的分类 ID")
	}
	if err := h.store.DeleteCategory(c.Request().Context(), id); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, anchorCategories())
}

// ---------- 网址 ----------

// buildLinkFromForm 从表单构造网址对象；fallback 非空时为编辑模式。
// 后台表单与首页右键弹窗共用同一套校验与 URL 规范化。
func (h *AdminHandler) buildLinkFromForm(c *echo.Context, fallback *model.Link) (*model.Link, error) {
	title, _ := echo.FormValueOr[string](c, "title", "")
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, echo.NewHTTPError(http.StatusBadRequest, "网址名称不能为空")
	}

	rawURL, _ := echo.FormValueOr[string](c, "url", "")
	rawURL = normalizeURL(rawURL)
	if rawURL == "" {
		return nil, echo.NewHTTPError(http.StatusBadRequest, "网址不能为空")
	}

	var defaultCatID int64
	if fallback != nil {
		defaultCatID = fallback.CategoryID
	}
	catID, _ := echo.FormValueOr[int64](c, "category_id", defaultCatID)
	if catID <= 0 {
		return nil, echo.NewHTTPError(http.StatusBadRequest, "请选择所属分类")
	}

	icon, _ := echo.FormValueOr[string](c, "icon", "")
	desc, _ := echo.FormValueOr[string](c, "description", "")

	link := &model.Link{
		CategoryID:  catID,
		Title:       title,
		URL:         rawURL,
		Icon:        strings.TrimSpace(icon),
		Description: strings.TrimSpace(desc),
	}

	if fallback != nil {
		link.ID = fallback.ID
		// 编辑时未提交排序号则沿用原值；显式提交 0 表示放到最前。
		link.SortOrder = fallback.SortOrder
		if v, err := echo.FormValueOr[int](c, "sort_order", fallback.SortOrder); err == nil {
			link.SortOrder = v
		}
		return link, nil
	}

	sortOrder, ok := formInt(c, "sort_order")
	if !ok || sortOrder == 0 {
		sortOrder = h.nextLinkSort(c, catID)
	}
	link.SortOrder = sortOrder
	return link, nil
}

func (h *AdminHandler) CreateLink(c *echo.Context) error {
	link, err := h.buildLinkFromForm(c, nil)
	if err != nil {
		return err
	}
	if err := h.store.CreateLink(c.Request().Context(), link); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, anchorLinks())
}

// QuickCreateLink 供首页右键菜单添加网址使用，返回 JSON 而非重定向。
func (h *AdminHandler) QuickCreateLink(c *echo.Context) error {
	link, err := h.buildLinkFromForm(c, nil)
	if err != nil {
		return quickFormError(c, err)
	}
	if err := h.store.CreateLink(c.Request().Context(), link); err != nil {
		c.Logger().Error("快捷新增网址失败", "error", err)
		return quickJSONError(c, http.StatusInternalServerError, "保存失败，请稍后重试")
	}
	return c.JSON(http.StatusOK, map[string]any{"ok": true, "id": link.ID, "title": link.Title})
}

func (h *AdminHandler) UpdateLink(c *echo.Context) error {
	id, err := echo.PathParamOr[int64](c, "id", 0)
	if err != nil || id <= 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "无效的网址 ID")
	}

	ctx := c.Request().Context()
	link, err := h.store.GetLink(ctx, id)
	if err != nil {
		return err
	}
	if link == nil {
		return echo.NewHTTPError(http.StatusNotFound, "网址不存在")
	}

	updated, err := h.buildLinkFromForm(c, link)
	if err != nil {
		return err
	}
	if err := h.store.UpdateLink(ctx, updated); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, anchorLinks())
}

// QuickUpdateLink 供首页右键菜单修改网址使用，返回 JSON 而非重定向。
func (h *AdminHandler) QuickUpdateLink(c *echo.Context) error {
	id, err := echo.PathParamOr[int64](c, "id", 0)
	if err != nil || id <= 0 {
		return quickJSONError(c, http.StatusBadRequest, "无效的网址 ID")
	}

	ctx := c.Request().Context()
	link, err := h.store.GetLink(ctx, id)
	if err != nil {
		c.Logger().Error("快捷修改网址读取失败", "error", err)
		return quickJSONError(c, http.StatusInternalServerError, "读取失败，请稍后重试")
	}
	if link == nil {
		return quickJSONError(c, http.StatusNotFound, "网址不存在")
	}

	updated, err := h.buildLinkFromForm(c, link)
	if err != nil {
		return quickFormError(c, err)
	}
	if err := h.store.UpdateLink(ctx, updated); err != nil {
		c.Logger().Error("快捷修改网址失败", "error", err)
		return quickJSONError(c, http.StatusInternalServerError, "保存失败，请稍后重试")
	}
	return c.JSON(http.StatusOK, map[string]any{"ok": true, "id": updated.ID, "title": updated.Title})
}

func (h *AdminHandler) DeleteLink(c *echo.Context) error {
	id, err := echo.PathParamOr[int64](c, "id", 0)
	if err != nil || id <= 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "无效的网址 ID")
	}
	if err := h.store.DeleteLink(c.Request().Context(), id); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, anchorLinksFiltered(c))
}

// DeleteLinks 批量删除选中的网址。表单字段 ids 为逗号分隔的 ID 列表。
func (h *AdminHandler) DeleteLinks(c *echo.Context) error {
	raw := strings.TrimSpace(c.FormValue("ids"))
	if raw == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "请选择要删除的网址")
	}

	parts := strings.Split(raw, ",")
	ids := make([]int64, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n <= 0 {
			return echo.NewHTTPError(http.StatusBadRequest, "无效的网址 ID")
		}
		ids = append(ids, n)
	}
	if len(ids) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "请选择要删除的网址")
	}

	if err := h.store.DeleteLinks(c.Request().Context(), ids); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, anchorLinksFiltered(c))
}

// ---------- 辅助函数 ----------

// nextCategorySort 返回新分类应使用的排序号（当前最大值 + 10），使其排在末尾。
func (h *AdminHandler) nextCategorySort(c *echo.Context) int {
	cats, err := h.store.ListCategories(c.Request().Context())
	if err != nil {
		return 10
	}
	max := 0
	for _, ct := range cats {
		if ct.SortOrder > max {
			max = ct.SortOrder
		}
	}
	return max + 10
}

// nextLinkSort 返回新链接在指定分类内应使用的排序号。
func (h *AdminHandler) nextLinkSort(c *echo.Context, catID int64) int {
	links, err := h.store.ListLinks(c.Request().Context())
	if err != nil {
		return 10
	}
	max := 0
	for _, l := range links {
		if l.CategoryID == catID && l.SortOrder > max {
			max = l.SortOrder
		}
	}
	return max + 10
}

// formInt 读取整数字段，解析失败返回 (0, false)。
func formInt(c *echo.Context, key string) (int, bool) {
	v, err := echo.FormValueOr[int](c, key, 0)
	if err != nil {
		return 0, false
	}
	return v, true
}

// normalizeURL 补全协议前缀，形如 "example.com" 会被补成 "https://example.com"。
func normalizeURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if !strings.Contains(u, "://") {
		u = "https://" + u
	}
	if _, err := url.Parse(u); err != nil {
		return ""
	}
	return u
}

// quickJSONError 返回首页右键弹窗使用的 JSON 错误响应。
func quickJSONError(c *echo.Context, code int, message string) error {
	return c.JSON(code, map[string]any{"ok": false, "message": message})
}

// quickFormError 把表单校验错误转成 JSON，保留中文提示与状态码。
func quickFormError(c *echo.Context, err error) error {
	code := http.StatusBadRequest
	message := "操作失败，请重试"
	if he, ok := err.(*echo.HTTPError); ok {
		if he.Code != 0 {
			code = he.Code
		}
		if he.Message != "" {
			message = he.Message
		}
	}
	return quickJSONError(c, code, message)
}
