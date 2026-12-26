package server

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/model"
)

const formPageCSS = `
body{margin:0;background:#f5f6fb;color:#1f2333;font:15px/1.6 -apple-system,"Segoe UI",Roboto,"PingFang SC","Microsoft YaHei",sans-serif}
.kp-form-wrap{max-width:680px;margin:40px auto;padding:0 16px}
.kp-form-card{background:#fff;border:1px solid #e5e7f0;border-radius:14px;padding:28px;box-shadow:0 8px 28px rgba(30,36,80,.06)}
.kp-form-card h1{font-size:22px;margin:0 0 6px}
.kp-form-card p.desc{color:#6b7280;margin:0 0 20px}
.kp-field{margin-bottom:16px}
.kp-field label{display:block;font-weight:600;font-size:13px;margin-bottom:6px}
.kp-field .help{color:#8b90a5;font-size:12px;margin-top:4px}
.kp-field input[type=text],.kp-field input[type=email],.kp-field input[type=url],.kp-field input[type=number],.kp-field input[type=date],.kp-field textarea,.kp-field select{width:100%;box-sizing:border-box;padding:10px 12px;border:1px solid #d8dbe8;border-radius:8px;font:inherit;background:#fff}
.kp-field textarea{min-height:110px;resize:vertical}
.kp-cap{display:flex;align-items:center;gap:10px;background:#f7f8fc;border:1px solid #e4e7f2;border-radius:8px;padding:10px 12px}
.kp-cap strong{font-size:16px;letter-spacing:1px}
.kp-cap input{flex:1;min-width:80px;padding:8px 10px;border:1px solid #d8dbe8;border-radius:6px}
.kp-submit{margin-top:18px;background:#4f46e5;color:#fff;border:0;border-radius:9px;padding:11px 22px;font-size:15px;cursor:pointer}
.kp-submit:disabled{opacity:.6;cursor:default}
.kp-msg{margin-top:14px;font-size:14px;color:#0f766e;white-space:pre-wrap}
.kp-msg.err{color:#b91c1c}
.kp-back{display:inline-block;margin-top:18px;color:#4f46e5;text-decoration:none;font-size:13px}
.kp-list a{display:block;padding:12px 14px;margin-bottom:10px;background:#fff;border:1px solid #e5e7f0;border-radius:10px;color:#1f2333;text-decoration:none}
.kp-list a:hover{border-color:#4f46e5}
.kp-empty{color:#6b7280}
`

