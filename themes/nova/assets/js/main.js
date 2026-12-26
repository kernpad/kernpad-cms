(function(){var T=window.KP_T||{};window.KP_T=T;})();
// Nova theme interactions: mobile navigation, code copy, active search shortcut.
(function () {
  "use strict";

  var navToggle = document.querySelector("[data-nav-toggle]");
  var nav = document.querySelector("[data-nav]");

  function closeNav() {
    if (!nav || !navToggle) return;
    nav.classList.remove("is-open");
    navToggle.setAttribute("aria-expanded", "false");
  }

  if (navToggle && nav) {
    navToggle.addEventListener("click", function () {
      var open = nav.classList.toggle("is-open");
      navToggle.setAttribute("aria-expanded", open ? "true" : "false");
      if (open) {
        var first = nav.querySelector("a, input, button");
        if (first) first.focus({ preventScroll: true });
      }
    });
    nav.addEventListener("click", function (e) {
      var t = e.target;
      if (t && t.closest && t.closest("a")) closeNav();
    });
    document.addEventListener("keydown", function (e) {
      if (e.key === "Escape") closeNav();
    });
    window.addEventListener("resize", function () {
      if (window.innerWidth > 880) closeNav();
    });
  }

  // Keyboard shortcut: "/" focuses search.
  document.addEventListener("keydown", function (e) {
    if (e.key !== "/" || e.metaKey || e.ctrlKey || e.altKey) return;
    var tag = (document.activeElement && document.activeElement.tagName) || "";
    if (["INPUT", "TEXTAREA", "SELECT"].indexOf(tag) >= 0) return;
    var input = document.querySelector(".nav-search input, .search-form input");
    if (input) {
      e.preventDefault();
      input.focus();
    }
  });

  // Copy buttons on code blocks.
  document.querySelectorAll(".prose pre").forEach(function (pre) {
    if (!pre.querySelector("code")) return;
    var btn = document.createElement("button");
    btn.type = "button";
    btn.className = "code-copy";
    btn.textContent = (window.KP_T && window.KP_T.copy) || "复制";
    btn.setAttribute("aria-label", (window.KP_T && window.KP_T.copy_code) || "复制代码");
    btn.addEventListener("click", function () {
      var text = pre.querySelector("code").innerText;
      var done = function () {
        btn.textContent = (window.KP_T && window.KP_T.copied) || "已复制";
        setTimeout(function () { btn.textContent = (window.KP_T && window.KP_T.copy) || "复制"; }, 1600);
      };
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(done, done);
      } else {
        var ta = document.createElement("textarea");
        ta.value = text;
        document.body.appendChild(ta);
        ta.select();
        try { document.execCommand("copy"); } catch (err) { /* ignore */ }
        document.body.removeChild(ta);
        done();
      }
    });
    pre.appendChild(btn);
  });
})();


/* v1.5: reading progress, auto TOC and image lightbox */
(function () {
  var prose = document.querySelector(".prose");
  if (!prose) return;

  // reading progress
  var bar = document.createElement("div");
  bar.className = "reading-progress";
  document.body.appendChild(bar);
  var onScroll = function () {
    var h = document.documentElement;
    var max = h.scrollHeight - h.clientHeight;
    var pct = max > 0 ? (h.scrollTop || document.body.scrollTop) / max : 0;
    bar.style.width = Math.min(100, Math.max(0, pct * 100)) + "%";
  };
  document.addEventListener("scroll", onScroll, { passive: true });
  onScroll();

  // table of contents
  var toc = document.querySelector("[data-toc]");
  var nav = document.querySelector("[data-toc-nav]");
  if (toc && nav) {
    var heads = prose.querySelectorAll("h2, h3");
    if (heads.length >= 2) {
      var links = [];
      Array.prototype.forEach.call(heads, function (h, i) {
        if (!h.id) h.id = "sec-" + (i + 1);
        var a = document.createElement("a");
        a.href = "#" + h.id;
        a.textContent = h.textContent;
        a.className = "lvl-" + h.tagName.toLowerCase().slice(1);
        nav.appendChild(a);
        links.push({ a: a, h: h });
      });
      toc.hidden = false;
      if ("IntersectionObserver" in window) {
        var io = new IntersectionObserver(function (entries) {
          entries.forEach(function (e) {
            if (!e.isIntersecting) return;
            links.forEach(function (l) { l.a.classList.toggle("is-active", l.h === e.target); });
          });
        }, { rootMargin: "-20% 0px -70% 0px" });
        links.forEach(function (l) { io.observe(l.h); });
      }
    }
  }

  // image lightbox
  var imgs = prose.querySelectorAll("img");
  Array.prototype.forEach.call(imgs, function (img) {
    img.style.cursor = "zoom-in";
    img.addEventListener("click", function () {
      var box = document.createElement("div");
      box.className = "lightbox";
      var big = document.createElement("img");
      big.src = img.currentSrc || img.src;
      big.alt = img.alt || "";
      var close = document.createElement("button");
      close.type = "button";
      close.textContent = "\u00d7";
      close.setAttribute("aria-label", "close");
      box.appendChild(big);
      box.appendChild(close);
      document.body.appendChild(box);
      var dismiss = function () { box.remove(); document.removeEventListener("keydown", onKey); };
      var onKey = function (e) { if (e.key === "Escape") dismiss(); };
      box.addEventListener("click", function (e) { if (e.target === box || e.target === close) dismiss(); });
      document.addEventListener("keydown", onKey);
    });
  });
})();

