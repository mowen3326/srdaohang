/* ============================================================
   后台图标库页面：加载 Font Awesome 全量目录、搜索、复制 class。
   只负责 {adminBase}/icons 页面，其他页面不加载此文件。
   ============================================================ */
(function () {
  'use strict';

  var grid = document.getElementById('icon-grid');
  if (!grid) return;

  var searchInput = document.getElementById('icon-search');
  var clearBtn = document.getElementById('icon-search-clear');
  var statusEl = document.getElementById('icon-status');
  var moreBtn = document.getElementById('icon-more');
  var emptyEl = document.getElementById('icon-empty');
  var versionEl = document.getElementById('icon-version');
  var styleGroup = document.querySelector('.icon-styles');
  var dialog = document.getElementById('icon-dialog');
  var dialogTitle = document.getElementById('icon-dialog-title');
  var dialogSub = document.getElementById('icon-dialog-sub');
  var variantsEl = document.getElementById('icon-variants');
  var toastEl = document.getElementById('icon-toast');

  var INITIAL = 120;
  var STEP = 120;
  var STYLE_CLASS = { solid: 'fa-solid', regular: 'fa-regular', brands: 'fa-brands' };
  var STYLE_LABEL = { solid: '实心', regular: '常规', brands: '品牌' };

  var entries = [];
  var zhMap = {};
  var total = 0;
  var filter = 'all';
  var keyword = '';
  var extraTerms = [];
  var visible = INITIAL;
  var toastTimer = 0;
  var searchTimer = 0;

  function styleClass(style) {
    return STYLE_CLASS[style] || 'fa-solid';
  }

  function hasHan(s) {
    return /[\u3400-\u9fff]/.test(s);
  }

  /* ---------- 提示（显示在弹窗内，避免被 <dialog> 遮罩挡住） ---------- */
  function showStatus(msg, isError) {
    if (!toastEl) return;
    toastEl.textContent = msg;
    toastEl.hidden = false;
    toastEl.classList.toggle('is-error', !!isError);
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { toastEl.hidden = true; }, 2200);
  }

  /* ---------- 剪贴板：HTTPS 用 Clipboard API，HTTP 退回复制命令 ---------- */
  /* 模态 <dialog> 打开时，它之外的元素是 inert：临时 textarea 若挂在 body 上就
     拿不到焦点，execCommand('copy') 仍可能返回 true，于是「提示已复制但剪贴板
     是空的」。复制用的临时节点必须挂进当前打开的 dialog 内部。 */
  function copyHost(el) {
    if (el && el.closest) {
      var own = el.closest('dialog[open]');
      if (own) return own;
    }
    return document.querySelector('dialog[open]') || document.body;
  }

  function legacyCopy(text, el) {
    return new Promise(function (resolve, reject) {
      var host = copyHost(el);
      var prev = document.activeElement;
      var ta = document.createElement('textarea');
      ta.value = text;
      ta.setAttribute('readonly', '');
      ta.setAttribute('aria-hidden', 'true');
      ta.style.position = 'fixed';
      ta.style.top = '0';
      ta.style.left = '-9999px';
      ta.style.opacity = '0';
      host.appendChild(ta);
      var ok = false;
      try {
        ta.focus();
        ta.select();
        if (ta.setSelectionRange) ta.setSelectionRange(0, text.length);
        /* 必须确认真的拿到焦点且整段都被选中，复制命令的返回值才可信；
           否则它可能返回 true，实际复制的却是上一次的选区或空内容。 */
        var focused = document.activeElement === ta;
        var selected = ta.selectionStart === 0 && ta.selectionEnd === text.length;
        if (focused && selected) ok = document.execCommand('copy') === true;
      } catch (e) {
        ok = false;
      }
      if (ta.parentNode) ta.parentNode.removeChild(ta);
      if (prev && prev !== document.body && prev.focus) {
        try { prev.focus(); } catch (e) { /* 恢复焦点失败不影响复制结果 */ }
      }
      if (ok) resolve(); else reject(new Error('copy failed'));
    });
  }

  /* 兜底：直接选中页面上可见的 class 文本再复制。文本可见、可选中，
     不依赖隐藏文本框的焦点，个别浏览器上比上面的方案更可靠。 */
  function selectionCopy(node, text) {
    return new Promise(function (resolve, reject) {
      var sel = window.getSelection && window.getSelection();
      if (!node || !node.isConnected || !sel) {
        reject(new Error('copy failed'));
        return;
      }
      var range = document.createRange();
      range.selectNodeContents(node);
      sel.removeAllRanges();
      sel.addRange(range);
      var ok = false;
      try { ok = document.execCommand('copy') === true; } catch (e) { ok = false; }
      var selected = sel.rangeCount > 0 && sel.toString().replace(/\s+$/, '') === String(text);
      if (ok && selected) resolve(); else reject(new Error('copy failed'));
    });
  }

  function copyText(text, el, node) {
    if (navigator.clipboard && window.isSecureContext) {
      return navigator.clipboard.writeText(text).catch(function () {
        return legacyCopy(text, el);
      }).catch(function () {
        return selectionCopy(node, text);
      });
    }
    return legacyCopy(text, el).catch(function () {
      return selectionCopy(node, text);
    });
  }

  function selectNode(node) {
    if (!node || !window.getSelection) return;
    var range = document.createRange();
    range.selectNodeContents(node);
    var sel = window.getSelection();
    sel.removeAllRanges();
    sel.addRange(range);
  }

  /* ---------- 搜索匹配 ---------- */
  /* 中文查询除了直接匹配中文别名，还会通过 zhMap 扩展到对应的英文关键词，
     例如「购物车」可以命中 cart-shopping（其英文词里才有 shopping cart）。 */
  function buildExtraTerms(q) {
    var out = [];
    if (!hasHan(q)) return out;
    var keys = Object.keys(zhMap);
    for (var i = 0; i < keys.length; i++) {
      var key = keys[i];
      if (key === q || key.indexOf(q) !== -1) {
        var list = zhMap[key];
        for (var j = 0; j < list.length; j++) {
          if (out.indexOf(list[j]) === -1) out.push(list[j]);
          if (out.length >= 60) return out;
        }
      }
    }
    return out;
  }

  function matches(entry) {
    if (filter !== 'all' && entry.icon.styles.indexOf(filter) === -1) return false;
    if (!keyword) return true;
    if (entry.text.indexOf(keyword) !== -1) return true;
    if (entry.zhText.indexOf(keyword) !== -1) return true;
    for (var i = 0; i < extraTerms.length; i++) {
      var term = extraTerms[i];
      /* 图标名（含连字符）按子串匹配；普通英文词必须整词命中，
         否则 cart 会误命中 cartoon、carton 这类词。 */
      if (term.indexOf('-') !== -1) {
        if (entry.text.indexOf(term) !== -1) return true;
      } else if (entry.tokens[term]) {
        return true;
      }
    }
    return false;
  }

  /* ---------- 渲染 ---------- */
  function makeCard(entry) {
    var btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'icon-card';
    btn.setAttribute('title', entry.icon.name);

    var glyph = document.createElement('span');
    glyph.className = 'icon-card-glyph';
    var i = document.createElement('i');
    i.className = styleClass(entry.icon.styles[0]) + ' fa-' + entry.icon.name;
    i.setAttribute('aria-hidden', 'true');
    glyph.appendChild(i);

    var name = document.createElement('span');
    name.className = 'icon-card-name';
    name.textContent = entry.icon.name;

    var zh = document.createElement('span');
    zh.className = 'icon-card-zh';
    zh.textContent = (entry.icon.zh && entry.icon.zh.length) ? entry.icon.zh[0] : (entry.icon.label || '');

    btn.appendChild(glyph);
    btn.appendChild(name);
    btn.appendChild(zh);
    btn.setAttribute('aria-label', entry.icon.name + (entry.icon.zh && entry.icon.zh.length ? '，' + entry.icon.zh.join('、') : ''));

    btn.addEventListener('click', function () { openIcon(entry); });
    return btn;
  }

  function renderSkeleton() {
    grid.innerHTML = '';
    grid.setAttribute('aria-busy', 'true');
    var frag = document.createDocumentFragment();
    for (var i = 0; i < 18; i++) {
      var s = document.createElement('span');
      s.className = 'icon-skel';
      frag.appendChild(s);
    }
    grid.appendChild(frag);
  }

  function render() {
    var list = [];
    for (var i = 0; i < entries.length; i++) {
      if (matches(entries[i])) list.push(entries[i]);
    }

    if (keyword) {
      statusEl.textContent = '找到 ' + list.length + ' 个图标（全库 ' + total + ' 个）';
    } else if (filter !== 'all') {
      statusEl.textContent = '「' + STYLE_LABEL[filter] + '」风格共 ' + list.length + ' 个图标，点击图标查看可用风格并复制 class';
    } else {
      statusEl.textContent = '全库 ' + total + ' 个图标，点击任一图标查看可用风格并复制 class';
    }

    emptyEl.hidden = list.length !== 0;
    if (list.length > visible) {
      moreBtn.hidden = false;
      moreBtn.textContent = '加载更多（剩余 ' + (list.length - visible) + ' 个）';
    } else {
      moreBtn.hidden = true;
    }

    var slice = list.slice(0, visible);
    grid.innerHTML = '';
    grid.setAttribute('aria-busy', 'false');
    var frag = document.createDocumentFragment();
    for (var j = 0; j < slice.length; j++) frag.appendChild(makeCard(slice[j]));
    grid.appendChild(frag);
  }

  /* ---------- 图标详情弹窗 ---------- */
  function makeVariantRow(icon, style) {
    var row = document.createElement('div');
    row.className = 'icon-variant';

    var glyph = document.createElement('span');
    glyph.className = 'icon-variant-glyph';
    var i = document.createElement('i');
    i.className = styleClass(style) + ' fa-' + icon.name;
    i.setAttribute('aria-hidden', 'true');
    glyph.appendChild(i);

    var code = document.createElement('code');
    var cls = styleClass(style) + ' fa-' + icon.name;
    code.textContent = cls;
    code.title = cls;

    var btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'btn-mini';
    btn.textContent = '复制';
    btn.addEventListener('click', function () {
      copyText(cls, btn, code).then(function () {
        btn.textContent = '已复制';
        btn.classList.add('copied');
        showStatus('已复制 ' + cls);
        clearTimeout(btn._copyTimer);
        btn._copyTimer = setTimeout(function () {
          btn.textContent = '复制';
          btn.classList.remove('copied');
        }, 1600);
      }).catch(function () {
        showStatus('自动复制被浏览器拦截，已选中 class，请按 Ctrl+C 复制', true);
        selectNode(code);
      });
    });

    row.appendChild(glyph);
    row.appendChild(code);
    row.appendChild(btn);
    return row;
  }

  function openIcon(entry) {
    dialogTitle.textContent = entry.icon.name;
    var sub = [];
    if (entry.icon.zh && entry.icon.zh.length) sub.push(entry.icon.zh.join(' · '));
    if (entry.icon.label) sub.push(entry.icon.label);
    dialogSub.textContent = sub.join('　|　');

    variantsEl.innerHTML = '';
    var frag = document.createDocumentFragment();
    for (var i = 0; i < entry.icon.styles.length; i++) {
      frag.appendChild(makeVariantRow(entry.icon, entry.icon.styles[i]));
    }
    variantsEl.appendChild(frag);

    if (typeof dialog.showModal === 'function') dialog.showModal();
    else dialog.setAttribute('open', '');
  }

  /* ---------- 事件绑定 ---------- */
  searchInput.addEventListener('input', function () {
    clearTimeout(searchTimer);
    var value = searchInput.value.trim();
    clearBtn.hidden = value === '';
    searchTimer = setTimeout(function () {
      keyword = value.toLowerCase();
      extraTerms = buildExtraTerms(keyword);
      visible = INITIAL;
      render();
    }, 120);
  });

  clearBtn.addEventListener('click', function () {
    searchInput.value = '';
    clearBtn.hidden = true;
    keyword = '';
    extraTerms = [];
    visible = INITIAL;
    render();
    searchInput.focus();
  });

  styleGroup.addEventListener('click', function (e) {
    var btn = e.target.closest('.icon-style-btn');
    if (!btn) return;
    filter = btn.getAttribute('data-style') || 'all';
    var all = styleGroup.querySelectorAll('.icon-style-btn');
    for (var i = 0; i < all.length; i++) {
      all[i].classList.toggle('active', all[i] === btn);
    }
    visible = INITIAL;
    render();
  });

  moreBtn.addEventListener('click', function () {
    visible += STEP;
    render();
  });

  /* ---------- 启动：拉取静态目录 ---------- */
  function boot() {
    renderSkeleton();
    var src = grid.getAttribute('data-src');
    fetch(src, { credentials: 'same-origin' })
      .then(function (res) {
        if (!res.ok) throw new Error('HTTP ' + res.status);
        return res.json();
      })
      .then(function (data) {
        var icons = (data && data.icons) || [];
        zhMap = (data && data.zhMap) || {};
        total = icons.length;
        entries = icons.map(function (icon) {
          var text = [icon.name, icon.label || '']
            .concat(icon.aliases || [])
            .concat(icon.terms || [])
            .join(' ')
            .toLowerCase();
          var words = text.split(/[^a-z0-9]+/);
          var tokens = Object.create(null);
          for (var w = 0; w < words.length; w++) {
            if (words[w]) tokens[words[w]] = 1;
          }
          return {
            icon: icon,
            text: text,
            tokens: tokens,
            zhText: (icon.zh || []).join(' ').toLowerCase()
          };
        });
        if (versionEl && data && data.fontawesome) {
          versionEl.textContent = 'Font Awesome Free ' + data.fontawesome + ' · 共 ' + total + ' 个图标';
        }
        render();
      })
      .catch(function () {
        grid.setAttribute('aria-busy', 'false');
        grid.innerHTML = '';
        statusEl.textContent = '图标目录加载失败，请刷新页面重试';
      });
  }

  boot();
})();