// handleFormsIndex lists enabled public forms.
func (s *Server) handleFormsIndex(w http.ResponseWriter, r *http.Request) {
	forms, _ := s.Store.ListForms(r.Context())
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>表单</title><style>` + formPageCSS + `</style></head><body><div class="kp-form-wrap"><div class="kp-form-card"><h1>表单</h1><p class="desc">请选择要填写的表单。</p><div class="kp-list">`)
	n := 0
	for _, f := range forms {
		if !f.Enabled {
			continue
		}
		n++
		b.WriteString(`<a href="/forms/` + html.EscapeString(f.Slug) + `">` + html.EscapeString(f.Name) + `</a>`)
	}
	if n == 0 {
		b.WriteString(`<p class="kp-empty">暂时没有可填写的表单。</p>`)
	}
	b.WriteString(`</div><a class="kp-back" href="/">← 返回首页</a></div></div></body></html>`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

// handleFormPage renders one public form with optional captcha.
func (s *Server) handleFormPage(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	f, err := s.Store.FormBySlug(r.Context(), slug)
	if err != nil || f == nil || !f.Enabled || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	var fields []model.FieldDef
	_ = json.Unmarshal(f.Fields, &fields)
	settings := s.Store.Settings(r.Context())
	capOn := settings["forms.captcha"] != "0"
	nonce := nonceFrom(r)
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + html.EscapeString(f.Name) + `</title><style>` + formPageCSS + `</style></head><body><div class="kp-form-wrap"><div class="kp-form-card"><h1>` + html.EscapeString(f.Name) + `</h1>`)
	b.WriteString(`<form id="kp-form" novalidate>`)
	for _, fd := range fields {
		req := ""
		if fd.Required {
			req = "（必填）"
		}
		b.WriteString(`<div class="kp-field"><label for="fld-` + html.EscapeString(fd.Key) + `">` + html.EscapeString(fd.Label) + req + `</label>`)
		switch fd.Type {
		case "textarea":
			b.WriteString(`<textarea id="fld-` + html.EscapeString(fd.Key) + `" name="` + html.EscapeString(fd.Key) + `"></textarea>`)
		case "select":
			b.WriteString(`<select id="fld-` + html.EscapeString(fd.Key) + `" name="` + html.EscapeString(fd.Key) + `"><option value="">请选择</option>`)
			for _, o := range fd.Options {
				b.WriteString(`<option value="` + html.EscapeString(o) + `">` + html.EscapeString(o) + `</option>`)
			}
			b.WriteString(`</select>`)
		case "checkbox":
			b.WriteString(`<input id="fld-` + html.EscapeString(fd.Key) + `" type="checkbox" name="` + html.EscapeString(fd.Key) + `">`)
		case "number":
			b.WriteString(`<input id="fld-` + html.EscapeString(fd.Key) + `" type="number" name="` + html.EscapeString(fd.Key) + `">`)
		case "email":
			b.WriteString(`<input id="fld-` + html.EscapeString(fd.Key) + `" type="email" name="` + html.EscapeString(fd.Key) + `">`)
		case "url":
			b.WriteString(`<input id="fld-` + html.EscapeString(fd.Key) + `" type="url" name="` + html.EscapeString(fd.Key) + `">`)
		case "date":
			b.WriteString(`<input id="fld-` + html.EscapeString(fd.Key) + `" type="date" name="` + html.EscapeString(fd.Key) + `">`)
		default:
			b.WriteString(`<input id="fld-` + html.EscapeString(fd.Key) + `" type="text" name="` + html.EscapeString(fd.Key) + `">`)
		}
		if fd.Help != "" {
			b.WriteString(`<div class="help">` + html.EscapeString(fd.Help) + `</div>`)
		}
		b.WriteString(`</div>`)
	}
	if capOn {
		id, q := s.captcha.Issue()
		b.WriteString(`<div class="kp-field"><label for="kp-cap-answer">人机验证</label><div class="kp-cap"><strong>` + html.EscapeString(q) + `</strong><input id="kp-cap-answer" name="captcha_answer" placeholder="输入答案" autocomplete="off" inputmode="numeric"><input type="hidden" id="kp-cap-id" value="` + html.EscapeString(id) + `"></div></div>`)
	}
	b.WriteString(`<button class="kp-submit" id="kp-submit" type="submit">提交</button><div class="kp-msg" id="kp-msg"></div></form><a class="kp-back" href="/forms">← 全部表单</a></div></div>`)
	b.WriteString(`<script nonce="` + html.EscapeString(nonce) + `">
(function(){
  var form = document.getElementById('kp-form');
  var msg = document.getElementById('kp-msg');
  var btn = document.getElementById('kp-submit');
  form.addEventListener('submit', function(ev){
    ev.preventDefault();
    var data = {};
    var inputs = form.querySelectorAll('input[name], textarea[name], select[name]');
    for (var i=0;i<inputs.length;i++){
      var el = inputs[i];
      if (el.type === 'checkbox') { if (el.checked) data[el.name] = true; continue; }
      if (el.name === 'captcha_answer') continue;
      if (el.value !== '') data[el.name] = el.value;
    }
    var capId = document.getElementById('kp-cap-id');
    var capAns = document.getElementById('kp-cap-answer');
    if (capId) { data['captcha_id'] = capId.value; data['captcha_answer'] = capAns ? capAns.value : ''; }
    msg.className = 'kp-msg'; msg.textContent = '提交中…'; btn.disabled = true;
    fetch('/api/v1/forms/` + html.EscapeString(slug) + `/submit', {method:'POST', headers:{'Content-Type':'application/json'}, body: JSON.stringify(data)})
      .then(function(r){ return r.json().then(function(j){ return {ok:r.ok, j:j}; }); })
      .then(function(res){
        btn.disabled = false;
        if (!res.ok) { msg.className = 'kp-msg err'; msg.textContent = (res.j && (res.j.message || res.j.error)) || '提交失败'; return; }
        if (res.j && res.j.redirect_url) { location.href = res.j.redirect_url; return; }
        msg.className = 'kp-msg'; msg.textContent = (res.j && res.j.success_text) || '提交成功，感谢！';
        form.reset();
      })
      .catch(function(){ btn.disabled = false; msg.className = 'kp-msg err'; msg.textContent = '网络错误，请稍后再试'; });
  });
})();
</script></body></html>`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

var _ = fmt.Sprintf
