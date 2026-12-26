package server

import (
	"context"
	"net/http"
	"strings"
)

func (s *Server) handleReaderLoginPage(w http.ResponseWriter, r *http.Request) {
	if s.readerFrom(r) != nil {
		http.Redirect(w, r, "/reader", http.StatusFound)
		return
	}
	s.renderReaderPage(w, "reader-login", "读者登录", strings.TrimSpace(r.URL.Query().Get("next")), "")
}

func (s *Server) handleReaderRegisterPage(w http.ResponseWriter, r *http.Request) {
	s.renderReaderPage(w, "reader-register", "注册读者账号", strings.TrimSpace(r.URL.Query().Get("next")), "")
}

func (s *Server) handleReaderMePage(w http.ResponseWriter, r *http.Request) {
	rd := s.readerFrom(r)
	if rd == nil {
		http.Redirect(w, r, "/reader/login", http.StatusFound)
		return
	}
	s.renderReaderPage(w, "reader-me", "我的会员", "", rd.Email)
}

func (s *Server) renderReaderPage(w http.ResponseWriter, mode, title, next, email string) {
	st := s.Store.Settings(context.Background())
	siteTitle := st["site.title"]
	if siteTitle == "" {
		siteTitle = "Kernpad"
	}
	var body string
	switch mode {
	case "reader-login":
		body = `
<h1>读者登录</h1>
<p class="muted">登录后阅读会员文章、管理你的会员状态。</p>
<form id="f">
  <label>邮箱<input id="email" type="email" required autocomplete="email"></label>
  <label>密码<input id="password" type="password" required autocomplete="current-password"></label>
  <button type="submit">登录</button>
</form>
<p><a href="/reader/register">还没有账号？去注册</a></p>
<div class="alt">或使用第三方登录：
<a href="/api/v1/oauth/github/start">GitHub</a> · <a href="/api/v1/oauth/google/start">Google</a> · <a href="/api/v1/oauth/wechat/start">微信</a></div>
<p id="msg" class="err"></p>
<script>
const next = ` + jsString(next) + `;
document.getElementById('f').addEventListener('submit', async (e) => {
  e.preventDefault();
  const res = await fetch('/api/v1/reader/login', {method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({email:document.getElementById('email').value,password:document.getElementById('password').value})});
  const j = await res.json().catch(()=>({}));
  if (res.ok) location.href = next || '/';
  else document.getElementById('msg').textContent = j.error && j.error.message || '登录失败';
});
</script>`
	case "reader-register":
		body = `
<h1>注册读者账号</h1>
<p class="muted">注册后可以订阅更新、阅读会员文章。</p>
<form id="f">
  <label>显示名称<input id="name" type="text" autocomplete="nickname"></label>
  <label>邮箱<input id="email" type="email" required autocomplete="email"></label>
  <label>密码（至少 6 位）<input id="password" type="password" required minlength="6" autocomplete="new-password"></label>
  <label>图形验证码</label>
  <div style="display:flex;gap:10px;align-items:center;margin-top:6px">
    <img id="capimg" alt="验证码" style="height:42px;border:1px solid var(--line);border-radius:8px;cursor:pointer;background:#fff">
    <button type="button" id="capref" style="margin-top:0;width:auto;padding:8px 12px;background:#fff;color:var(--brand);border:1px solid var(--line);font-size:13px">换一张</button>
  </div>
  <input id="captcha" type="text" required autocomplete="off" placeholder="请输入图中的 4 位字符" style="margin-top:8px">
  <button type="submit">注册</button>
</form>
<p><a href="/reader/login">已有账号？去登录</a> · <a href="#" id="resend" style="display:none">重新发送验证邮件</a></p>
<p id="msg" class="err"></p>
<script>
let captchaId = '';
async function loadCaptcha(){
  try{
    const j = await (await fetch('/api/v1/auth/captcha',{cache:'no-store'})).json();
    captchaId = j.id || '';
    document.getElementById('capimg').src = j.image || '';
  }catch(e){}
}
loadCaptcha();
document.getElementById('capimg').addEventListener('click', loadCaptcha);
document.getElementById('capref').addEventListener('click', loadCaptcha);
const next = ` + jsString(next) + `;
document.getElementById('f').addEventListener('submit', async (e) => {
  e.preventDefault();
  const res = await fetch('/api/v1/reader/register', {method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({email:document.getElementById('email').value,name:document.getElementById('name').value,password:document.getElementById('password').value,captcha_id:captchaId,captcha:document.getElementById('captcha').value})});
  const j = await res.json().catch(()=>({}));
  if (res.ok) {
    if (j.verification_required) {
      document.getElementById('msg').style.color = '#16a34a';
      document.getElementById('msg').textContent = j.message || '验证邮件已发送，请查收';
      document.getElementById('resend').style.display = 'inline';
      document.getElementById('resend').onclick = async (ev) => {
        ev.preventDefault();
        await fetch('/api/v1/reader/resend-verify', {method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({email:document.getElementById('email').value})});
        document.getElementById('msg').textContent = '如果该邮箱需要验证，验证邮件已发送';
      };
    } else {
      location.href = next || '/';
    }
  } else {
    document.getElementById('msg').style.color = '#dc2626';
    document.getElementById('msg').textContent = j.error && j.error.message || j.message || '注册失败';
    loadCaptcha();
  }
});
</script>`
	default:
		body = `
<h1>我的会员</h1>
<p class="muted">当前登录：` + htmlEscape(email) + `</p>
<p>会员内容需要「会员」套餐；如需开通请联系站长。</p>
<h2 style="margin:22px 0 6px;font-size:18px">我要投稿</h2>
<p class="muted">投稿经编辑审核后才会发布；待审核的投稿最多 10 篇。</p>
<form id="sf">
  <label>标题<input id="st" type="text" maxlength="200" required></label>
  <label>正文（Markdown）<textarea id="sb" rows="8" required style="width:100%;margin-top:6px;padding:10px 12px;border:1px solid var(--line);border-radius:10px;font-size:14px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace"></textarea></label>
  <button type="submit">提交投稿</button>
</form>
<p id="smsg" class="err" role="status"></p>
<h2 style="margin:22px 0 6px;font-size:18px">我的投稿</h2>
<ul id="slist" style="padding-left:18px;font-size:14px;line-height:1.9"></ul>
<h2 style="margin:22px 0 6px;font-size:18px">隐私与数据</h2>
<p><a href="/api/v1/reader/export">导出我的数据（JSON）</a> · <a href="/privacy">隐私政策</a></p>
<p><button type="button" id="del" style="background:#dc2626">注销账号</button></p>
<p><a href="/">返回首页</a> · <a href="#" id="out">退出登录</a></p>
<script>
(function(){
  var ST={pending:'待审核',approved:'已通过',rejected:'已驳回'};
  function loadSubs(){
    fetch('/api/v1/reader/submissions').then(function(r){return r.json()}).then(function(j){
      var ul=document.getElementById('slist');if(!ul)return;ul.innerHTML='';
      var items=(j&&j.items)||[];
      if(!items.length){ul.innerHTML='<li class="muted">还没有投稿</li>';return}
      items.forEach(function(it){
        var li=document.createElement('li');
        li.textContent=(it.title||'')+' — '+(ST[it.status]||it.status)+(it.note?'（'+it.note+'）':'');
        ul.appendChild(li);
      });
    }).catch(function(){});
  }
  loadSubs();
  var sf=document.getElementById('sf');
  if(sf)sf.addEventListener('submit',function(e){
    e.preventDefault();
    var msg=document.getElementById('smsg');
    fetch('/api/v1/reader/submissions',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({title:document.getElementById('st').value,content_raw:document.getElementById('sb').value})})
    .then(function(r){return r.json().then(function(j){return {ok:r.ok,j:j}})})
    .then(function(x){
      if(x.ok){msg.textContent='投稿已提交，等待审核';msg.className='err';msg.style.color='#16a34a';sf.reset();loadSubs()}
      else{msg.style.color='#dc2626';msg.textContent=(x.j&&(x.j.error&&x.j.error.message||x.j.message||x.j.error))||'提交失败'}
    }).catch(function(){msg.style.color='#dc2626';msg.textContent='网络错误'});
  });
  var del=document.getElementById('del');
  if(del)del.addEventListener('click',async function(){
    if(!confirm('注销会删除账号、会话、订阅与投稿，并把历史评论匿名化，且无法恢复。继续吗？'))return;
    var c=prompt('请输入 DELETE 确认注销账号');
    if(c===null)return;
    var res=await fetch('/api/v1/reader/delete',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({confirm:c})});
    var j=await res.json().catch(function(){return {}});
    if(res.ok){alert('账号已注销');location.href='/'}
    else alert((j.error&&j.error.message)||'注销失败');
  });
})();
document.getElementById('out').addEventListener('click', async (e) => { e.preventDefault(); await fetch('/api/v1/reader/logout', {method:'POST'}); location.href='/'; });
</script>`
	}
	page := `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>` + htmlEscape(title) + ` · ` + htmlEscape(siteTitle) + `</title>
<style>
:root{--brand:#4f46e5;--ink:#171a2e;--muted:#6b7280;--bg:#f7f8fc;--card:#fff;--line:#e6e8f0}
*{box-sizing:border-box}body{margin:0;font-family:system-ui,-apple-system,"Segoe UI",sans-serif;background:var(--bg);color:var(--ink);min-height:100vh;display:grid;place-items:center;padding:24px}
.card{width:100%;max-width:420px;background:var(--card);border:1px solid var(--line);border-radius:18px;padding:32px;box-shadow:0 12px 30px rgba(23,26,46,.08)}
h1{margin:0 0 6px;font-size:24px}.muted{color:var(--muted);margin:0 0 20px;font-size:14px}
label{display:block;font-size:13px;color:#41465c;margin:12px 0 0}
input{width:100%;margin-top:6px;padding:10px 12px;border:1px solid var(--line);border-radius:10px;font-size:15px;outline:none}
input:focus{border-color:var(--brand);box-shadow:0 0 0 3px rgba(79,70,229,.12)}
button{margin-top:20px;width:100%;padding:11px;border:0;border-radius:10px;background:var(--brand);color:#fff;font-size:15px;cursor:pointer}
a{color:var(--brand);text-decoration:none}p{font-size:14px;line-height:1.7}.err{color:#dc2626;min-height:20px}
.alt{margin-top:14px;font-size:13px;color:var(--muted)}
@media (max-width:360px){.card{padding:22px 18px}}
</style></head>
<body` + map[bool]string{true: ` class="wide"`, false: ``}[mode == "reader-me"] + `><div class="card">` + body + `</div></body></html>`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(page))
}

func jsString(s string) string {
	b, _ := jsonMarshalString(s)
	return b
}

func jsonMarshalString(s string) (string, error) {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '<':
			sb.WriteString(`\u003c`)
		case '>':
			sb.WriteString(`\u003e`)
		default:
			sb.WriteRune(r)
		}
	}
	sb.WriteByte('"')
	return sb.String(), nil
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	return r.Replace(s)
}
