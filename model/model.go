package model

import (
	"hash/fnv"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"
)

// Category 网址分类。
// Links/Children/Path/Depth 等字段仅用于页面组装，不映射到数据库字段。
type Category struct {
	ID             int64       `json:"id"`
	ParentID       int64       `json:"parent_id"`
	Name           string      `json:"name"`
	Icon           string      `json:"icon"`
	SortOrder      int         `json:"sort_order"`
	Links          []Link      `json:"links,omitempty"`
	Children       []*Category `json:"children,omitempty"`
	Path           string      `json:"path,omitempty"`
	Depth          int         `json:"depth,omitempty"`
	HasChildren    bool        `json:"has_children,omitempty"`
	DescendantIDs  []int64     `json:"-"`
	TotalLinkCount int         `json:"-"`
	Disabled       bool        `json:"-"`
}

// BuildCategoryTree 把平铺分类按 parent_id 组装成树。
// 无效父级（指向不存在的分类）按顶级分类处理，避免脏数据导致分类消失。
func BuildCategoryTree(cats []Category) []*Category {
	nodes := make(map[int64]*Category, len(cats))
	for i := range cats {
		c := cats[i]
		c.Children = nil
		nodes[c.ID] = &c
	}

	roots := make([]*Category, 0, len(cats))
	for _, c := range nodes {
		parent := nodes[c.ParentID]
		if c.ParentID > 0 && parent != nil {
			parent.Children = append(parent.Children, c)
		} else {
			roots = append(roots, c)
		}
	}
	sortCategoryTree(roots)
	return roots
}

func sortCategoryTree(nodes []*Category) {
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].SortOrder != nodes[j].SortOrder {
			return nodes[i].SortOrder < nodes[j].SortOrder
		}
		return nodes[i].ID < nodes[j].ID
	})
	for _, n := range nodes {
		n.HasChildren = len(n.Children) > 0
		sortCategoryTree(n.Children)
	}
}

// AttachLinks 把网址挂到对应分类节点上。
func AttachLinks(tree []*Category, links []Link) {
	nodes := map[int64]*Category{}
	var walk func([]*Category)
	walk = func(list []*Category) {
		for _, c := range list {
			nodes[c.ID] = c
			walk(c.Children)
		}
	}
	walk(tree)
	for i := range links {
		l := links[i]
		if c := nodes[l.CategoryID]; c != nil {
			c.Links = append(c.Links, l)
		}
	}
}

// PruneCategoryTree 去掉自己和整棵子树都没有网址的分类，返回新树。
func PruneCategoryTree(tree []*Category) []*Category {
	out := make([]*Category, 0, len(tree))
	for _, c := range tree {
		keptChildren := PruneCategoryTree(c.Children)
		c.Children = keptChildren
		c.HasChildren = len(keptChildren) > 0
		if len(c.Links) > 0 || len(keptChildren) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// FlattenCategoryTree 按树的显示顺序展开为带深度与路径的列表。
func FlattenCategoryTree(tree []*Category) []Category {
	out := make([]Category, 0)
	var walk func(nodes []*Category, depth int, parentPath string)
	walk = func(nodes []*Category, depth int, parentPath string) {
		for _, c := range nodes {
			item := *c
			item.Depth = depth
			item.Path = c.Name
			if parentPath != "" {
				item.Path = parentPath + " / " + c.Name
			}
			item.HasChildren = len(c.Children) > 0
			out = append(out, item)
			walk(c.Children, depth+1, item.Path)
		}
	}
	walk(tree, 0, "")
	return out
}

// FillCategoryStats 为平铺分类列表补充层级路径、子孙 ID 与子树网址总数。
// 一次自底向上遍历完成统计，避免对每个分类反复查找/遍历整棵树。
func FillCategoryStats(cats []Category) []Category {
	tree := BuildCategoryTree(cats)
	flat := FlattenCategoryTree(tree)

	type stat struct {
		ids   []int64
		total int
	}
	stats := make(map[int64]stat, len(flat))

	var walk func(nodes []*Category) ([]int64, int)
	walk = func(nodes []*Category) ([]int64, int) {
		allIDs := make([]int64, 0, len(nodes))
		allTotal := 0
		for _, n := range nodes {
			childIDs, childTotal := walk(n.Children)
			// 自身直接链接数 + 整棵子树的链接数
			stats[n.ID] = stat{ids: childIDs, total: len(n.Links) + childTotal}
			allIDs = append(allIDs, n.ID)
			allIDs = append(allIDs, childIDs...)
			allTotal += len(n.Links) + childTotal
		}
		return allIDs, allTotal
	}
	walk(tree)

	byID := make(map[int64]Category, len(flat))
	for _, c := range flat {
		byID[c.ID] = c
	}

	for i := range cats {
		info := byID[cats[i].ID]
		cats[i].Path = info.Path
		cats[i].Depth = info.Depth
		cats[i].HasChildren = info.HasChildren
		st := stats[cats[i].ID]
		cats[i].DescendantIDs = st.ids
		cats[i].TotalLinkCount = st.total
	}
	return cats
}

// Background 一张前台背景图记录。
type Background struct {
	ID       int64  `json:"id"`
	Filename string `json:"filename"`
	Original string `json:"original"`
	Active   bool   `json:"active"`
}

// LoginLog 一条登录审计日志记录。
type LoginLog struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	IP        string `json:"ip"`
	Success   bool   `json:"success"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"created_at"`
}

// Link 一条网址记录。
type Link struct {
	ID          int64  `json:"id"`
	CategoryID  int64  `json:"category_id"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Icon        string `json:"icon"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
	CreatedAt   string `json:"created_at"`
}

// 图标类型常量
const (
	IconKindURL  = "url"  // 图片地址
	IconKindText = "text" // Emoji 或短文字
	IconKindAuto = "auto" // 留空，自动取站点 favicon（分类无 favicon，留空即不显示）
	IconKindFA   = "fa"   // Font Awesome 图标（class 名，如 fa-solid fa-house）
)

// NormalizeIcon 修正图标值里被 URL 编码的空格。
//
// 历史版本把图标值放进 data-icon 属性时，html/template 会把 icon 当成 URL 属性，
// 把 "fa-solid fa-house" 输出成 "fa-solid%20fa-house"；用户再次编辑保存后就会
// 把这个错误值写进数据库。这里只还原 Font Awesome class，图片地址里的 %20 不动。
func NormalizeIcon(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "fa-") && strings.Contains(s, "%20") {
		s = strings.ReplaceAll(s, "%20", " ")
	}
	return strings.TrimSpace(s)
}