/* 搜索联想 */
(function () {
  var input = document.getElementById('nav-q')
  var box = document.getElementById('nav-suggest')
  if (!input || !box) return
  var timer = null
  var last = ''

  function close() {
    box.hidden = true
    box.innerHTML = ''
  }

  function render(items) {
    if (!items.length) { close(); return }
    box.innerHTML = ''
    items.forEach(function (it) {
      var b = document.createElement('button')
      b.type = 'button'
      b.textContent = it.title
      b.setAttribute('role', 'option')
      b.addEventListener('mousedown', function (e) {
        e.preventDefault()
        window.location.href = it.url
      })
      box.appendChild(b)
    })
    box.hidden = false
  }

  input.addEventListener('input', function () {
    var q = input.value.trim()
    if (q === last) return
    last = q
    clearTimeout(timer)
    if (q.length < 1) { close(); return }
    timer = setTimeout(function () {
      fetch('/api/v1/search/suggest?q=' + encodeURIComponent(q), { credentials: 'same-origin' })
        .then(function (r) { return r.ok ? r.json() : { items: [] } })
        .then(function (d) { if (input.value.trim() === q) render(d.items || []) })
        .catch(close)
    }, 180)
  })

  input.addEventListener('keydown', function (e) {
    if (e.key === 'Escape') { close(); input.blur() }
    if (e.key === 'ArrowDown' && !box.hidden) {
      e.preventDefault()
      var first = box.querySelector('button')
      if (first) first.focus()
    }
  })
  input.addEventListener('blur', function () { setTimeout(close, 150) })
})()

// 评论点赞：匿名、每 IP 一次
document.addEventListener('click', function (e) {
  var rep = e.target.closest ? e.target.closest('.comment-report') : null
  if (rep && !rep.disabled) {
    var rid = rep.getAttribute('data-comment')
    if (!rid || !window.confirm((window.KP_T && window.KP_T.report_confirm) || '确定举报这条评论？管理员会收到通知。')) return
    var csrf = (document.cookie.match(/(?:^|; )kp_csrf=([^;]*)/) || [])[1] || ''
    rep.disabled = true
    fetch('/comment/' + encodeURIComponent(rid) + '/report', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': decodeURIComponent(csrf) },
      body: JSON.stringify({ reason: 'other' })
    }).then(function (r) { return r.ok })
      .then(function (ok) { rep.textContent = ok ? ((window.KP_T && window.KP_T.reported) || '已举报') : ((window.KP_T && window.KP_T.report_failed) || '举报失败') })
      .catch(function () { rep.textContent = (window.KP_T && window.KP_T.report_failed) || '举报失败' })
    return
  }
  var btn = e.target.closest ? e.target.closest('.comment-like') : null
  if (!btn) return
  e.preventDefault()
  var id = btn.getAttribute('data-comment')
  if (!id) return
  var liked = btn.classList.contains('liked')
  btn.disabled = true
  function sendLike(captchaId, captchaAnswer) {
    var url = '/comment/' + encodeURIComponent(id) + '/like'
    if (captchaId) {
      url += '?captcha_id=' + encodeURIComponent(captchaId) + '&captcha=' + encodeURIComponent(captchaAnswer || '')
    }
    return fetch(url, { method: liked ? 'DELETE' : 'POST', headers: { 'Accept': 'application/json' } })
      .then(function (r) { return r.json().then(function (d) { return { status: r.status, data: d } }) })
  }
  sendLike()
    .then(function (res) {
      var d = res && res.data
      if (d && d.ok) {
        btn.classList.toggle('liked', !liked)
        btn.setAttribute('aria-pressed', String(!liked))
        var c = btn.querySelector('.like-count')
        if (c) c.textContent = d.count
        return
      }
      if (d && d.error && d.error.code === 'captcha_invalid') {
        return fetch('/api/v1/comments/captcha', { headers: { 'Accept': 'application/json' } })
          .then(function (r) { return r.json() })
          .then(function (cap) {
            var ans = window.prompt('请回答验证码：' + (cap.question || '') + ' = ?')
            if (ans === null || !ans.trim()) return
            return sendLike(cap.id, ans.trim()).then(function (r2) {
              var d2 = r2 && r2.data
              if (d2 && d2.ok) {
                btn.classList.toggle('liked', !liked)
                btn.setAttribute('aria-pressed', String(!liked))
                var c = btn.querySelector('.like-count')
                if (c) c.textContent = d2.count
              } else if (d2 && d2.error && d2.error.message) {
                window.alert(d2.error.message)
              }
            })
          })
      } else if (d && d.error && d.error.message) {
        // e.g. login_required or rate_limited: show the server message.
        window.alert(d.error.message)
      }
    })
    .catch(function () {})
    .then(function () { btn.disabled = false })
})

/* PWA：注册 Service Worker，并在有新缓存版本时提示刷新 */
if ('serviceWorker' in navigator) {
  window.addEventListener('load', function () {
    navigator.serviceWorker.register('/sw.js').then(function (reg) {
      reg.addEventListener('updatefound', function () {
        var w = reg.installing
        if (!w) return
        w.addEventListener('statechange', function () {
          if (w.state === 'installed' && navigator.serviceWorker.controller) {
            var tip = document.createElement('div')
            tip.className = 'pwa-update'
            tip.innerHTML = '<span>'+((window.KP_T&&window.KP_T.new_version)||'站点有新版本')+'</span><button type="button">'+((window.KP_T&&window.KP_T.refresh)||'刷新')+'</button>'
            tip.querySelector('button').addEventListener('click', function () { location.reload() })
            document.body.appendChild(tip)
            setTimeout(function () { tip.classList.add('show') }, 30)
          }
        })
      })
    }).catch(function () {})
  })
}
