(function () {
  'use strict';

  var THEME_KEY = 'daohang:theme';
  var root = document.documentElement;

  /* 窄屏时的列数上限，避免手动设置的大列数把卡片挤变形 */
  function capFor(w) {
    if (w < 420) return 2;
    if (w < 768) return 3;
    if (w < 1200) return 6;
    return 12;
  }

  /* ---------- 主题切换 ---------- */

  var themeBtn = document.getElementById('theme-toggle');

  function currentTheme() {
    return root.dataset.theme === 'dark' ? 'dark' : 'light';
  }

  function applyTheme(theme) {
    root.dataset.theme = theme === 'dark' ? 'dark' : 'light';
  }

  if (themeBtn) {
    themeBtn.addEventListener('click', function () {
      var next = currentTheme() === 'dark' ? 'light' : 'dark';
      applyTheme(next);
      try { localStorage.setItem(THEME_KEY, next); } catch (e) { /* 忽略 */ }
    });
  }

  /* ---------- 列数响应式 ---------- */
  /* 列数由后台配置写入 data-cols；此处仅在视口变化时重算上限。
     若后台配置为自适应（无 data-cols），则无需处理。 */

  function reCapCols() {
    var raw = root.dataset.cols;
    if (!raw) return;
    var n = Math.min(parseInt(raw, 10), capFor(window.innerWidth));
    if (isNaN(n) || n < 1) return;
    root.dataset.cols = String(n);
    root.style.setProperty('--cols', String(n));
  }

  var resizeTimer = null;
  window.addEventListener('resize', function () {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(reCapCols, 150);
  });

  /* ---------- 搜索框展开/收起 ---------- */

  var searchBox = document.getElementById('search-box');
  var searchBtn = document.getElementById('search-btn');

  function openSearch() {
    if (!searchBox) return;
    searchBox.hidden = false;
    document.body.classList.add('search-open');
    if (searchBtn) searchBtn.setAttribute('aria-expanded', 'true');
    var input = searchBox.querySelector('input');
    if (input) input.focus();
  }
  function closeSearch() {
    if (!searchBox) return;
    searchBox.hidden = true;
    document.body.classList.remove('search-open');
    if (searchBtn) searchBtn.setAttribute('aria-expanded', 'false');
  }

  if (searchBtn) {
    searchBtn.addEventListener('click', function (e) {
      e.stopPropagation();
      if (searchBox && !searchBox.hidden) closeSearch();
      else openSearch();
    });
  }

  document.addEventListener('click', function (e) {
    if (!searchBox || searchBox.hidden) return;
    if (!searchBox.contains(e.target) && searchBtn && !searchBtn.contains(e.target)) {
      closeSearch();
    }
  });

  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape' && searchBox && !searchBox.hidden) closeSearch();
  });

  /* ---------- 搜索过滤 ---------- */

  var search = document.getElementById('search');
  var noResult = document.getElementById('no-result');

  if (search) {
    search.addEventListener('input', function () {
      var q = search.value.trim().toLowerCase();
      var total = 0;
      var sections = document.querySelectorAll('.category[data-category-id]');
      var byID = Object.create(null);
      var directHit = Object.create(null);
      var subtreeHit = Object.create(null);
      var order = [];

      for (var i = 0; i < sections.length; i++) {
        var sec = sections[i];
        var id = sec.getAttribute('data-category-id') || '';
        byID[id] = sec;
        if (id) order.push(id);
        directHit[id] = false;
        subtreeHit[id] = false;
      }

      for (var s = 0; s < sections.length; s++) {
        var section = sections[s];
        var sid = section.getAttribute('data-category-id') || '';
        var ownHit = 0;
        var items = section.querySelectorAll('.link-item');
        for (var j = 0; j < items.length; j++) {
          var item = items[j];
          var hay = ((item.getAttribute('data-title') || '') + ' ' +
                     (item.getAttribute('data-desc') || '') + ' ' +
                     (item.getAttribute('data-url') || '')).toLowerCase();
          var hit = !q || hay.indexOf(q) !== -1;
          item.hidden = !hit;
          if (hit) ownHit++;
        }
        if (ownHit > 0) {
          directHit[sid] = true;
          total += ownHit;
        }
        var linksBox = section.querySelector('.links');
        if (linksBox) linksBox.hidden = q !== '' && ownHit === 0;
      }

      // 倒序处理：子分类先定结果，父分类因子树命中而保留。
      for (var r = order.length - 1; r >= 0; r--) {
        var rid = order[r];
        var visible = directHit[rid];
        if (!visible) {
          var descendants = ((byID[rid] && byID[rid].getAttribute('data-descendant-ids')) || '').split(',');
          for (var d = 0; d < descendants.length; d++) {
            if (descendants[d] && subtreeHit[descendants[d]]) {
              visible = true;
              break;
            }
          }
        }
        subtreeHit[rid] = visible;
        if (byID[rid]) byID[rid].hidden = q !== '' && !visible;
      }

      if (noResult) noResult.hidden = !(q !== '' && total === 0);
    });
  }

  /* ---------- 图标静默加载 + 失败/超时降级 ----------
     图标是外站 favicon，慢站点会一直拖住页面。做法：
     1. 模板里图标只写 data-src，页面 load 之前不发起任何图片请求；
     2. load 之后用 IntersectionObserver 逐个把进入视口的图标写入 src；
     3. 单个图标 10 秒仍未完成（或直接报错）就放弃，降级为首字母色块。 */

  var ICON_TIMEOUT_MS = 10000;

  function toFallback(img) {
    if (!img.parentNode) return;
    var span = document.createElement('span');
    span.className = 'link-icon link-icon-fallback';
    span.style.setProperty('--h', img.getAttribute('data-hue') || '210');
    span.textContent = img.getAttribute('data-initial') || '#';
    img.parentNode.replaceChild(span, img);
  }

  function loadIcon(img) {
    if (!img.parentNode || img.getAttribute('data-icon-state')) return;
    var src = img.getAttribute('data-src');
    if (!src) { toFallback(img); return; }

    img.setAttribute('data-icon-state', 'loading');

    var settled = false;
    var timer = window.setTimeout(function () {
      if (settled) return;
      settled = true;
      // 取消还没完成的请求，避免超时后仍在后台挂着占用连接
      img.removeAttribute('src');
      toFallback(img);
    }, ICON_TIMEOUT_MS);

    img.addEventListener('load', function () {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      img.setAttribute('data-icon-state', 'done');
      img.classList.remove('link-icon-deferred');
    }, { once: true });

    img.addEventListener('error', function () {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      toFallback(img);
    }, { once: true });

    img.src = src;
  }

  // 非延迟加载的图标（其他页面复用）沿用原来的即时降级。
  var eagerIcons = document.querySelectorAll('img.link-icon:not([data-src])');
  for (var k = 0; k < eagerIcons.length; k++) {
    (function (img) {
      img.addEventListener('error', function () { toFallback(img); }, { once: true });
      if (img.complete && img.naturalWidth === 0) toFallback(img);
    })(eagerIcons[k]);
  }

  function startDeferredIcons() {
    var pending = document.querySelectorAll('img.link-icon[data-src]:not([data-icon-state])');
    if (!pending.length) return;

    if (!('IntersectionObserver' in window)) {
      for (var i = 0; i < pending.length; i++) loadIcon(pending[i]);
      return;
    }

    var observer = new IntersectionObserver(function (entries) {
      for (var i = 0; i < entries.length; i++) {
        if (!entries[i].isIntersecting) continue;
        observer.unobserve(entries[i].target);
        loadIcon(entries[i].target);
      }
    }, { rootMargin: '120px 0px' });

    for (var j = 0; j < pending.length; j++) observer.observe(pending[j]);
  }

  if (document.readyState === 'complete') startDeferredIcons();
  else window.addEventListener('load', startDeferredIcons, { once: true });

  /* ---------- 右下角浮动按钮：返回顶部 + 切换列表模式 ---------- */

  var backTopBtn = document.getElementById('back-top-btn');
  var layoutBtn = document.getElementById('layout-toggle-btn');
  var sidebar = document.getElementById('category-sidebar');
  var content = document.getElementById('category-content');

  // 返回顶部：滚动超过一屏才显示
  if (backTopBtn) {
    function toggleBackTop() {
      backTopBtn.hidden = window.scrollY < window.innerHeight;
    }
    window.addEventListener('scroll', toggleBackTop, { passive: true });
    toggleBackTop();
    backTopBtn.addEventListener('click', function () {
      window.scrollTo({ top: 0, behavior: 'smooth' });
    });
  }

  // 切换列表模式
  var LAYOUT_KEY = 'daohang:layout';

  function parseCategoryIds(raw) {
    var ids = Object.create(null);
    var parts = (raw || '').split(',');
    for (var i = 0; i < parts.length; i++) {
      var id = parts[i].trim();
      if (id) ids[id] = true;
    }
    return ids;
  }

  // 两个导航（桌面侧栏 + 手机抽屉）里指向同一分类的条目
  function isSameNavItem(a, b) {
    if (a.hasAttribute('data-cat-all') || b.hasAttribute('data-cat-all')) {
      return a.hasAttribute('data-cat-all') && b.hasAttribute('data-cat-all');
    }
    return a.getAttribute('data-category-id') === b.getAttribute('data-category-id');
  }

  // 选中“全部”时显示所有分类；选中分类时显示它的整棵子树。
  function selectCategory(item) {
    if (!content || !item) return;
    var showAll = item.hasAttribute('data-cat-all');
    var selected = parseCategoryIds(item.getAttribute('data-category-id'));
    var descendants = parseCategoryIds(item.getAttribute('data-descendant-ids'));
    var navItems = document.querySelectorAll('.cat-nav-item');
    for (var n = 0; n < navItems.length; n++) {
      var match = isSameNavItem(navItems[n], item);
      navItems[n].classList.toggle('active', match);
      var row = navItems[n].parentNode;
      if (row && row.classList && row.classList.contains('cat-nav-row')) {
        row.classList.toggle('active', match);
      }
    }
    var cats = content.querySelectorAll('.category[data-category-id]');
    for (var c = 0; c < cats.length; c++) {
      var id = cats[c].getAttribute('data-category-id') || '';
      cats[c].classList.toggle('active', showAll || !!(selected[id] || descendants[id]));
    }
    // 手机端由抽屉选择分类时，只展示选中的分类（“全部”恢复）
    document.body.classList.toggle('cat-filter', !showAll);
    // 选中深层分类时，把它所在的父级链展开，避免导航里看不到当前项
    if (!showAll) expandNavAncestors(item.getAttribute('data-category-id'));
  }

  function applyLayout(mode) {
    if (!sidebar || !content) return;
    var isSidebar = mode === 'sidebar';
    document.body.classList.toggle('layout-sidebar', isSidebar);
    sidebar.hidden = !isSidebar;

    var cats = content.querySelectorAll('.category');
    if (isSidebar) {
      var allItem = sidebar.querySelector('[data-cat-all]');
      var first = sidebar.querySelector('.cat-nav-item[data-depth="0"]') || sidebar.querySelector('.cat-nav-item');
      selectCategory(allItem || first);
    } else {
      // 默认模式：全部显示
      for (var j = 0; j < cats.length; j++) cats[j].classList.remove('active');
      document.body.classList.remove('cat-filter');
    }
  }

  if (layoutBtn) {
    layoutBtn.addEventListener('click', function () {
      var next = document.body.classList.contains('layout-sidebar') ? 'default' : 'sidebar';
      applyLayout(next);
      try { localStorage.setItem(LAYOUT_KEY, next); } catch (e) { /* 忽略 */ }
    });
  }

  // 侧边栏导航点击切换分类
  if (sidebar) {
    sidebar.addEventListener('click', function (e) {
      var item = e.target.closest('.cat-nav-item');
      if (!item || !content) return;
      e.preventDefault();
      selectCategory(item);
      window.scrollTo({ top: 0, behavior: 'smooth' });
    });
  }

  /* ---------- 手机端分类抽屉 ---------- */

  var menuBtn = document.getElementById('menu-btn');
  var drawer = document.getElementById('cat-drawer');
  var drawerMask = document.getElementById('cat-drawer-mask');
  var drawerClose = document.getElementById('cat-drawer-close');

  function setDrawer(open) {
    document.body.classList.toggle('drawer-open', open);
    if (menuBtn) menuBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
  }

  if (menuBtn && drawer) {
    menuBtn.addEventListener('click', function () {
      setDrawer(!document.body.classList.contains('drawer-open'));
    });
    if (drawerMask) drawerMask.addEventListener('click', function () { setDrawer(false); });
    if (drawerClose) drawerClose.addEventListener('click', function () { setDrawer(false); });
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && document.body.classList.contains('drawer-open')) setDrawer(false);
    });
    drawer.addEventListener('click', function (e) {
      var item = e.target.closest('.cat-nav-item');
      if (!item) return;
      e.preventDefault();
      selectCategory(item);
      setDrawer(false);
      window.scrollTo({ top: 0, behavior: 'smooth' });
    });
    // 窗口拉到桌面宽度时收起抽屉
    window.addEventListener('resize', function () {
      if (window.innerWidth > 640) setDrawer(false);
    });
  } else if (menuBtn) {
    menuBtn.hidden = true;
  }

  /* ---------- 分类导航折叠（桌面侧栏与手机抽屉共用一套状态） ---------- */

  var navEntries = Array.prototype.slice.call(document.querySelectorAll('.cat-nav .cat-nav-item[data-category-id]'));
  var navItemByID = Object.create(null);
  var navItemsByID = Object.create(null);
  var navExpanded = Object.create(null);

  for (var ne = 0; ne < navEntries.length; ne++) {
    var navID = navEntries[ne].getAttribute('data-category-id');
    if (!navID) continue;
    navItemByID[navID] = navEntries[ne];
    (navItemsByID[navID] = navItemsByID[navID] || []).push(navEntries[ne]);
    // 与后台分类树一致：一级展开，更深层默认收起
    navExpanded[navID] = navEntries[ne].getAttribute('data-depth') === '0';
  }

  function navRowOf(entry) {
    var row = entry && entry.parentNode;
    return row && row.classList && row.classList.contains('cat-nav-row') ? row : entry;
  }

  function setNavToggleState(id, expanded) {
    var list = navItemsByID[id] || [];
    var label = expanded ? '收起子分类' : '展开子分类';
    for (var i = 0; i < list.length; i++) {
      var btn = navRowOf(list[i]).querySelector('[data-nav-toggle]');
      if (!btn) continue;
      btn.setAttribute('aria-expanded', expanded ? 'true' : 'false');
      btn.setAttribute('aria-label', label);
      btn.setAttribute('title', label);
    }
  }

  function syncNavVisibility() {
    for (var i = 0; i < navEntries.length; i++) {
      var entry = navEntries[i];
      var pid = entry.getAttribute('data-parent-id');
      var visible = true;
      var guard = 0;
      while (pid && pid !== '0' && guard++ < 100) {
        if (navExpanded[pid] === false) { visible = false; break; }
        var parent = navItemByID[pid];
        if (!parent) break;
        pid = parent.getAttribute('data-parent-id');
      }
      navRowOf(entry).hidden = !visible;
    }
  }

  function setNavExpanded(id, expanded) {
    navExpanded[id] = expanded;
    setNavToggleState(id, expanded);
    syncNavVisibility();
  }

  function expandNavAncestors(id) {
    var entry = id && navItemByID[id];
    if (!entry) return;
    var pid = entry.getAttribute('data-parent-id');
    var guard = 0;
    var changed = false;
    while (pid && pid !== '0' && guard++ < 100) {
      if (navExpanded[pid] === false) {
        navExpanded[pid] = true;
        setNavToggleState(pid, true);
        changed = true;
      }
      var parent = navItemByID[pid];
      if (!parent) break;
      pid = parent.getAttribute('data-parent-id');
    }
    if (changed) syncNavVisibility();
  }

  for (var nt = 0; nt < navEntries.length; nt++) {
    var tid = navEntries[nt].getAttribute('data-category-id');
    if (tid) setNavToggleState(tid, navExpanded[tid] !== false);
  }
  syncNavVisibility();

  function toggleNavFromElement(el) {
    var row = el.closest('.cat-nav-row');
    var entry = row && row.querySelector('.cat-nav-item[data-category-id]');
    if (!entry) return;
    setNavExpanded(entry.getAttribute('data-category-id'), el.getAttribute('aria-expanded') !== 'true');
  }

  // 箭头是行尾的独立按钮（不再嵌在链接里），点击不会选中分类；
  // 用捕获阶段先于分类点击处理，不拦截冒泡，避免影响其它“点空白收起”的逻辑。
  document.addEventListener('click', function (e) {
    var toggle = e.target.closest ? e.target.closest('[data-nav-toggle]') : null;
    if (!toggle) return;
    toggleNavFromElement(toggle);
  }, true);

  function setAllNavExpanded(expanded) {
    for (var i = 0; i < navEntries.length; i++) {
      var id = navEntries[i].getAttribute('data-category-id');
      if (!id) continue;
      navExpanded[id] = expanded;
      setNavToggleState(id, expanded);
    }
    syncNavVisibility();
  }

  var expandAllBtns = document.querySelectorAll('[data-cat-expand-all]');
  var collapseAllBtns = document.querySelectorAll('[data-cat-collapse-all]');
  for (var xa = 0; xa < expandAllBtns.length; xa++) {
    expandAllBtns[xa].addEventListener('click', function () { setAllNavExpanded(true); });
  }
  for (var xc = 0; xc < collapseAllBtns.length; xc++) {
    collapseAllBtns[xc].addEventListener('click', function () { setAllNavExpanded(false); });
  }

  // 初始化：恢复上次的布局模式（默认 default）
  try {
    var savedLayout = localStorage.getItem(LAYOUT_KEY);
    if (savedLayout === 'sidebar') applyLayout('sidebar');
  } catch (e) { /* 忽略 */ }

  /* ---------- 首页自定义右键菜单 ---------- */

  var quickMenu = document.getElementById('quick-menu');
  if (quickMenu) {
    var quickToast = document.getElementById('quick-toast');
    var quickCsrf = document.getElementById('quick-csrf');
    var quickCanEdit = document.getElementById('quick-can-edit');
    var canQuickEdit = !!quickCanEdit && quickCanEdit.value === '1';
    var adminBase = document.body.getAttribute('data-admin-base') || '';
    var csrfToken = quickCsrf ? quickCsrf.value : '';
    var toastTimer = null;
    var menuContext = null;
    var menuFocus = null;

    function closestEl(el, selector) {
      return el && el.nodeType === 1 && el.closest ? el.closest(selector) : null;
    }

    function getSelectedText() {
      try { return window.getSelection().toString(); } catch (e) { return ''; }
    }

    function showQuickToast(message) {
      if (!quickToast) return;
      quickToast.textContent = message;
      quickToast.hidden = false;
      clearTimeout(toastTimer);
      toastTimer = setTimeout(function () { quickToast.hidden = true; }, 2600);
    }

    function showPendingQuickMessage() {
      try {
        var msg = sessionStorage.getItem('daohang:quick-msg');
        if (msg) {
          sessionStorage.removeItem('daohang:quick-msg');
          showQuickToast(msg);
        }
      } catch (e) { /* 忽略 */ }
    }

    function reloadWithMessage(message) {
      try { sessionStorage.setItem('daohang:quick-msg', message); } catch (e) { /* 忽略 */ }
      window.location.reload();
    }

    function closeQuickMenu() {
      quickMenu.hidden = true;
      quickMenu.innerHTML = '';
      menuContext = null;
      if (menuFocus && document.contains(menuFocus) && menuFocus.focus) menuFocus.focus();
      menuFocus = null;
    }

    function legacyCopy(text) {
      return new Promise(function (resolve, reject) {
        var ta = document.createElement('textarea');
        ta.value = text;
        ta.setAttribute('readonly', '');
        ta.style.position = 'fixed';
        ta.style.left = '-9999px';
        document.body.appendChild(ta);
        ta.select();
        var ok = false;
        try { ok = document.execCommand('copy'); } catch (e) { ok = false; }
        document.body.removeChild(ta);
        if (ok) resolve(); else reject(new Error('复制失败'));
      });
    }

    function copyQuickText(text) {
      if (!text) return Promise.reject(new Error('没有可复制的内容'));
      if (navigator.clipboard && navigator.clipboard.writeText) {
        return navigator.clipboard.writeText(text).catch(function () { return legacyCopy(text); });
      }
      return legacyCopy(text);
    }

    function reportCopy(text) {
      copyQuickText(text).then(function () {
        showQuickToast('已复制');
      }).catch(function (err) {
        showQuickToast(err && err.message ? err.message : '复制失败，请重试');
      });
    }

    function openQuickURL(url) {
      if (!url) return;
      var a = document.createElement('a');
      a.href = url;
      a.target = '_blank';
      a.rel = 'noopener noreferrer';
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
    }

    function quickMenuItems(ctx) {
      var items = [];
      if (ctx.link) {
        items.push({ action: 'open', label: '打开网址' });
        if (canQuickEdit) items.push({ action: 'edit', label: '修改网址' });
        items.push({ divider: true });
        items.push({ action: 'copy-url', label: '复制网址' });
        items.push({ action: 'copy-title', label: '复制名称' });
        if (ctx.selection) items.push({ action: 'copy-selection', label: '复制所选文字' });
        return items;
      }

      if (canQuickEdit) {
        items.push({ action: 'add-link', label: '添加网址' });
        items.push({ action: 'add-category', label: '添加分类' });
      }
      items.push({ action: 'refresh', label: '刷新' });
      items.push({ divider: true });
      if (ctx.selection) items.push({ action: 'copy-selection', label: '复制所选文字' });
      items.push({ action: 'copy-page', label: '复制页面地址' });
      return items;
    }

    function renderQuickMenu(items, x, y) {
      quickMenu.innerHTML = '';
      for (var i = 0; i < items.length; i++) {
        var item = items[i];
        if (item.divider) {
          var sep = document.createElement('div');
          sep.className = 'ctx-menu-sep';
          sep.setAttribute('role', 'separator');
          quickMenu.appendChild(sep);
          continue;
        }
        var btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'ctx-menu-item';
        btn.setAttribute('role', 'menuitem');
        btn.setAttribute('data-action', item.action);
        btn.textContent = item.label;
        quickMenu.appendChild(btn);
      }

      quickMenu.hidden = false;
      quickMenu.style.left = '0px';
      quickMenu.style.top = '0px';
      var rect = quickMenu.getBoundingClientRect();
      var left = Math.max(8, Math.min(x, window.innerWidth - rect.width - 8));
      var top = Math.max(8, Math.min(y, window.innerHeight - rect.height - 8));
      quickMenu.style.left = left + 'px';
      quickMenu.style.top = top + 'px';

      var first = quickMenu.querySelector('button[data-action]');
      if (first) first.focus();
    }

    document.addEventListener('contextmenu', function (e) {
      if (quickMenu.contains(e.target)) {
        e.preventDefault();
        return;
      }
      // 弹窗和输入控件保留浏览器原生右键，避免丢失粘贴等编辑能力。
      if (closestEl(e.target, 'dialog[open]')) return;
      if (closestEl(e.target, 'input, textarea, select, [contenteditable="true"]')) return;

      e.preventDefault();
      var selection = getSelectedText();
      closeQuickMenu();
      menuFocus = document.activeElement;

      var linkEl = closestEl(e.target, '.link-item');
      var catEl = closestEl(e.target, '[data-category]');

      menuContext = {
        link: linkEl ? {
          id: linkEl.getAttribute('data-link-id') || '',
          title: linkEl.getAttribute('data-title') || '',
          url: linkEl.getAttribute('data-url') || '',
          desc: linkEl.getAttribute('data-desc') || '',
          icon: linkEl.getAttribute('data-icon') || '',
          categoryId: linkEl.getAttribute('data-category-id') || '',
          sort: linkEl.getAttribute('data-sort-order') || ''
        } : null,
        categoryId: catEl ? (catEl.getAttribute('data-category-id') || '') : '',
        selection: selection.trim() ? selection : ''
      };

      renderQuickMenu(quickMenuItems(menuContext), e.clientX, e.clientY);
    });

    quickMenu.addEventListener('click', function (e) {
      var btn = closestEl(e.target, 'button[data-action]');
      if (!btn) return;
      e.preventDefault();

      var ctx = menuContext || {};
      var action = btn.getAttribute('data-action');
      closeQuickMenu();

      if (action === 'refresh') { window.location.reload(); return; }
      if (action === 'open') { openQuickURL(ctx.link && ctx.link.url); return; }
      if (action === 'copy-url') { reportCopy(ctx.link && ctx.link.url); return; }
      if (action === 'copy-title') { reportCopy(ctx.link && ctx.link.title); return; }
      if (action === 'copy-page') { reportCopy(window.location.href); return; }
      if (action === 'copy-selection') { reportCopy(ctx.selection); return; }
      if (action === 'add-link') { openLinkDialog(null, ctx.categoryId); return; }
      if (action === 'add-category') { openCategoryDialog(); return; }
      if (action === 'edit') { openLinkDialog(ctx.link); return; }
    });

    document.addEventListener('click', function (e) {
      if (quickMenu.hidden) return;
      if (!quickMenu.contains(e.target)) closeQuickMenu();
    });

    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && !quickMenu.hidden) closeQuickMenu();
    });

    window.addEventListener('scroll', function () {
      if (!quickMenu.hidden) closeQuickMenu();
    }, { passive: true });

    window.addEventListener('resize', function () {
      if (!quickMenu.hidden) closeQuickMenu();
    });

    /* ---------- 快捷弹窗 ---------- */

    var linkDialog = document.getElementById('quick-link-dialog');
    var linkForm = document.getElementById('quick-link-form');
    var linkDialogTitle = document.getElementById('quick-link-title');
    var linkId = document.getElementById('quick-link-id');
    var linkCat = document.getElementById('quick-link-cat');
    var linkTitleInput = document.getElementById('quick-link-title-input');
    var linkURLInput = document.getElementById('quick-link-url');
    var linkIconInput = document.getElementById('quick-link-icon');
    var linkDescInput = document.getElementById('quick-link-desc');
    var linkSortInput = document.getElementById('quick-link-sort');
    var linkHint = document.getElementById('quick-link-hint');
    var linkError = document.getElementById('quick-link-error');
    var linkSubmit = document.getElementById('quick-link-submit');

    var categoryDialog = document.getElementById('quick-category-dialog');
    var categoryForm = document.getElementById('quick-category-form');
    var categoryName = document.getElementById('quick-category-name');
    var categoryError = document.getElementById('quick-category-error');
    var categorySubmit = document.getElementById('quick-category-submit');

    function setQuickError(el, message) {
      if (!el) return;
      el.textContent = message || '';
      el.hidden = !message;
    }

    /* 弹窗表单快照：打开时记录，关闭时比较，避免填了一半被误关 */
    function serializeQuickForm(d) {
      var form = d && d.querySelector('form');
      if (!form) return '';
      var parts = [];
      for (var i = 0; i < form.elements.length; i++) {
        var el = form.elements[i];
        if (!el.name || el.disabled) continue;
        if ((el.type === 'checkbox' || el.type === 'radio') && !el.checked) continue;
        parts.push(encodeURIComponent(el.name) + '=' + encodeURIComponent(el.value));
      }
      return parts.join('&');
    }

    function snapshotQuickDialog(d) {
      if (!d) return;
      d.setAttribute('data-initial-form', serializeQuickForm(d));
    }

    function quickDialogDirty(d) {
      if (!d) return false;
      return serializeQuickForm(d) !== (d.getAttribute('data-initial-form') || '');
    }

    function confirmQuickDiscard() {
      return window.confirm('已填写的内容尚未保存，确定关闭吗？');
    }

    function closeQuickDialog(d, force) {
      if (!d) return;
      if (!force && quickDialogDirty(d) && !confirmQuickDiscard()) return;
      if (typeof d.close === 'function') d.close();
      else d.removeAttribute('open');
    }

    function openLinkDialog(link, presetCategoryId) {
      if (!linkDialog || !linkForm) return;
      linkForm.reset();
      setQuickError(linkError, '');

      if (linkId) linkId.value = link ? link.id : '';
      if (linkDialogTitle) linkDialogTitle.textContent = link ? '修改网址' : '添加网址';
      if (linkSubmit) linkSubmit.textContent = link ? '保存修改' : '添加';

      var chosen = link ? link.categoryId : (presetCategoryId || '');
      if (linkCat) {
        var opts = linkCat.querySelectorAll('option');
        var matched = false;
        for (var i = 0; i < opts.length; i++) {
          if (chosen && opts[i].value === chosen) { matched = true; break; }
        }
        if (matched) linkCat.value = chosen;
        else if (!chosen && opts.length === 2) linkCat.value = opts[1].value;
        else linkCat.value = '';

        var empty = opts.length <= 1;
        if (linkHint) linkHint.hidden = !empty;
        if (linkSubmit) linkSubmit.disabled = empty;
      }

      if (link) {
        if (linkTitleInput) linkTitleInput.value = link.title;
        if (linkURLInput) linkURLInput.value = link.url;
        if (linkIconInput) linkIconInput.value = link.icon;
        if (linkDescInput) linkDescInput.value = link.desc;
        if (linkSortInput) linkSortInput.value = link.sort;
      }

      snapshotQuickDialog(linkDialog);
      linkDialog.showModal();
      if (linkTitleInput) linkTitleInput.focus();
    }

    function openCategoryDialog() {
      if (!categoryDialog || !categoryForm) return;
      categoryForm.reset();
      setQuickError(categoryError, '');
      snapshotQuickDialog(categoryDialog);
      categoryDialog.showModal();
      if (categoryName) categoryName.focus();
    }

    var closers = document.querySelectorAll('[data-quick-close]');
    for (var ci = 0; ci < closers.length; ci++) {
      closers[ci].addEventListener('click', function () {
        var d = closestEl(this, 'dialog');
        closeQuickDialog(d);
      });
    }

    /* 点击遮罩不再关闭；Esc 关闭前先确认未保存内容 */
    var dialogs = [linkDialog, categoryDialog];
    for (var di = 0; di < dialogs.length; di++) {
      (function (d) {
        if (!d) return;
        d.addEventListener('cancel', function (e) {
          if (quickDialogDirty(d) && !confirmQuickDiscard()) e.preventDefault();
        });
      })(dialogs[di]);
    }

    function validateLinkForm() {
      if (!linkCat || !linkCat.value) {
        setQuickError(linkError, '请选择所属分类');
        if (linkCat) linkCat.focus();
        return false;
      }
      if (!linkTitleInput || !linkTitleInput.value.trim()) {
        setQuickError(linkError, '请输入网址名称');
        if (linkTitleInput) linkTitleInput.focus();
        return false;
      }
      if (!linkURLInput || !linkURLInput.value.trim()) {
        setQuickError(linkError, '请输入网址');
        if (linkURLInput) linkURLInput.focus();
        return false;
      }
      setQuickError(linkError, '');
      return true;
    }

    function validateCategoryForm() {
      if (!categoryName || !categoryName.value.trim()) {
        setQuickError(categoryError, '请输入分类名称');
        if (categoryName) categoryName.focus();
        return false;
      }
      setQuickError(categoryError, '');
      return true;
    }

    function postQuick(path, params) {
      if (!csrfToken) {
        return Promise.reject(new Error('登录状态已过期，请刷新页面后重试'));
      }
      params.set('_csrf', csrfToken);
      return fetch(adminBase + path, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/x-www-form-urlencoded; charset=UTF-8',
          'X-CSRF-Token': csrfToken,
          'X-Requested-With': 'fetch'
        },
        body: params.toString(),
        credentials: 'same-origin'
      }).then(function (res) {
        var type = res.headers.get('content-type') || '';
        if (res.redirected || type.indexOf('application/json') === -1) {
          throw new Error('登录或 CSRF 状态已失效，请刷新页面或重新登录后再试');
        }
        return res.json().then(function (data) {
          if (!res.ok || !data || !data.ok) {
            throw new Error((data && data.message) || '操作失败，请重试');
          }
          return data;
        });
      });
    }

    if (linkForm) {
      linkForm.addEventListener('submit', function (e) {
        e.preventDefault();
        if (!validateLinkForm()) return;

        var editing = !!(linkId && linkId.value);
        var params = new URLSearchParams(new FormData(linkForm));
        var path = editing ? '/links/quick/' + encodeURIComponent(linkId.value) : '/links/quick';
        if (linkSubmit) linkSubmit.disabled = true;

        postQuick(path, params).then(function () {
          if (linkDialog) linkDialog.close();
          reloadWithMessage(editing ? '网址已更新' : '网址已添加');
        }).catch(function (err) {
          setQuickError(linkError, err && err.message ? err.message : '操作失败，请重试');
        }).then(function () {
          if (linkSubmit && linkDialog && linkDialog.open) linkSubmit.disabled = false;
        });
      });
    }

    if (categoryForm) {
      categoryForm.addEventListener('submit', function (e) {
        e.preventDefault();
        if (!validateCategoryForm()) return;

        var params = new URLSearchParams(new FormData(categoryForm));
        if (categorySubmit) categorySubmit.disabled = true;

        postQuick('/categories/quick', params).then(function () {
          if (categoryDialog) categoryDialog.close();
          reloadWithMessage('分类已创建，添加网址后才会显示在前台');
        }).catch(function (err) {
          setQuickError(categoryError, err && err.message ? err.message : '操作失败，请重试');
        }).then(function () {
          if (categorySubmit && categoryDialog && categoryDialog.open) categorySubmit.disabled = false;
        });
      });
    }

    showPendingQuickMessage();
  }
})();