// iconKind 判断图标字段的类型：
//   - 留空 → auto
//   - http(s):// 或 / 开头 → url（图片地址）
//   - fa- 开头（Font Awesome class）→ fa
//   - 其他 → text（Emoji 或短文字）
func iconKind(icon string) string {
	ic := strings.TrimSpace(icon)
	switch {
	case ic == "":
		return IconKindAuto
	case strings.HasPrefix(ic, "http://"), strings.HasPrefix(ic, "https://"), strings.HasPrefix(ic, "/"):
		return IconKindURL
	case isFontAwesome(ic):
		return IconKindFA
	default:
		return IconKindText
	}
}

// isFontAwesome 判断是否为 Font Awesome class（以 fa- 开头，如 fa-solid、fa-brands、fa-regular、fa-house）。
func isFontAwesome(ic string) bool {
	return strings.HasPrefix(ic, "fa-") ||
		strings.HasPrefix(ic, "fa-solid ") ||
		strings.HasPrefix(ic, "fa-brands ") ||
		strings.HasPrefix(ic, "fa-regular ")
}

// IconKind 分类图标类型。
func (c Category) IconKind() string { return iconKind(c.Icon) }

// IconText 分类图标的文字内容（Emoji）。
func (c Category) IconText() string { return strings.TrimSpace(c.Icon) }

// IconSrc 分类图标的图片地址；仅当为图片地址类型时返回，否则为空。
func (c Category) IconSrc() string {
	ic := strings.TrimSpace(c.Icon)
	if ic != "" && (strings.HasPrefix(ic, "http://") || strings.HasPrefix(ic, "https://") || strings.HasPrefix(ic, "/")) {
		return ic
	}
	return ""
}

// IconFA 分类图标的 Font Awesome class；仅当为 FA 类型时返回，否则为空。
func (c Category) IconFA() string {
	ic := strings.TrimSpace(c.Icon)
	if isFontAwesome(ic) {
		return ic
	}
	return ""
}

// IconKind 链接图标类型。
func (l Link) IconKind() string { return iconKind(l.Icon) }

// IconText 链接图标的文字内容（Emoji）。
func (l Link) IconText() string { return strings.TrimSpace(l.Icon) }

// IconFA 链接图标的 Font Awesome class；仅当为 FA 类型时返回，否则为空。
func (l Link) IconFA() string {
	ic := strings.TrimSpace(l.Icon)
	if isFontAwesome(ic) {
		return ic
	}
	return ""
}

// IconSrc 返回可直接用于 <img src> 的地址：优先自定义图标，否则回退站点 favicon。
func (l Link) IconSrc() string {
	ic := strings.TrimSpace(l.Icon)
	if ic != "" && (strings.HasPrefix(ic, "http://") || strings.HasPrefix(ic, "https://") || strings.HasPrefix(ic, "/")) {
		return ic
	}
	return l.Favicon()
}

// Favicon 由网址推导出站点 favicon 地址，解析失败返回空串。
func (l Link) Favicon() string {
	u, err := url.Parse(strings.TrimSpace(l.URL))
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = "https"
	}
	return scheme + "://" + u.Host + "/favicon.ico"
}

// Initial 取标题首字符，用于图标加载失败时的降级色块。
func (l Link) Initial() string {
	t := strings.TrimSpace(l.Title)
	if t == "" {
		return "#"
	}
	r, _ := utf8.DecodeRuneInString(t)
	return strings.ToUpper(string(r))
}

// Hue 根据标题与网址生成稳定的色相值（0-359），保证每次渲染颜色一致。
func (l Link) Hue() int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(l.Title + "|" + l.URL))
	return int(h.Sum32() % 360)
}

// Host 返回网址的主机名，用于卡片副标题展示。
func (l Link) Host() string {
	u, err := url.Parse(strings.TrimSpace(l.URL))
	if err != nil {
		return ""
	}
	return u.Host
}
