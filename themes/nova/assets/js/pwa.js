if ('serviceWorker' in navigator) {
  window.addEventListener('load', function () {
    navigator.serviceWorker.register('/sw.js').then(function (reg) {
      function showBar(worker) {
        if (document.getElementById('kp-pwa-update')) return
        var bar = document.createElement('div')
        bar.id = 'kp-pwa-update'
        bar.style.cssText = 'position:fixed;left:50%;bottom:20px;transform:translateX(-50%);z-index:9999;background:#1c2033;color:#fff;border-radius:10px;padding:10px 14px;font:13px/1.5 system-ui,sans-serif;box-shadow:0 8px 24px rgba(0,0,0,.25);display:flex;align-items:center;gap:12px'
        bar.innerHTML = '<span id="kp-pwa-version">'+((window.KP_T&&window.KP_T.pwa_new_version)||'有新版本可用')+'</span><button id="kp-pwa-reload" style="background:#4f46e5;color:#fff;border:0;border-radius:7px;padding:5px 10px;cursor:pointer">'+((window.KP_T&&window.KP_T.refresh)||'刷新')+'</button>'
        document.body.appendChild(bar)
        fetch('/api/v1/version').then(function (r) { return r.json() }).then(function (j) {
          var el = document.getElementById('kp-pwa-version')
          if (el && j && j.version) el.textContent = ((window.KP_T&&window.KP_T.pwa_new_version)||'有新版本可用') + ' · v' + j.version
        }).catch(function () {})
        bar.querySelector('#kp-pwa-reload').addEventListener('click', function () {
          worker.postMessage('SKIP_WAITING')
          setTimeout(function () { location.reload() }, 200)
        })
      }
      if (reg.waiting) showBar(reg.waiting)
      reg.addEventListener('updatefound', function () {
        var nw = reg.installing
        if (!nw) return
        nw.addEventListener('statechange', function () {
          if (nw.state === 'installed' && navigator.serviceWorker.controller) showBar(nw)
        })
      })
      setInterval(function () { reg.update().catch(function () {}) }, 60 * 60 * 1000)
    }).catch(function () {})
  })
}
